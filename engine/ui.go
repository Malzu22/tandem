package engine

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Malzu22/tandem/third_party/qrcode"
	"github.com/Malzu22/tandem/third_party/websocket"
)

// The interface on the computer. It is only reachable from this computer, and
// only with the token that Tandem gives to its own window: it can read texts.

// view is an open window.
type view struct {
	ch    chan []byte
	focus bool
}

func (e *Engine) focused() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for v := range e.views {
		if v.focus {
			return true
		}
	}
	return false
}

func (e *Engine) broadcast(b []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for v := range e.views {
		select {
		case v.ch <- b:
		default:
		}
	}
}

func (e *Engine) broadcastJSON(v any) {
	if b, err := json.Marshal(v); err == nil {
		e.broadcast(b)
	}
}

// HasWindow reports whether the interface is open somewhere.
func (e *Engine) HasWindow() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.views) > 0
}

func (e *Engine) cookieName() string { return fmt.Sprintf("tandem-%d", e.UIPort()) }

func (e *Engine) allowed(r *http.Request) bool {
	t := r.Header.Get("X-Tandem-Token")
	if c, err := r.Cookie(e.cookieName()); t == "" && err == nil {
		t = c.Value
	}
	return subtle.ConstantTimeCompare([]byte(t), []byte(e.opt.Token)) == 1
}

func (e *Engine) uiHandler() http.Handler {
	ui, _ := fs.Sub(e.opt.Web, "ui")
	files := http.FileServerFS(ui)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws", e.serveView)
	mux.HandleFunc("GET /video", e.serveVideo)
	mux.HandleFunc("GET /img/{kind}", e.serveImage)
	mux.HandleFunc("GET /wallpaper", e.serveWallpaper)
	mux.HandleFunc("POST /wallpaper", e.uiWallpaper)
	mux.HandleFunc("POST /send", e.uiSend)
	mux.HandleFunc("POST /phone/{device}/{method}", e.uiPhone)
	mux.HandleFunc("POST /do/{what}", e.uiDo)
	mux.HandleFunc("GET /state", func(w http.ResponseWriter, r *http.Request) { reply(w, e.state(), nil) })
	mux.Handle("GET /", files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := fmt.Sprintf("127.0.0.1:%d", e.UIPort())
		// A web page elsewhere must not reach this, whatever name it uses.
		if r.Host != host {
			http.Error(w, "wrong address", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+host {
			http.Error(w, "wrong origin", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; connect-src 'self' ws://"+host+"; frame-ancestors 'none'")
		if k := r.URL.Query().Get("k"); r.URL.Path == "/" && k != "" {
			if subtle.ConstantTimeCompare([]byte(k), []byte(e.opt.Token)) == 1 {
				http.SetCookie(w, &http.Cookie{Name: e.cookieName(), Value: k, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			}
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if !e.allowed(r) {
			http.Error(w, "Open Tandem from its icon next to the clock.", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		v = map[string]string{"error": err.Error()}
	}
	if v == nil {
		v = map[string]bool{"ok": true}
	}
	_ = json.NewEncoder(w).Encode(v)
}

var upgrader = websocket.Upgrader{ReadBufferSize: 4 << 10, WriteBufferSize: 64 << 10} // same origin only, by default

func (e *Engine) serveView(w http.ResponseWriter, r *http.Request) {
	c, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	v := &view{ch: make(chan []byte, 64)}
	e.mu.Lock()
	e.views[v] = true
	e.mu.Unlock()
	if b, err := json.Marshal(e.state()); err == nil {
		v.ch <- b
	}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case b := <-v.ch:
				_ = c.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if c.WriteMessage(websocket.TextMessage, b) != nil {
					c.Close()
					return
				}
			case <-done:
				return
			}
		}
	}()
	for {
		_, b, err := c.ReadMessage()
		if err != nil {
			break
		}
		var m struct {
			T      string          `json:"t"`
			On     bool            `json:"on"`
			Device string          `json:"device"`
			P      json.RawMessage `json:"p"`
		}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		switch m.T {
		case "focus":
			e.mu.Lock()
			v.focus = m.On
			e.mu.Unlock()
		case "input":
			if s := e.session(m.Device); s != nil {
				s.input(m.P)
			}
		}
	}
	close(done)
	c.Close()
	e.mu.Lock()
	delete(e.views, v)
	e.mu.Unlock()
	time.AfterFunc(2*time.Second, e.stillHere)
}

// stillHere explains, once, that closing the window leaves Tandem running.
func (e *Engine) stillHere() {
	select {
	case <-e.closed:
		return
	default:
	}
	if e.HasWindow() || len(e.cfg.list()) == 0 {
		return
	}
	e.cfg.mu.Lock()
	told := e.cfg.Told
	e.cfg.Told = true
	e.cfg.mu.Unlock()
	if !told {
		_ = e.cfg.save()
		e.opt.Desktop.Toast("Tandem is still running", "Your phone stays connected. Open or quit Tandem with its icon next to the clock.")
	}
}

func (e *Engine) serveVideo(w http.ResponseWriter, r *http.Request) {
	s := e.session(r.URL.Query().Get("d"))
	if s == nil || s.f == nil {
		http.Error(w, "offline", http.StatusNotFound)
		return
	}
	c, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer c.Close()
	st := s.screen
	if r.URL.Query().Get("from") == "camera" {
		st = s.cam
	}
	v := st.watch()
	defer st.unwatch(v)
	again := time.NewTicker(time.Second)
	defer again.Stop()
	gone := make(chan struct{})
	go func() {
		for {
			if _, _, err := c.ReadMessage(); err != nil {
				close(gone)
				return
			}
			st.lost(v)
		}
	}()
	for {
		select {
		case b := <-v.ch:
			_ = c.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if c.WriteMessage(websocket.BinaryMessage, b) != nil {
				return
			}
		case <-again.C:
			if st.waiting(v) {
				_ = s.notify(st.name+".key", nil)
			}
		case <-gone:
			return
		}
	}
}

// serveImage shows app icons, photos and pictures in texts.
func (e *Engine) serveImage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, dev, id := r.PathValue("kind"), q.Get("d"), q.Get("id")
	size, _ := strconv.Atoi(q.Get("s"))
	if kind == "saved" { // a picture that the phone has sent here
		if p := e.saved(id); p != "" && strings.HasPrefix(mime.TypeByExtension(strings.ToLower(filepath.Ext(p))), "image/") {
			w.Header().Set("Content-Type", mime.TypeByExtension(strings.ToLower(filepath.Ext(p))))
			http.ServeFile(w, r, p)
		} else {
			http.NotFound(w, r)
		}
		return
	}
	key := strings.Join([]string{dev, kind, id, q.Get("s"), q.Get("v")}, "|")
	img, typ, ok := e.thumbs.get(key)
	if !ok {
		var err error
		if img, typ, err = e.phoneImage(r.Context(), dev, kind, id, size); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		e.thumbs.put(key, img, typ)
	}
	w.Header().Set("Content-Type", typ)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(img)
}

// saved is where a file that arrived is on this computer, if it's still there.
func (e *Engine) saved(id string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, t := range e.transfers {
		if s := t.snapshot(); s.ID == id && s.Path != "" && exists(s.Path) {
			return s.Path
		}
	}
	return ""
}

// phoneImage asks a phone for a picture.
func (e *Engine) phoneImage(ctx context.Context, dev, kind, id string, size int) ([]byte, string, error) {
	s := e.session(dev)
	if s == nil {
		return nil, "", errOffline
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	b, err := s.request(ctx, "image", map[string]any{"kind": kind, "id": id, "size": size})
	if err != nil {
		return nil, "", err
	}
	var p struct{ Data, Mime string }
	if err = json.Unmarshal(b, &p); err != nil {
		return nil, "", err
	}
	img, err := base64.StdEncoding.DecodeString(p.Data)
	if err != nil || len(img) == 0 || !strings.HasPrefix(p.Mime, "image/") || strings.Contains(p.Mime, "svg") {
		return nil, "", errors.New("no picture")
	}
	return img, p.Mime, nil
}

// ---- the wallpaper ----

func (e *Engine) setWallpaper(b []byte) error {
	switch http.DetectContentType(b) {
	case "image/jpeg", "image/png", "image/webp", "image/gif", "image/bmp":
	default:
		return errors.New("choose a photo in JPG, PNG or WebP")
	}
	if err := os.WriteFile(e.dataPath("wallpaper"), b, 0o600); err != nil {
		return err
	}
	e.cfg.mu.Lock()
	e.cfg.Settings.Wallpaper = fmt.Sprintf("photo:%d", time.Now().UnixMilli())
	e.cfg.mu.Unlock()
	err := e.cfg.save()
	e.changed()
	return err
}

func (e *Engine) uiWallpaper(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 40<<20))
	if err != nil {
		reply(w, nil, errors.New("that photo is too large"))
		return
	}
	reply(w, nil, e.setWallpaper(b))
}

func (e *Engine) serveWallpaper(w http.ResponseWriter, r *http.Request) {
	b, err := os.ReadFile(e.dataPath("wallpaper"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(b))
	_, _ = w.Write(b)
}

// code is an address for a phone's camera, also drawn as a QR code.
type code struct {
	Host string   `json:"host"`
	URL  string   `json:"url"`
	QR   []string `json:"qr"`
}

func (e *Engine) codes(path string) []code {
	var l []code
	for _, h := range e.hosts() {
		u := fmt.Sprintf("http://%s:%d/%s", h, e.opt.Port+1, path)
		l = append(l, code{h, u, qrRows(u)})
	}
	return l
}

func (e *Engine) uiPhone(w http.ResponseWriter, r *http.Request) {
	s := e.session(r.PathValue("device"))
	if s == nil {
		reply(w, nil, errOffline)
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		reply(w, nil, err)
		return
	}
	if len(b) == 0 {
		b = []byte("{}")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	if m := r.PathValue("method"); strings.HasPrefix(m, "msg.") {
		res, err := s.messagesCall(ctx, m, b)
		reply(w, res, err)
		return
	}
	res, err := s.request(ctx, r.PathValue("method"), json.RawMessage(b))
	reply(w, res, err)
}

// uiSend sends one file, whose bytes are the request itself.
func (e *Engine) uiSend(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, name := q.Get("d"), q.Get("name")
	size, err := strconv.ParseInt(q.Get("size"), 10, 64)
	if err != nil || size < 0 {
		reply(w, nil, errors.New("bad size"))
		return
	}
	if s := e.session(id); s != nil && s.f != nil {
		t, err := e.sendFile(s, name, q.Get("mime"), q.Get("dir"), size, r.Body)
		reply(w, t.snapshot(), err)
		return
	}
	e.mu.Lock()
	wp := e.web[id]
	e.mu.Unlock()
	if d := e.cfg.device(id); wp == nil && d != nil && d.Kind == "iphone" {
		wp = e.webPhone(d)
	}
	if wp != nil {
		reply(w, nil, wp.share(name, q.Get("mime"), size, r.Body))
		return
	}
	reply(w, nil, errOffline)
}

func (e *Engine) uiDo(w http.ResponseWriter, r *http.Request) {
	var p struct {
		ID     string `json:"id"`
		Device string `json:"device"`
		Text   string `json:"text"`
		Settings
	}
	p.Settings = e.cfg.settings()
	if b, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20)); len(b) > 0 {
		if err := json.Unmarshal(b, &p); err != nil {
			reply(w, nil, err)
			return
		}
	}
	switch r.PathValue("what") {
	case "pair":
		pr := e.startPairing()
		reply(w, map[string]any{"addresses": e.codes("j/" + pr.Code + "#" + e.fp), "expires": pr.Expires}, nil)
	case "update": // where a phone gets the newest version of its app
		reply(w, map[string]any{"addresses": e.codes("Tandem.apk")}, nil)
	case "wallpaper": // a photo that is on the phone
		b, _, err := e.phoneImage(r.Context(), p.Device, "photo", p.ID, 2560)
		if err == nil {
			err = e.setWallpaper(b)
		}
		reply(w, nil, err)
	case "forget":
		reply(w, nil, e.forget(p.Device))
	case "bt.phones": // the phones that Windows is paired with
		res, err := e.bluetoothPhones()
		reply(w, res, err)
	case "bt.add":
		if e.opt.Radio != nil {
			reply(w, nil, e.opt.Radio.Add())
		}
	case "bt.invite": // while the setup screen is open
		if e.opt.Radio != nil {
			go e.opt.Radio.Invite(true)
		}
		reply(w, nil, nil)
	case "bt.use":
		id, err := e.useBluetooth(p.Device, p.ID, p.Text)
		reply(w, map[string]string{"device": id}, err)
	case "bt.again":
		if s := e.session(p.Device); s != nil && s.apple != nil {
			s.apple.link.Again()
		}
		reply(w, nil, nil)
	case "bt.report": // for whoever helps with it: no messages, only what the connection did
		b, _ := os.ReadFile(e.dataPath("tandem.log"))
		reply(w, nil, e.opt.Desktop.SetClipboard(e.bluetoothReport(string(b))))
	case "bt.stop":
		reply(w, nil, e.stopBluetooth(p.Device))
	case "googletexts":
		reply(w, nil, e.opt.Desktop.Open("https://messages.google.com/web"))
	case "rename":
		d := e.cfg.device(p.Device)
		if d == nil {
			reply(w, nil, errors.New("no such phone"))
			return
		}
		d.Name = clean(p.Text, d.Name)
		err := e.cfg.put(*d)
		e.changed()
		reply(w, nil, err)
	case "clip":
		if n := e.sendClip(p.Text, p.Device); n == 0 {
			reply(w, nil, errors.New("no phone is connected"))
			return
		}
		e.addClip(Clip{Text: p.Text, From: "pc", At: time.Now()})
		reply(w, nil, nil)
	case "copy": // from the list of clips to this computer's clipboard
		e.mu.Lock()
		e.lastClip = p.Text
		e.mu.Unlock()
		reply(w, nil, e.opt.Desktop.SetClipboard(p.Text))
	case "cancel":
		e.cancelTransfer(p.ID)
		reply(w, nil, nil)
	case "unshare":
		e.mu.Lock()
		wp := e.web[p.Device]
		e.mu.Unlock()
		if wp != nil {
			wp.unshare(p.ID)
		}
		reply(w, nil, nil)
	case "open", "reveal":
		path := e.saved(p.ID)
		if path == "" {
			reply(w, nil, errors.New("that file was moved or deleted"))
			return
		}
		if r.PathValue("what") == "open" {
			reply(w, nil, e.opt.Desktop.Open(path))
		} else {
			reply(w, nil, e.opt.Desktop.Reveal(path))
		}
	case "folder":
		dir := e.cfg.settings().DownloadDir
		_ = os.MkdirAll(dir, 0o755)
		reply(w, nil, e.opt.Desktop.Open(dir))
	case "pickfolder":
		dir, err := e.opt.Desktop.PickFolder("Choose where files from your phone are saved")
		if err == nil && dir != "" {
			e.cfg.mu.Lock()
			e.cfg.Settings.DownloadDir = filepath.Clean(dir)
			e.cfg.mu.Unlock()
			err = e.cfg.save()
			e.changed()
		}
		reply(w, nil, err)
	case "settings":
		n := p.Settings
		old := e.cfg.settings()
		n.Name = clean(n.Name, old.Name)
		n.DownloadDir = old.DownloadDir // only changed with the folder picker
		if n.Appearance != "day" && n.Appearance != "night" {
			n.Appearance = "auto"
		}
		n.Wallpaper = clean(n.Wallpaper, "")
		if n.StartWithPC != old.StartWithPC {
			if err := e.opt.Desktop.SetStartup(n.StartWithPC); err != nil {
				reply(w, nil, err)
				return
			}
		}
		e.cfg.mu.Lock()
		e.cfg.Settings = n
		e.cfg.mu.Unlock()
		err := e.cfg.save()
		e.changed()
		reply(w, nil, err)
	case "show":
		e.opt.Desktop.ShowWindow()
		reply(w, nil, nil)
	case "quit":
		reply(w, nil, nil)
		time.AfterFunc(200*time.Millisecond, e.opt.Desktop.Quit)
	default:
		http.NotFound(w, r)
	}
}

func qrRows(s string) []string {
	q, err := qrcode.New(s, qrcode.Medium)
	if err != nil {
		return nil
	}
	q.DisableBorder = true
	var rows []string
	for _, r := range q.Bitmap() {
		var b strings.Builder
		for _, on := range r {
			if on {
				b.WriteByte('1')
			} else {
				b.WriteByte('0')
			}
		}
		rows = append(rows, b.String())
	}
	return rows
}

// byteCache keeps recent pictures in memory.
type byteCache struct {
	mu    sync.Mutex
	max   int
	size  int
	items map[string]*cached
	order []string
}

type cached struct {
	b    []byte
	mime string
}

func newByteCache(max int) *byteCache { return &byteCache{max: max, items: map[string]*cached{}} }

func (c *byteCache) get(k string) ([]byte, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if i := c.items[k]; i != nil {
		return i.b, i.mime, true
	}
	return nil, "", false
}

func (c *byteCache) put(k string, b []byte, mime string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items[k] != nil {
		return
	}
	c.items[k] = &cached{bytes.Clone(b), mime}
	c.order = append(c.order, k)
	c.size += len(b)
	for c.size > c.max && len(c.order) > 1 {
		c.size -= len(c.items[c.order[0]].b)
		delete(c.items, c.order[0])
		c.order = c.order[1:]
	}
}

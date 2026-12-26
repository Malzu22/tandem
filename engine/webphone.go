package engine

import (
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
)

// The page that phones open. It hands the Samsung app to Android phones, and is
// the whole app on an iPhone: photos, files and copy and paste in Safari.

// webPhone is an iPhone (or another phone without the app).
type webPhone struct {
	e  *Engine
	id string

	mu     sync.Mutex
	clip   string
	clipAt time.Time
	shared []sharedFile
	subs   map[chan struct{}]bool
	seen   time.Time
}

// sharedFile waits on the computer until the iPhone downloads it.
type sharedFile struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Size  int64     `json:"size"`
	Mime  string    `json:"mime"`
	At    time.Time `json:"at"`
	Taken bool      `json:"taken"`
	path  string
}

const shareFor = 24 * time.Hour

func (e *Engine) webPhone(d *Device) *webPhone {
	e.mu.Lock()
	defer e.mu.Unlock()
	w := e.web[d.ID]
	if w == nil {
		w = &webPhone{e: e, id: d.ID, subs: map[chan struct{}]bool{}}
		e.web[d.ID] = w
	}
	return w
}

func (w *webPhone) touch() { w.mu.Lock(); w.seen = time.Now(); w.mu.Unlock() }

func (w *webPhone) online() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.subs) > 0 || time.Since(w.seen) < 15*time.Second
}

func (w *webPhone) files() []sharedFile {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]sharedFile{}, w.shared...)
}

func (w *webPhone) wake() { // w.mu is held
	for c := range w.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (w *webPhone) setClip(t string) {
	w.mu.Lock()
	w.clip, w.clipAt = t, time.Now()
	w.wake()
	w.mu.Unlock()
}

func (w *webPhone) dir() string { return w.e.dataPath("Waiting", w.id) }

// share keeps a file until the iPhone has downloaded it.
func (w *webPhone) share(name, kind string, size int64, r io.Reader) error {
	t := w.e.newTransfer(w.id, "out", safeName(name), size)
	w.e.set(t, "active", nil)
	err := func() error {
		if err := os.MkdirAll(w.dir(), 0o700); err != nil {
			return err
		}
		p := filepath.Join(w.dir(), t.ID)
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		n, err := io.Copy(f, io.LimitReader(&counter{e: w.e, t: t, r: r}, size))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil && n != size {
			err = errors.New("the file changed while it was being sent")
		}
		if err != nil {
			os.Remove(p)
			return err
		}
		w.mu.Lock()
		w.shared = append([]sharedFile{{ID: t.ID, Name: safeName(name), Size: size, Mime: kind, At: time.Now(), path: p}}, w.shared...)
		w.wake()
		w.mu.Unlock()
		return nil
	}()
	if err != nil {
		w.e.set(t, "failed", err)
		return err
	}
	w.e.set(t, "done", nil)
	return nil
}

func (w *webPhone) unshare(id string) {
	w.mu.Lock()
	keep := []sharedFile{}
	for _, f := range w.shared {
		if f.ID == id {
			os.Remove(f.path)
		} else {
			keep = append(keep, f)
		}
	}
	w.shared = keep
	w.wake()
	w.mu.Unlock()
	w.e.changed()
}

func (w *webPhone) expire() {
	for _, f := range w.files() {
		if time.Since(f.At) > shareFor {
			w.unshare(f.ID)
		}
	}
}

func (w *webPhone) close() {
	w.mu.Lock()
	w.shared = nil
	w.wake()
	w.mu.Unlock()
	_ = os.RemoveAll(w.dir())
}

func (w *webPhone) state() map[string]any {
	w.mu.Lock()
	defer w.mu.Unlock()
	return map[string]any{"pc": w.e.cfg.settings().Name, "clip": w.clip, "clipAt": w.clipAt, "files": append([]sharedFile{}, w.shared...)}
}

// ---- the web server for phones ----

func (e *Engine) webHandler() http.Handler {
	// Files left by an earlier run can't be offered any more.
	_ = os.RemoveAll(e.dataPath("Waiting"))
	join, _ := fs.Sub(e.opt.Web, "join")
	page := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			b, err := fs.ReadFile(join, name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(b)
		}
	}
	mux := http.NewServeMux()
	mux.Handle("GET /s/", http.StripPrefix("/s/", http.FileServerFS(join)))
	mux.HandleFunc("GET /j/{code}", page("join.html"))
	mux.HandleFunc("GET /join/{code}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"ok": e.validCode(r.PathValue("code")), "pc": e.cfg.settings().Name, "port": e.opt.Port, "hosts": e.hosts(), "app": e.apk() != nil}, nil)
	})
	mux.HandleFunc("POST /join/{code}", func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			Name string `json:"name"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&p)
		d := Device{ID: "web-" + randomID(9), Name: clean(p.Name, "iPhone"), Kind: "iphone"}
		key, err := e.redeem(r.PathValue("code"), d)
		if err != nil {
			reply(w, nil, err)
			return
		}
		e.webPhone(&d).touch()
		e.changed()
		reply(w, map[string]string{"to": "/i/" + key}, nil)
	})
	mux.HandleFunc("GET /Tandem.apk", func(w http.ResponseWriter, r *http.Request) {
		b := e.apk()
		if b == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		w.Header().Set("Content-Disposition", `attachment; filename="Tandem.apk"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		_, _ = w.Write(b)
	})
	// Lets the page find out whether this computer also answers to its name,
	// which keeps a home screen icon working when the address changes.
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_, _ = w.Write([]byte(e.cfg.PCID))
	})

	phone := func(h func(*webPhone, *Device, http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			d := e.cfg.byKey(r.PathValue("key"))
			if d == nil || d.Kind != "iphone" {
				http.Error(w, "This phone isn't connected to the computer any more.", http.StatusGone)
				return
			}
			p := e.webPhone(d)
			p.touch()
			h(p, d, w, r)
		}
	}
	iphone := page("iphone.html")
	mux.HandleFunc("GET /i/{key}", iphone)
	mux.HandleFunc("GET /i/{key}/state", phone(func(p *webPhone, d *Device, w http.ResponseWriter, r *http.Request) {
		st := p.state()
		if h, err := os.Hostname(); err == nil {
			st["local"] = fmt.Sprintf("http://%s.local:%d", strings.ToLower(h), e.opt.Port+1)
		}
		st["pcid"] = e.cfg.PCID
		reply(w, st, nil)
	}))
	mux.HandleFunc("GET /i/{key}/events", phone(func(p *webPhone, d *Device, w http.ResponseWriter, r *http.Request) {
		fl, ok := w.(http.Flusher)
		if !ok {
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		c := make(chan struct{}, 1)
		c <- struct{}{}
		p.mu.Lock()
		p.subs[c] = true
		p.mu.Unlock()
		e.changed()
		defer func() {
			p.mu.Lock()
			delete(p.subs, c)
			p.seen = time.Now().Add(-10 * time.Second)
			p.mu.Unlock()
			d.LastSeen = time.Now()
			if e.cfg.device(d.ID) != nil {
				_ = e.cfg.put(*d)
			}
			time.AfterFunc(6*time.Second, e.changed)
		}()
		for {
			select {
			case <-c:
				b, _ := json.Marshal(p.state())
				if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
					return
				}
			case <-time.After(12 * time.Second):
				if _, err := io.WriteString(w, ": still here\n\n"); err != nil {
					return
				}
			case <-r.Context().Done():
				return
			case <-e.closed:
				return
			}
			fl.Flush()
		}
	}))
	mux.HandleFunc("POST /i/{key}/clip", phone(func(p *webPhone, d *Device, w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err == nil && len(strings.TrimSpace(string(b))) == 0 {
			err = errors.New("there's nothing to send yet")
		}
		if err == nil {
			e.clipFrom(d.ID, d.Name, string(b))
		}
		reply(w, nil, err)
	}))
	mux.HandleFunc("POST /i/{key}/upload", phone(func(p *webPhone, d *Device, w http.ResponseWriter, r *http.Request) {
		if r.ContentLength < 0 {
			reply(w, nil, errors.New("the size of the file is missing"))
			return
		}
		rc := http.NewResponseController(w)
		t, err := e.save(d, r.URL.Query().Get("name"), r.ContentLength, r.Body, func(dur time.Duration) { _ = rc.SetReadDeadline(time.Now().Add(dur)) })
		reply(w, t.snapshot(), err)
	}))
	mux.HandleFunc("GET /i/{key}/file/{id}/{name}", phone(func(p *webPhone, d *Device, w http.ResponseWriter, r *http.Request) {
		for _, f := range p.files() {
			if f.ID != r.PathValue("id") {
				continue
			}
			file, err := os.Open(f.path)
			if err != nil {
				break
			}
			defer file.Close()
			kind := "attachment"
			if r.URL.Query().Has("view") && strings.HasPrefix(f.Mime, "image/") && !strings.Contains(f.Mime, "svg") {
				kind = "inline"
			}
			ct := f.Mime
			if ct == "" || strings.Contains(ct, "html") || strings.Contains(ct, "svg") || strings.Contains(ct, "xml") {
				ct = "application/octet-stream"
			}
			w.Header().Set("Content-Type", ct)
			w.Header().Set("Content-Disposition", mime.FormatMediaType(kind, map[string]string{"filename": f.Name}))
			http.ServeContent(w, r, "", f.At, file)
			if kind == "attachment" {
				p.mu.Lock()
				for i := range p.shared {
					if p.shared[i].ID == f.ID {
						p.shared[i].Taken = true
					}
				}
				p.wake()
				p.mu.Unlock()
				e.changed()
			}
			return
		}
		http.Error(w, "This file isn't on the computer any more.", http.StatusNotFound)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		if o := r.Header.Get("Origin"); r.Method != "GET" && o != "" && o != "http://"+r.Host {
			http.Error(w, "wrong origin", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

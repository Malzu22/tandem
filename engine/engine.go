// Package engine is Tandem's core: it pairs phones with this computer, keeps
// the link to them, and serves the interface on the computer and on an iPhone.
package engine

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/Malzu22/tandem/iphone"
)

// Version is a variable so that tests can pretend to be an older one.
var Version = "1.3.0"

const defaultPort = 47820

// Desktop is what the engine needs from the operating system.
type Desktop interface {
	SetClipboard(text string) error
	Toast(title, text string)
	Open(path string) error
	Reveal(path string) error
	PickFolder(title string) (string, error)
	SetStartup(on bool) error
	ShowWindow()
	Quit()
}

type Options struct {
	DataDir  string
	Defaults Settings
	Port     int // phones; the web page for phones uses Port+1
	UIPort   int // 0 picks a free one
	Token    string
	Desktop  Desktop
	Web      fs.FS // web/ui, web/join and web/apk
	Hosts    []string
	Radio    iphone.Radio // for an iPhone; nil if this computer can't
}

type Engine struct {
	opt  Options
	cfg  *config
	cert tls.Certificate
	fp   string

	mu        sync.Mutex
	sessions  map[string]*session
	web       map[string]*webPhone
	transfers []*Transfer
	clips     []Clip
	lastClip  string
	pair      *pairing
	views     map[*view]bool
	books     map[string]*chatBook
	dirty     bool
	thumbs    *byteCache

	phoneL, webL, uiL net.Listener
	udp               []net.PacketConn
	uiSrv, webSrv     *http.Server
	closed            chan struct{}
	once              sync.Once
	reports           sync.Once
	stateWake         chan struct{}
	busy              sync.WaitGroup // connections from phones
}

// Clip is something that was copied.
type Clip struct {
	Text string    `json:"text"`
	From string    `json:"from"` // device id, or "pc"
	At   time.Time `json:"at"`
}

type pairing struct {
	Code    string
	Expires time.Time
	Done    string // id of the phone that used it
}

func New(o Options) (*Engine, error) {
	if o.Port == 0 {
		o.Port = defaultPort
	}
	if o.Token == "" {
		o.Token = randomID(24)
	}
	cfg, err := loadConfig(o.DataDir, o.Defaults)
	if err != nil {
		return nil, err
	}
	cert, fp, err := certificate(o.DataDir)
	if err != nil {
		return nil, err
	}
	e := &Engine{
		opt: o, cfg: cfg, cert: cert, fp: fp,
		sessions: map[string]*session{}, web: map[string]*webPhone{}, views: map[*view]bool{}, books: map[string]*chatBook{},
		thumbs: newByteCache(80 << 20), closed: make(chan struct{}), stateWake: make(chan struct{}, 1),
	}
	return e, nil
}

// Start opens the network ports. Windows keeps some ranges of ports for itself,
// so if the usual port isn't available it tries others, far apart.
func (e *Engine) Start() error {
	var err error
	ports := []int{e.opt.Port}
	if e.cfg.Port != 0 && e.opt.Port == defaultPort {
		ports = []int{e.cfg.Port, defaultPort}
	}
	for i := 1; i < 6; i++ {
		ports = append(ports, e.opt.Port+i*2)
	}
	ports = append(ports, 38820, 28820, 21820, 15820, 8820)
	for _, p := range ports {
		if e.phoneL, err = net.Listen("tcp", fmt.Sprintf(":%d", p)); err != nil {
			continue
		}
		if e.webL, err = net.Listen("tcp", fmt.Sprintf(":%d", p+1)); err == nil {
			e.opt.Port = p
			break
		}
		e.phoneL.Close()
	}
	if err != nil {
		return fmt.Errorf("couldn't open a network port: %w", err)
	}
	if e.cfg.Port != e.opt.Port {
		e.cfg.Port = e.opt.Port
		if err := e.cfg.save(); err != nil {
			return err
		}
	}
	// The window keeps small things for its address, so the address stays the same if it can.
	want := e.opt.UIPort
	if want == 0 {
		want = e.cfg.UIPort
	}
	if e.uiL, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", want)); err != nil {
		if e.uiL, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return err
		}
	}
	if p := e.UIPort(); p != e.cfg.UIPort && e.opt.UIPort == 0 {
		e.cfg.UIPort = p
		_ = e.cfg.save()
	}
	e.uiSrv = &http.Server{Handler: e.uiHandler(), ReadHeaderTimeout: 10 * time.Second}
	e.webSrv = &http.Server{Handler: e.webHandler(), ReadHeaderTimeout: 10 * time.Second}
	go e.uiSrv.Serve(e.uiL)
	go e.webSrv.Serve(e.webL)
	go e.acceptPhones()
	for _, p := range []int{defaultPort, e.opt.Port} { // phones ask at both
		if c, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", p)); err == nil {
			e.udp = append(e.udp, c)
			go e.answerDiscovery(c)
		}
	}
	go e.pushState()
	go e.housekeeping()
	for _, d := range e.cfg.list() {
		if d.Kind == "iphone" {
			e.startApple(d)
		}
	}
	return nil
}

func (e *Engine) Close() {
	e.once.Do(func() {
		close(e.closed)
		for _, l := range []net.Listener{e.phoneL, e.webL, e.uiL} {
			if l != nil {
				l.Close()
			}
		}
		for _, c := range e.udp {
			c.Close()
		}
		if e.uiSrv != nil {
			e.uiSrv.Close()
			e.webSrv.Close()
		}
		e.mu.Lock()
		for _, s := range e.sessions {
			s.end()
		}
		books := e.books
		e.mu.Unlock()
		for _, b := range books {
			b.save()
		}
		done := make(chan struct{})
		go func() { e.busy.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})
}

func (e *Engine) UIPort() int { return e.uiL.Addr().(*net.TCPAddr).Port }
func (e *Engine) UIURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/?k=%s", e.UIPort(), e.opt.Token)
}
func (e *Engine) Token() string      { return e.opt.Token }
func (e *Engine) Settings() Settings { return e.cfg.settings() }

// ---- state for the interface ----

type deviceState struct {
	Device
	Online bool            `json:"online"`
	Info   json.RawMessage `json:"info,omitempty"`
	Media  json.RawMessage `json:"media,omitempty"`
	Call   json.RawMessage `json:"call,omitempty"`
	Mirror json.RawMessage `json:"mirror,omitempty"`
	Camera json.RawMessage `json:"camera,omitempty"`
	Notifs []*Notif        `json:"notifs"`
	Shared []sharedFile    `json:"shared,omitempty"`
	Radio  *bluetooth      `json:"radio,omitempty"` // an iPhone's Bluetooth
	Page   bool            `json:"page,omitempty"`  // an iPhone's web page is open
}

func (e *Engine) state() map[string]any {
	devs := e.cfg.list()
	sort.SliceStable(devs, func(i, j int) bool { return devs[i].Added.Before(devs[j].Added) })
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]deviceState, 0, len(devs))
	for _, d := range devs {
		d.KeyHash = ""
		ds := deviceState{Device: d, Notifs: []*Notif{}}
		if s := e.sessions[d.ID]; s != nil {
			ds.Online = true
			ds.Info, ds.Media, ds.Call, ds.Mirror, ds.Camera = s.info, s.media, s.call, s.mirror, s.camera
			ds.Notifs = s.sortedNotifs()
			if s.apple != nil {
				ds.Online = s.apple.online()
				ds.Radio = &bluetooth{Name: d.BTName, Status: s.apple.link.Status()}
			}
		}
		if w := e.web[d.ID]; w != nil {
			ds.Page = w.online()
			ds.Online = ds.Online || ds.Page
			ds.Shared = w.files()
		}
		out = append(out, ds)
	}
	tr := make([]TransferInfo, 0, len(e.transfers))
	for i := len(e.transfers) - 1; i >= 0; i-- {
		tr = append(tr, e.transfers[i].snapshot())
	}
	clips := e.clips
	if clips == nil {
		clips = []Clip{}
	}
	st := map[string]any{
		"t":         "state",
		"version":   Version,
		"pcid":      e.cfg.PCID,
		"settings":  e.cfg.settings(),
		"devices":   out,
		"transfers": tr,
		"clips":     clips,
		"hasApp":    e.apk() != nil,
		"bluetooth": e.opt.Radio != nil,
	}
	if e.pair != nil {
		st["pairedAs"] = e.pair.Done
	}
	return st
}

func (e *Engine) changed() {
	select {
	case e.stateWake <- struct{}{}:
	default:
	}
}

// pushState sends the state to open windows, at most about 20 times a second.
func (e *Engine) pushState() {
	for {
		select {
		case <-e.closed:
			return
		case <-e.stateWake:
		}
		time.Sleep(50 * time.Millisecond)
		b, err := json.Marshal(e.state())
		if err != nil {
			log.Print("state: ", err)
			continue
		}
		e.broadcast(b)
	}
}

func (e *Engine) housekeeping() {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-e.closed:
			return
		case <-t.C:
		}
		e.mu.Lock()
		web := make([]*webPhone, 0, len(e.web))
		for _, w := range e.web {
			web = append(web, w)
		}
		e.mu.Unlock()
		for _, w := range web {
			w.expire()
		}
		if len(web) > 0 {
			e.changed()
		}
	}
}

// ---- clipboard ----

// Copied is called when something was copied on this computer.
func (e *Engine) Copied(text string) {
	if text == "" || len(text) > 200_000 {
		return
	}
	e.mu.Lock()
	same := text == e.lastClip
	e.lastClip = text
	e.mu.Unlock()
	if same || !e.cfg.settings().AutoClip {
		return
	}
	e.addClip(Clip{Text: text, From: "pc", At: time.Now()})
	e.sendClip(text, "")
}

// sendClip puts text on the clipboard of one phone, or of every phone.
func (e *Engine) sendClip(text, device string) int {
	n := 0
	e.mu.Lock()
	var to []*session
	for id, s := range e.sessions {
		if device == "" || device == id {
			to = append(to, s)
		}
	}
	for id, w := range e.web {
		if device == "" || device == id {
			w.setClip(text)
			n++
		}
	}
	e.mu.Unlock()
	for _, s := range to {
		if s.notify("clip", map[string]any{"text": text}) == nil {
			n++
		}
	}
	return n
}

func (e *Engine) clipFrom(device, name, text string) {
	if text == "" {
		return
	}
	e.mu.Lock()
	e.lastClip = text
	e.mu.Unlock()
	if err := e.opt.Desktop.SetClipboard(text); err != nil {
		log.Print("clipboard: ", err)
	}
	e.addClip(Clip{Text: text, From: device, At: time.Now()})
	e.broadcastJSON(map[string]any{"t": "toast", "text": "Copied from " + name + ". Paste it anywhere."})
}

func (e *Engine) addClip(c Clip) {
	e.mu.Lock()
	keep := []Clip{c}
	for _, x := range e.clips {
		if x.Text != c.Text && len(keep) < 25 {
			keep = append(keep, x)
		}
	}
	e.clips = keep
	e.mu.Unlock()
	e.changed()
}

// ---- pairing ----

func (e *Engine) startPairing() *pairing {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.pair == nil || e.pair.Done != "" || time.Until(e.pair.Expires) < 2*time.Minute {
		e.pair = &pairing{Code: randomID(9), Expires: time.Now().Add(15 * time.Minute)}
	}
	return e.pair
}

var errPair = errors.New("this code has expired. Show a new one on the computer and scan that")

func (e *Engine) validCode(code string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.pair != nil && e.pair.Done == "" && code != "" && e.pair.Code == code && time.Now().Before(e.pair.Expires)
}

// redeem uses the one-time code up and returns the new device's key.
func (e *Engine) redeem(code string, d Device) (string, error) {
	e.mu.Lock()
	if e.pair == nil || e.pair.Done != "" || code == "" || e.pair.Code != code || time.Now().After(e.pair.Expires) {
		e.mu.Unlock()
		return "", errPair
	}
	e.pair.Done = d.ID
	e.mu.Unlock()
	key := randomID(32)
	d.KeyHash = hashKey(key)
	d.Added, d.LastSeen = time.Now(), time.Now()
	if err := e.cfg.put(d); err != nil {
		return "", err
	}
	e.changed()
	return key, nil
}

func (e *Engine) forget(id string) error {
	e.mu.Lock()
	s := e.sessions[id]
	w := e.web[id]
	delete(e.sessions, id)
	delete(e.web, id)
	e.mu.Unlock()
	if s != nil {
		_ = s.notify("forget", nil)
		time.AfterFunc(300*time.Millisecond, s.end)
	}
	if w != nil {
		w.close()
	}
	err := e.cfg.remove(id)
	e.dropBook(id)
	e.changed()
	return err
}

// hosts lists this computer's addresses, the most likely one first.
func (e *Engine) hosts() []string {
	if len(e.opt.Hosts) > 0 {
		return e.opt.Hosts
	}
	var out []string
	add := func(ip net.IP) {
		if ip = ip.To4(); ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			return
		}
		for _, x := range out {
			if x == ip.String() {
				return
			}
		}
		out = append(out, ip.String())
	}
	// The address used to reach the internet; no packet is sent.
	if c, err := net.Dial("udp4", "8.8.8.8:53"); err == nil {
		add(c.LocalAddr().(*net.UDPAddr).IP)
		c.Close()
	}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok {
				add(n.IP)
			}
		}
	}
	if out == nil {
		out = []string{"127.0.0.1"}
	}
	return out
}

func (e *Engine) apk() []byte {
	b, err := fs.ReadFile(e.opt.Web, "apk/Tandem.apk")
	if err != nil {
		return nil
	}
	return b
}

func (e *Engine) dataPath(p ...string) string {
	return filepath.Join(append([]string{e.opt.DataDir}, p...)...)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

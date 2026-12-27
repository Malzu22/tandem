package engine

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

type fakeDesktop struct{ clip chan string }

func (f *fakeDesktop) SetClipboard(t string) error       { f.clip <- t; return nil }
func (f *fakeDesktop) Toast(string, string)              {}
func (f *fakeDesktop) Open(string) error                 { return nil }
func (f *fakeDesktop) Reveal(string) error               { return nil }
func (f *fakeDesktop) PickFolder(string) (string, error) { return "", nil }
func (f *fakeDesktop) SetStartup(bool) error             { return nil }
func (f *fakeDesktop) ShowWindow()                       {}
func (f *fakeDesktop) Quit()                             {}

func start(t *testing.T) (*Engine, *fakeDesktop) {
	t.Helper()
	d := &fakeDesktop{clip: make(chan string, 10)}
	e, err := New(Options{DataDir: t.TempDir(), Port: 20000 + int(time.Now().UnixNano()/1000%6000)*2, Desktop: d, Hosts: []string{"127.0.0.1"},
		Defaults: Settings{Name: "Test PC", DownloadDir: filepath.Join(t.TempDir(), "in"), AutoClip: true},
		Web:      fstest.MapFS{"ui/index.html": {Data: []byte("ui")}, "join/join.html": {Data: []byte("join")}, "join/iphone.html": {Data: []byte("iphone")}, "apk/Tandem.apk": {Data: []byte("apk")}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e, d
}

func dial(e *Engine, fp string, h Hello) (*Frames, Welcome, error) {
	c, err := tls.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", e.opt.Port), &tls.Config{InsecureSkipVerify: true, VerifyConnection: func(s tls.ConnectionState) error {
		if Fingerprint(s.PeerCertificates[0].Raw) != fp {
			return errors.New("wrong computer")
		}
		return nil
	}})
	if err != nil {
		return nil, Welcome{}, err
	}
	h.T, h.Device = "hello", "phone-1"
	f := NewFrames(c)
	_ = f.WriteJSON(h)
	var w Welcome
	err = f.ReadJSON(&w)
	return f, w, err
}

func pairPhone(t *testing.T, e *Engine) (*Frames, string) {
	t.Helper()
	p := e.startPairing()
	f, w, err := dial(e, e.fp, Hello{Role: "control", Pair: p.Code, Name: "Phone"})
	if err != nil || w.T != "ok" || w.Key == "" {
		t.Fatal("pairing failed", w, err)
	}
	for i := 0; e.session("phone-1") == nil; i++ {
		if i > 100 {
			t.Fatal("no session")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return f, w.Key
}

func ui(t *testing.T, e *Engine, method, path string, body io.Reader) (int, string) {
	t.Helper()
	r, _ := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d/%s", e.UIPort(), path), body)
	r.Header.Set("X-Tandem-Token", e.Token())
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestPairingIsStrict(t *testing.T) {
	e, _ := start(t)
	if _, _, err := dial(e, "someone else", Hello{}); err == nil {
		t.Fatal("the phone accepted another certificate")
	}
	if _, w, _ := dial(e, e.fp, Hello{Role: "control", Key: "guess"}); w.T != "no" {
		t.Fatal("an unknown phone got in")
	}
	if _, w, _ := dial(e, e.fp, Hello{Role: "control", Pair: "guess"}); w.T != "no" {
		t.Fatal("a wrong code was accepted")
	}
	code := e.startPairing().Code
	_, key := pairPhone(t, e)
	if _, w, _ := dial(e, e.fp, Hello{Role: "control", Pair: code}); w.T != "no" {
		t.Fatal("a code worked twice")
	}
	if _, w, _ := dial(e, e.fp, Hello{Role: "control", Key: key}); w.T != "ok" {
		t.Fatal("the paired phone was refused")
	}
	if err := e.forget("phone-1"); err != nil {
		t.Fatal(err)
	}
	if _, w, _ := dial(e, e.fp, Hello{Role: "control", Key: key}); w.T != "no" {
		t.Fatal("a removed phone got in")
	}
}

func TestInterfaceIsPrivate(t *testing.T) {
	e, _ := start(t)
	base := fmt.Sprintf("http://127.0.0.1:%d/state", e.UIPort())
	try := func(change func(*http.Request)) int {
		r, _ := http.NewRequest("GET", base, nil)
		change(r)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := try(func(*http.Request) {}); c != 403 {
		t.Fatal("no token:", c)
	}
	if c := try(func(r *http.Request) { r.Header.Set("X-Tandem-Token", e.Token()) }); c != 200 {
		t.Fatal("token:", c)
	}
	if c := try(func(r *http.Request) { r.Header.Set("X-Tandem-Token", e.Token()); r.Host = "evil.example" }); c != 403 {
		t.Fatal("other host name:", c)
	}
	if c := try(func(r *http.Request) {
		r.Header.Set("X-Tandem-Token", e.Token())
		r.Header.Set("Origin", "http://evil.example")
	}); c != 403 {
		t.Fatal("other page:", c)
	}
	// The part that phones reach must not have any of it.
	for _, p := range []string{"state", "ws", "do/pair", "phone/phone-1/sms.threads", "i/guess/state"} {
		res, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/%s", e.opt.Port+1, p))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == 200 {
			t.Fatal("open to the network:", p)
		}
	}
}

func TestRequestsAndNotifications(t *testing.T) {
	e, d := start(t)
	f, _ := pairPhone(t, e)
	go func() {
		for {
			var m Msg
			if f.ReadJSON(&m) != nil {
				return
			}
			if m.T == "req" {
				r := Msg{T: "res", ID: m.ID, R: json.RawMessage(`[{"id":1}]`)}
				if m.M == "contacts" {
					r = Msg{T: "res", ID: m.ID, E: "permission:contacts"}
				}
				_ = f.WriteJSON(r)
			}
		}
	}()
	if c, b := ui(t, e, "POST", "phone/phone-1/sms.threads", nil); c != 200 || !strings.Contains(b, `"id":1`) {
		t.Fatal(c, b)
	}
	if c, b := ui(t, e, "POST", "phone/phone-1/contacts", nil); c == 200 || !strings.Contains(b, "permission:contacts") {
		t.Fatal(c, b)
	}
	_ = f.WriteJSON(Msg{T: "notif", P: json.RawMessage(`{"key":"a","app":"Chat","title":"Hi","text":"there"}`)})
	_ = f.WriteJSON(Msg{T: "clip", P: json.RawMessage(`{"text":"from the phone"}`)})
	if got := <-d.clip; got != "from the phone" {
		t.Fatal(got)
	}
	e.Copied("from the phone") // Windows reports our own change; it must not bounce back
	if _, b := ui(t, e, "GET", "state", nil); !strings.Contains(b, `"title":"Hi"`) || strings.Contains(b, `"from":"pc"`) {
		t.Fatal(b)
	}
	f.Conn.Close()
	time.Sleep(100 * time.Millisecond)
	if c, b := ui(t, e, "POST", "phone/phone-1/apps", nil); c == 200 || !strings.Contains(b, "offline") {
		t.Fatal(c, b)
	}
}

func TestFilesBothWays(t *testing.T) {
	e, _ := start(t)
	f, key := pairPhone(t, e)
	data := make([]byte, 5_000_000)
	_, _ = rand.Read(data)

	// phone to computer, twice with the same dangerous name
	for i, want := range []string{"car.jpg", "car (2).jpg"} {
		u, w, err := dial(e, e.fp, Hello{Role: "file", Key: key, Dir: "up", File: `..\..\Windows\car.jpg`, Size: int64(len(data))})
		if err != nil || w.T != "ok" {
			t.Fatal(w, err)
		}
		_, _ = u.Conn.Write(data)
		var a Welcome
		if err := u.ReadJSON(&a); err != nil || a.T != "ok" {
			t.Fatal(a, err)
		}
		got, err := os.ReadFile(filepath.Join(e.Settings().DownloadDir, want))
		if err != nil || !bytes.Equal(got, data) {
			t.Fatal(i, "not saved intact:", err)
		}
	}
	// a connection that breaks leaves nothing behind
	u, _, _ := dial(e, e.fp, Hello{Role: "file", Key: key, Dir: "up", File: "half.bin", Size: int64(len(data))})
	_, _ = u.Conn.Write(data[:1000])
	u.Conn.Close()
	time.Sleep(200 * time.Millisecond)
	if l, _ := os.ReadDir(e.Settings().DownloadDir); len(l) != 2 {
		t.Fatal("left something behind", l)
	}

	// computer to phone
	got := make(chan []byte, 1)
	go func() {
		for {
			var m Msg
			if f.ReadJSON(&m) != nil {
				return
			}
			if m.T == "offer" {
				var o struct {
					Transfer string
					Size     int64
				}
				_ = json.Unmarshal(m.P, &o)
				d, _, _ := dial(e, e.fp, Hello{Role: "file", Key: key, Dir: "down", Transfer: o.Transfer})
				b := make([]byte, o.Size)
				_, _ = io.ReadFull(d.R, b)
				_ = d.WriteJSON(Welcome{T: "ok"})
				got <- b
			}
		}
	}()
	if c, b := ui(t, e, "POST", "send?d=phone-1&name=a.bin&size="+fmt.Sprint(len(data)), bytes.NewReader(data)); c != 200 {
		t.Fatal(c, b)
	}
	if !bytes.Equal(<-got, data) {
		t.Fatal("changed on the way")
	}
}

func TestIPhone(t *testing.T) {
	e, d := start(t)
	base := fmt.Sprintf("http://127.0.0.1:%d", e.opt.Port+1)
	code := e.startPairing().Code
	res, err := http.Post(base+"/join/"+code, "application/json", strings.NewReader(`{"name":"iPhone"}`))
	if err != nil {
		t.Fatal(err)
	}
	var j struct{ To string }
	_ = json.NewDecoder(res.Body).Decode(&j)
	res.Body.Close()
	if !strings.HasPrefix(j.To, "/i/") {
		t.Fatal("no page", j)
	}
	post := func(p, body string) (int, string) {
		r, err := http.Post(base+j.To+p, "application/octet-stream", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	if c, b := post("/clip", "أهلا from iPhone"); c != 200 || <-d.clip != "أهلا from iPhone" {
		t.Fatal(c, b)
	}
	if c, b := post("/upload?name="+url.QueryEscape("IMG 1.HEIC"), "picture"); c != 200 {
		t.Fatal(c, b)
	}
	if b, err := os.ReadFile(filepath.Join(e.Settings().DownloadDir, "IMG 1.HEIC")); string(b) != "picture" {
		t.Fatal(err)
	}
	id := e.cfg.list()[0].ID
	if c, b := ui(t, e, "POST", "send?d="+id+"&name=doc.pdf&size=5&mime=application/pdf", strings.NewReader("hello")); c != 200 {
		t.Fatal(c, b)
	}
	e.Copied("for the iPhone")
	r, _ := http.Get(base + j.To + "/state")
	var st struct {
		Clip  string
		Files []sharedFile
	}
	_ = json.NewDecoder(r.Body).Decode(&st)
	r.Body.Close()
	if st.Clip != "for the iPhone" || len(st.Files) != 1 {
		t.Fatal(st)
	}
	r, _ = http.Get(base + j.To + "/file/" + st.Files[0].ID + "/doc.pdf")
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if string(b) != "hello" || !strings.HasPrefix(r.Header.Get("Content-Disposition"), "attachment") {
		t.Fatal(string(b), r.Header)
	}
	_ = e.forget(id)
	if r, _ := http.Get(base + j.To + "/state"); r.StatusCode != http.StatusGone {
		t.Fatal("still connected after it was removed")
	}
}

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"a/b/c.txt": "c.txt", `x\y.txt`: "y.txt", "..": "file", "": "file", "con.txt": "_con.txt", "a:b?.jpg": "a_b_.jpg", "صورة.jpg": "صورة.jpg", ".hidden": "hidden", "end. . ": "end", "LPT1": "_LPT1",
	} {
		if got := safeName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// A window that lost the thread gets nothing until the next complete picture.
func TestVideoLost(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	go io.Copy(io.Discard, b)
	s := &session{f: NewFrames(a)}
	st := newStream(s, "mirror", time.Hour)
	w := st.watch()
	if !st.waiting(w) {
		t.Fatal("a new window should wait for a complete picture")
	}
	st.mu.Lock()
	w.need = false
	st.mu.Unlock()
	st.lost(w)
	if !st.waiting(w) {
		t.Fatal("it should wait again")
	}
	st.unwatch(w)
	st.stop.Stop()
}

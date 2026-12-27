package engine

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"log"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

// Notif is a notification on the phone.
type Notif struct {
	Key     string   `json:"key"`
	Pkg     string   `json:"pkg"`
	App     string   `json:"app"`
	Title   string   `json:"title"`
	Text    string   `json:"text"`
	Time    int64    `json:"time"`
	Kind    string   `json:"kind,omitempty"` // Android's category: "msg", "navigation", "call"...
	Ongoing bool     `json:"ongoing,omitempty"`
	Silent  bool     `json:"silent,omitempty"`
	Old     bool     `json:"old,omitempty"`   // was already there when the phone connected
	Fixed   bool     `json:"fixed,omitempty"` // can't be cleared from here
	Actions []Action `json:"actions,omitempty"`

	Chat *ChatInfo `json:"chat,omitempty"`
}

type Action struct {
	I     int    `json:"i"`
	Title string `json:"title"`
	Reply bool   `json:"reply,omitempty"`
}

// session is a connected phone: an Android phone with the app, or an iPhone over Bluetooth.
type session struct {
	e     *Engine
	id    string
	name  string
	f     *Frames // nil for an iPhone
	apple *apple  // nil for an Android phone

	// guarded by e.mu
	info, media, call, mirror, camera json.RawMessage
	notifs                            map[string]*Notif

	pmu     sync.Mutex
	nextID  int64
	pending map[int64]chan Msg

	screen, cam *stream

	twinMu sync.Mutex
	twins  map[string]string // ordinary texts, and the chat with the same person
}

// end closes the connection.
func (s *session) end() {
	if s.apple != nil {
		s.apple.link.Close()
	} else {
		s.f.Conn.Close()
	}
}

func (e *Engine) acceptPhones() {
	cfg := &tls.Config{Certificates: []tls.Certificate{e.cert}, MinVersion: tls.VersionTLS12}
	for {
		c, err := e.phoneL.Accept()
		if err != nil {
			select {
			case <-e.closed:
				return
			default:
				time.Sleep(200 * time.Millisecond)
				continue
			}
		}
		if t, ok := c.(*net.TCPConn); ok {
			_ = t.SetNoDelay(true)
		}
		e.busy.Add(1)
		go func() {
			defer e.busy.Done()
			e.servePhone(tls.Server(c, cfg))
		}()
	}
}

func (e *Engine) servePhone(c net.Conn) {
	keep := false
	defer func() {
		if !keep {
			c.Close()
		}
	}()
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	f := NewFrames(c)
	var h Hello
	if err := f.ReadJSON(&h); err != nil || h.T != "hello" {
		return
	}
	no := func(why string) { _ = f.WriteJSON(Welcome{T: "no", Why: why}) }

	w := Welcome{T: "ok", PC: e.cfg.settings().Name, PCID: e.cfg.PCID, Hosts: e.hosts()}
	var dev *Device
	switch {
	case h.Pair != "" && h.Role == "control":
		if h.Device == "" || len(h.Device) > 80 {
			no("bad device")
			return
		}
		key, err := e.redeem(h.Pair, Device{ID: h.Device, Name: clean(h.Name, "Phone"), Kind: "android", Model: clean(h.Model, "")})
		if err != nil {
			no("code")
			return
		}
		w.Key = key
		dev = e.cfg.device(h.Device)
	default:
		dev = e.cfg.byKey(h.Key)
	}
	if dev == nil || dev.Kind != "android" {
		no("unpaired")
		return
	}
	_ = c.SetDeadline(time.Time{})
	switch h.Role {
	case "control":
		if err := f.WriteJSON(w); err != nil {
			return
		}
		if n := clean(h.Name, ""); n != "" && n != dev.Name {
			dev.Name = n
		}
		dev.LastSeen = time.Now()
		_ = e.cfg.put(*dev)
		e.runSession(dev, f)
	case "file":
		if h.Dir == "up" {
			e.receiveFile(dev, h, f)
		} else if !e.deliver(h.Transfer, f) {
			no("gone")
		} else {
			keep = true // the sender closes it
		}
	case "video", "camera":
		e.mu.Lock()
		s := e.sessions[dev.ID]
		e.mu.Unlock()
		if s == nil {
			no("offline")
			return
		}
		if err := f.WriteJSON(w); err != nil {
			return
		}
		if h.Role == "camera" {
			s.cam.run(f)
		} else {
			s.screen.run(f)
		}
	default:
		no("role")
	}
}

func (e *Engine) runSession(dev *Device, f *Frames) {
	s := &session{e: e, id: dev.ID, name: dev.Name, f: f, notifs: map[string]*Notif{}, pending: map[int64]chan Msg{}}
	s.screen, s.cam = newStream(s, "mirror", 3*time.Minute), newStream(s, "cam", 5*time.Second)
	e.mu.Lock()
	old := e.sessions[dev.ID]
	e.sessions[dev.ID] = s
	e.mu.Unlock()
	if old != nil {
		old.end()
	}
	log.Printf("%s connected", dev.Name)
	e.changed()

	stop := make(chan struct{})
	go func() { // keeps the link alive, and notices quickly when it's gone
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if f.WriteJSON(Msg{T: "ping"}) != nil {
					f.Conn.Close()
					return
				}
			}
		}
	}()
	for {
		_ = f.Conn.SetReadDeadline(time.Now().Add(65 * time.Second))
		k, b, err := f.Read()
		if err != nil {
			break
		}
		if k != FrameJSON {
			continue
		}
		var m Msg
		if json.Unmarshal(b, &m) == nil {
			s.handle(m)
		}
	}
	close(stop)
	f.Conn.Close()
	s.failPending()
	e.mu.Lock()
	if e.sessions[dev.ID] == s {
		delete(e.sessions, dev.ID)
	}
	e.mu.Unlock()
	if d := e.cfg.device(dev.ID); d != nil {
		d.LastSeen = time.Now()
		_ = e.cfg.put(*d)
	}
	log.Printf("%s disconnected", dev.Name)
	e.changed()
}

func (s *session) handle(m Msg) {
	e := s.e
	switch m.T {
	case "res":
		s.pmu.Lock()
		ch := s.pending[m.ID]
		delete(s.pending, m.ID)
		s.pmu.Unlock()
		if ch != nil {
			ch <- m
		}
		return
	case "pong":
		return
	case "info", "media", "call", "mirror", "camera":
		p := m.P
		if string(p) == "null" {
			p = nil
		}
		e.mu.Lock()
		switch m.T {
		case "info":
			s.info = p
		case "media":
			s.media = p
		case "call":
			s.call = p
		case "mirror":
			s.mirror = p
		case "camera":
			s.camera = p
		}
		e.mu.Unlock()
		if m.T == "call" {
			s.announceCall(p)
		}
	case "notifs":
		var l []*Notif
		if json.Unmarshal(m.P, &l) != nil {
			return
		}
		e.mu.Lock()
		s.notifs = map[string]*Notif{}
		for _, n := range l {
			if n != nil {
				n.Old = true
				s.notifs[n.Key] = n
			}
		}
		e.mu.Unlock()
		for _, n := range l {
			if n != nil {
				e.book(s.id).addChat(n)
			}
		}
	case "notif":
		var n Notif
		if json.Unmarshal(m.P, &n) != nil || n.Key == "" {
			return
		}
		e.mu.Lock()
		was := s.notifs[n.Key]
		s.notifs[n.Key] = &n
		if len(s.notifs) > 200 {
			all := s.sortedNotifs()
			delete(s.notifs, all[len(all)-1].Key)
		}
		e.mu.Unlock()
		if n.Chat != nil {
			e.book(s.id).addChat(&n)
			e.broadcastJSON(map[string]any{"t": "sms", "device": s.id})
		}
		fresh := was == nil || was.Text != n.Text || was.Title != n.Title
		if fresh && !n.Ongoing && !n.Silent && n.Kind != "call" {
			e.toast(n.Title, n.Text, n.App)
			e.broadcastJSON(map[string]any{"t": "notif", "device": s.id, "n": n})
		}
	case "notif.gone":
		var g struct {
			Key string `json:"key"`
		}
		_ = json.Unmarshal(m.P, &g)
		e.mu.Lock()
		delete(s.notifs, g.Key)
		e.mu.Unlock()
		if s.apple == nil && e.book(s.id).lostNotif(g.Key) {
			e.broadcastJSON(map[string]any{"t": "sms", "device": s.id})
		}
	case "clip":
		var c struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(m.P, &c)
		e.clipFrom(s.id, s.name, c.Text)
	case "sms", "photos", "cal":
		e.broadcastJSON(map[string]any{"t": m.T, "device": s.id})
		return
	case "note": // something the person at the computer should know
		var n struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(m.P, &n)
		if r := []rune(n.Text); len(r) > 0 {
			e.broadcastJSON(map[string]any{"t": "toast", "text": string(r[:min(len(r), 200)]), "bad": true})
		}
		return
	case "forget":
		_ = e.forget(s.id)
	default:
		return
	}
	e.changed()
}

func (s *session) announceCall(p json.RawMessage) {
	var c struct {
		State  string `json:"state"`
		Name   string `json:"name"`
		Number string `json:"number"`
	}
	if json.Unmarshal(p, &c) != nil || c.State != "ringing" {
		return
	}
	who := c.Name
	if who == "" {
		who = c.Number
	}
	if who == "" {
		who = "Unknown number"
	}
	s.e.toast(who, "Calling "+s.name, "")
}

// toast shows a Windows notification, unless Tandem's own window is in front.
func (e *Engine) toast(title, text, app string) {
	if !e.cfg.settings().Toasts || e.focused() {
		return
	}
	if title == "" {
		title = app
	} else if app != "" && !strings.EqualFold(app, title) {
		title += "  |  " + app
	}
	if text == "" {
		text = " "
	}
	e.opt.Desktop.Toast(title, text)
}

func (s *session) sortedNotifs() []*Notif { // e.mu is held
	l := make([]*Notif, 0, len(s.notifs))
	for _, n := range s.notifs {
		l = append(l, n)
	}
	sort.Slice(l, func(i, j int) bool {
		if l[i].Time != l[j].Time {
			return l[i].Time > l[j].Time
		}
		return l[i].Key < l[j].Key
	})
	return l
}

func (s *session) notify(t string, p any) error {
	if s.f == nil {
		return errOffline
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return s.f.WriteJSON(Msg{T: t, P: b})
}

var errOffline = errors.New("offline")

// request asks the phone something and waits for the answer.
func (s *session) request(ctx context.Context, method string, p any) (json.RawMessage, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	if s.apple != nil {
		v, err := s.apple.ask(ctx, method, b)
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	}
	ch := make(chan Msg, 1)
	s.pmu.Lock()
	if s.pending == nil {
		s.pmu.Unlock()
		return nil, errOffline
	}
	s.nextID++
	id := s.nextID
	s.pending[id] = ch
	s.pmu.Unlock()
	defer func() {
		s.pmu.Lock()
		delete(s.pending, id)
		s.pmu.Unlock()
	}()
	if err := s.f.WriteJSON(Msg{T: "req", ID: id, M: method, P: b}); err != nil {
		return nil, errOffline
	}
	select {
	case m := <-ch:
		if m.E != "" {
			return nil, errors.New(m.E)
		}
		return m.R, nil
	case <-ctx.Done():
		return nil, errors.New("timeout")
	}
}

func (s *session) failPending() {
	s.pmu.Lock()
	for _, ch := range s.pending {
		ch <- Msg{E: "offline"}
	}
	s.pending = nil
	s.pmu.Unlock()
}

func (e *Engine) session(id string) *session {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.sessions[id]
}

func clean(s, def string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	if s == "" {
		return def
	}
	return s
}

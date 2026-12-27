package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/Malzu22/tandem/iphone"
)

// An iPhone over Bluetooth. It is made to look like a phone with the app on it:
// what it says becomes the same messages, and what the screens ask is answered
// here instead of on the phone.

type apple struct {
	s        *session
	link     *iphone.Link
	battery  int
	contacts []iphone.Contact
	call     uint32 // the notification of a call
}

// bluetooth is what the screens show about it.
type bluetooth struct {
	Name string `json:"name"`
	iphone.Status
}

func (a *apple) online() bool {
	st := a.link.Status()
	return st.Notes == iphone.Ready || st.Texts == iphone.Ready
}

// listenForReports shows this computer's side of the texts for as long as Tandem
// runs. An iPhone looks for it when it is paired, so it has to be there by then.
func (e *Engine) listenForReports() {
	if e.opt.Radio == nil {
		return
	}
	e.reports.Do(func() {
		go func() {
			for told := false; ; {
				stop, gone, err := e.opt.Radio.Serve(func(addr uint64, c io.ReadWriteCloser) {
					defer c.Close()
					for _, d := range e.cfg.list() {
						if d.BT == addr && addr != 0 {
							if s := e.session(d.ID); s != nil && s.apple != nil {
								s.apple.link.Reports(c)
							}
						}
					}
				})
				if err == nil {
					select {
					case <-gone:
						stop.Close()
					case <-e.closed:
						stop.Close()
						return
					}
				} else if !told {
					told = true
					log.Print("Bluetooth: offering to take texts: ", err)
				}
				select {
				case <-time.After(10 * time.Second):
				case <-e.closed:
					return
				}
			}
		}()
	})
}

func (e *Engine) startApple(d Device) {
	if e.opt.Radio == nil || d.BT == 0 {
		return
	}
	e.listenForReports()
	s := &session{e: e, id: d.ID, name: d.Name, notifs: map[string]*Notif{}, pending: map[int64]chan Msg{}}
	a := &apple{s: s, battery: -1}
	s.apple = a
	ready := make(chan struct{})
	when := func(f func()) { <-ready; f() } // not before a.link is set
	a.link = iphone.Start(e.opt.Radio, iphone.Found{Addr: d.BT, Name: d.BTName}, iphone.Events{
		Status: func(iphone.Status) { when(a.tell) },
		Note:   func(n iphone.Note) { when(func() { a.note(n) }) },
		Gone:   func(uid uint32) { when(func() { a.gone(uid) }) },
		Cleared: func() {
			when(func() { s.handle(say("notifs", []any{})); s.handle(say("call", nil)) })
		},
		Media:    func(m *iphone.Media) { when(func() { a.media(m) }) },
		Battery:  func(v int) { when(func() { e.mu.Lock(); a.battery = v; e.mu.Unlock(); a.tell() }) },
		Texts:    func(l []iphone.Text) { when(func() { a.texts(l) }) },
		Contacts: func(l []iphone.Contact) { when(func() { a.people(l) }) },
	})
	e.mu.Lock()
	old := e.sessions[d.ID]
	e.sessions[d.ID] = s
	e.mu.Unlock()
	close(ready)
	if old != nil {
		old.end()
	}
	a.tell()
}

func say(t string, p any) Msg {
	b, _ := json.Marshal(p)
	return Msg{T: t, P: b}
}

// tell updates what the screens know about the phone itself.
func (a *apple) tell() {
	st := a.link.Status()
	a.s.e.mu.Lock()
	level := a.battery
	a.s.e.mu.Unlock()
	info := map[string]any{"v": Version, "caps": map[string]bool{"notifs": st.Notes == iphone.Ready, "sms": st.Texts == iphone.Ready, "contacts": st.Contacts == iphone.Ready}}
	if level >= 0 {
		info["battery"] = level
	}
	a.s.handle(say("info", info))
	a.s.e.broadcastJSON(map[string]any{"t": "sms", "device": a.s.id})
}

const replyAction = 9 // not one of the iPhone's own

func (a *apple) note(n iphone.Note) {
	switch n.Category {
	case iphone.CategoryIncomingCall, 12:
		state := "ringing"
		if n.Category == 12 {
			state = "active"
		}
		a.s.e.mu.Lock()
		a.call = n.UID
		a.s.e.mu.Unlock()
		a.s.handle(say("call", map[string]any{"state": state, "name": n.Title, "number": n.Text, "since": n.Date.UnixMilli()}))
		return
	}
	x := Notif{Key: strconv.FormatUint(uint64(n.UID), 10), Pkg: n.App, App: n.AppName, Title: n.Title, Text: n.Text, Time: n.Date.UnixMilli(), Silent: n.Silent || n.Old, Old: n.Old, Fixed: n.No == ""}
	if x.App == "" {
		x.App = n.App[strings.LastIndexByte(n.App, '.')+1:]
	}
	if n.Subtitle != "" {
		x.Text = strings.TrimSpace(n.Subtitle + "\n" + n.Text)
	}
	if n.Yes != "" {
		x.Actions = append(x.Actions, Action{I: 0, Title: n.Yes})
	}
	if n.App == iphone.Messages {
		x.Kind = "msg"
		b := a.s.e.book(a.s.id)
		b.addNote(n)
		if n.Subtitle == "" && a.number(n.Title) != "" {
			x.Actions = append(x.Actions, Action{I: replyAction, Title: "Reply", Reply: true})
		}
	}
	a.s.handle(say("notif", x))
	if x.Kind == "msg" {
		a.s.e.broadcastJSON(map[string]any{"t": "sms", "device": a.s.id})
	}
}

func (a *apple) number(name string) string {
	b := a.s.e.book(a.s.id)
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.numberOf(name)
}

func (a *apple) gone(uid uint32) {
	a.s.e.mu.Lock()
	call := a.call == uid && uid != 0
	if call {
		a.call = 0
	}
	a.s.e.mu.Unlock()
	if call {
		a.s.handle(say("call", nil))
		return
	}
	a.s.handle(say("notif.gone", map[string]string{"key": strconv.FormatUint(uint64(uid), 10)}))
}

func (a *apple) media(m *iphone.Media) {
	if m == nil || m.Title == "" {
		a.s.handle(say("media", nil))
		return
	}
	pos := m.Pos
	if m.Playing && !m.At.IsZero() {
		pos += time.Since(m.At)
	}
	a.s.handle(say("media", map[string]any{"title": m.Title, "artist": m.Artist, "album": m.Album, "app": m.App, "playing": m.Playing, "pos": pos.Milliseconds(), "dur": m.Dur.Milliseconds()}))
}

func (a *apple) texts(l []iphone.Text) {
	b := a.s.e.book(a.s.id)
	for _, t := range l {
		b.addText(t)
	}
	// Now that a number is known, its notification can be answered.
	a.s.e.mu.Lock()
	var open []*Notif
	for _, n := range a.s.notifs {
		if n.Kind == "msg" && !strings.Contains(n.Text, "\n") {
			open = append(open, n)
		}
	}
	a.s.e.mu.Unlock()
	for _, n := range open {
		has := false
		for _, x := range n.Actions {
			has = has || x.Reply
		}
		if !has && a.number(n.Title) != "" && !a.group(n) {
			a.s.e.mu.Lock()
			c := *n
			c.Actions = append(append([]Action{}, n.Actions...), Action{I: replyAction, Title: "Reply", Reply: true})
			if a.s.notifs[n.Key] == n {
				a.s.notifs[n.Key] = &c
			}
			a.s.e.mu.Unlock()
		}
	}
	a.s.e.changed()
	a.s.e.broadcastJSON(map[string]any{"t": "sms", "device": a.s.id})
}

// group says whether a notification belongs to a group chat.
func (a *apple) group(n *Notif) bool {
	b := a.s.e.book(a.s.id)
	b.mu.Lock()
	defer b.mu.Unlock()
	first, _, _ := strings.Cut(n.Text, "\n")
	return b.chats["g:"+first] != nil
}

func (a *apple) people(l []iphone.Contact) {
	a.s.e.mu.Lock()
	a.contacts = l
	a.s.e.mu.Unlock()
	a.s.e.book(a.s.id).setContacts(l)
	a.s.e.broadcastJSON(map[string]any{"t": "sms", "device": a.s.id})
}

func (a *apple) send(to, text string) error {
	if to == "" {
		return errors.New("pick who to send it to")
	}
	if err := a.link.Send(to, text); err != nil {
		switch {
		case errors.Is(err, iphone.ErrAway):
			return errOffline
		case err.Error() == "timeout":
			return errors.New("the iPhone didn't say whether it was sent. Look at Messages on it before you try again")
		}
		return fmt.Errorf("the iPhone didn't send it (%w)", err)
	}
	a.s.e.book(a.s.id).addText(iphone.Text{Me: true, With: to, Text: text, Date: time.Now()})
	a.s.e.broadcastJSON(map[string]any{"t": "sms", "device": a.s.id})
	return nil
}

// ask answers what the screens would ask the app on an Android phone.
func (a *apple) ask(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	var p struct {
		Key  string `json:"key"`
		I    int    `json:"i"`
		Text string `json:"text"`
		Cmd  string `json:"cmd"`
	}
	_ = json.Unmarshal(raw, &p)
	uid, _ := strconv.ParseUint(p.Key, 10, 32)
	ok := map[string]bool{"ok": true}
	act := func(uid uint32, yes bool) (any, error) {
		if err := a.link.Act(uid, yes); err != nil {
			if errors.Is(err, iphone.ErrAway) {
				return nil, errOffline
			}
			return nil, errors.New("gone")
		}
		return ok, nil
	}
	a.s.e.mu.Lock()
	call, n := a.call, a.s.notifs[p.Key]
	a.s.e.mu.Unlock()
	switch method {
	case "contacts":
		a.s.e.mu.Lock()
		l := a.contacts
		a.s.e.mu.Unlock()
		if l == nil {
			return nil, errors.New("contacts")
		}
		return l, nil
	case "notif.action":
		if n == nil {
			return nil, errors.New("gone")
		}
		if p.I == replyAction {
			to := a.number(n.Title)
			if to == "" || a.group(n) {
				return nil, errors.New("answer this one on your iPhone")
			}
			if err := a.send(to, p.Text); err != nil {
				return nil, err
			}
			return ok, nil
		}
		return act(uint32(uid), p.I == 0)
	case "notif.dismiss":
		return act(uint32(uid), false)
	case "notif.clear":
		a.s.e.mu.Lock()
		var l []uint32
		for k := range a.s.notifs {
			if u, err := strconv.ParseUint(k, 10, 32); err == nil {
				l = append(l, uint32(u))
			}
		}
		a.s.e.mu.Unlock()
		for _, u := range l {
			if err := a.link.Act(u, false); errors.Is(err, iphone.ErrAway) {
				return nil, errOffline
			}
		}
		return ok, nil
	case "call.answer", "call.end":
		if call == 0 {
			return nil, errors.New("gone")
		}
		return act(call, method == "call.answer")
	case "media.cmd":
		if err := a.link.Play(p.Cmd); err != nil {
			if errors.Is(err, iphone.ErrAway) {
				return nil, errOffline
			}
			return nil, err
		}
		return ok, nil
	}
	return nil, errors.New("an iPhone can't do that from here")
}

// ---- setting it up ----

// useBluetooth connects a phone that Windows is paired with to one of Tandem's.
func (e *Engine) useBluetooth(device, addr, name string) (string, error) {
	if e.opt.Radio == nil {
		return "", errors.New("this computer can't use Bluetooth with Tandem")
	}
	a, err := strconv.ParseUint(addr, 10, 64)
	if err != nil || a == 0 {
		return "", errors.New("choose a phone first")
	}
	d := e.cfg.device(device)
	if d == nil || d.Kind != "iphone" {
		for _, x := range e.cfg.list() {
			if x.BT == a {
				d = e.cfg.device(x.ID)
			}
		}
	}
	if d == nil || d.Kind != "iphone" {
		d = &Device{ID: "bt-" + randomID(9), Name: clean(name, "iPhone"), Kind: "iphone", KeyHash: hashKey(randomID(32)), Added: time.Now()}
	}
	d.BT, d.BTName, d.LastSeen = a, clean(name, "iPhone"), time.Now()
	if err := e.cfg.put(*d); err != nil {
		return "", err
	}
	e.startApple(*d)
	e.changed()
	return d.ID, nil
}

func (e *Engine) stopBluetooth(device string) error {
	d := e.cfg.device(device)
	if d == nil {
		return errors.New("no such phone")
	}
	d.BT, d.BTName = 0, ""
	e.mu.Lock()
	s := e.sessions[device]
	if s != nil && s.apple != nil {
		delete(e.sessions, device)
	}
	e.mu.Unlock()
	if s != nil && s.apple != nil {
		s.end()
	}
	err := e.cfg.put(*d)
	e.changed()
	return err
}

func (e *Engine) bluetoothReport(logs string) string {
	var keep []string
	for _, l := range strings.Split(logs, "\n") {
		if strings.Contains(l, "iPhone") || strings.Contains(l, "Bluetooth") {
			keep = append(keep, strings.TrimSpace(l))
		}
	}
	out := []string{"Tandem " + Version + " and an iPhone over Bluetooth"}
	if e.opt.Radio != nil {
		l, err := e.opt.Radio.Phones()
		out = append(out, fmt.Sprintf("paired phones: %d, problem: %v", len(l), err))
	}
	e.mu.Lock()
	for _, s := range e.sessions {
		if s.apple != nil {
			st := s.apple.link.Status()
			out = append(out, fmt.Sprintf("notifications %s, texts %s, contacts %s", st.Notes, st.Texts, st.Contacts))
		}
	}
	e.mu.Unlock()
	return strings.Join(append(out, keep[max(0, len(keep)-60):]...), "\n")
}

func (e *Engine) bluetoothPhones() (any, error) {
	if e.opt.Radio == nil {
		return nil, errors.New("this computer can't use Bluetooth with Tandem")
	}
	e.listenForReports()
	l, err := e.opt.Radio.Phones()
	switch {
	case errors.Is(err, iphone.ErrOff):
		return map[string]any{"off": true, "phones": []any{}}, nil
	case err != nil:
		return nil, err
	}
	if l == nil {
		l = []iphone.Found{}
	}
	return map[string]any{"phones": l}, nil
}

package engine

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Malzu22/tandem/iphone"
	"github.com/Malzu22/tandem/iphone/standin"
)

func (e *Engine) msg(t *testing.T, id, method string, p any) (json.RawMessage, error) {
	t.Helper()
	b, _ := json.Marshal(p)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s := e.session(id)
	if s == nil {
		t.Fatal("no session")
	}
	v, err := s.messagesCall(ctx, method, b)
	if err != nil {
		return nil, err
	}
	b, _ = json.Marshal(v)
	return b, nil
}

type threadsAnswer struct {
	Threads []thread
	Problem string
}

func (e *Engine) allThreads(t *testing.T, id string) (a threadsAnswer) {
	t.Helper()
	b, err := e.msg(t, id, "msg.threads", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

func (a threadsAnswer) by(name string) *thread {
	for i := range a.Threads {
		if a.Threads[i].Name == name || len(a.Threads[i].Numbers) == 1 && a.Threads[i].Numbers[0] == name {
			return &a.Threads[i]
		}
	}
	return nil
}

func (e *Engine) log(t *testing.T, id string, th any) string {
	t.Helper()
	b, err := e.msg(t, id, "msg.messages", map[string]any{"id": th})
	if err != nil {
		t.Fatal(err)
	}
	var l []message
	_ = json.Unmarshal(b, &l)
	var out []string
	for _, m := range l {
		w := m.Text
		if m.Me {
			w = "me: " + w
		} else if m.From != "" {
			w = m.From + ": " + w
		}
		out = append(out, w)
	}
	return strings.Join(out, " | ")
}

func until(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 1500; i++ {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(what + ": never happened")
}

func TestIPhoneOverBluetooth(t *testing.T) {
	e, _ := start(t)
	p := standin.New("Mo's iPhone")
	e.opt.Radio = p
	p.Cards = "BEGIN:VCARD\r\nFN:Jane Doe\r\nTEL;TYPE=CELL:(210) 555-0142\r\nEND:VCARD\r\nBEGIN:VCARD\r\nFN:Mom\r\nTEL:2105550100\r\nEND:VCARD\r\nBEGIN:VCARD\r\nFN:Sam\r\nTEL:2105550111\r\nTEL:2105550112\r\nEND:VCARD\r\n"
	p.Receive(standin.Msg{Name: "Jane Doe", From: "+12105550142", Text: "Are you coming?", At: time.Now().Add(-time.Hour)})
	l, err := e.bluetoothPhones()
	if b, _ := json.Marshal(l); err != nil || !strings.Contains(string(b), "Mo's iPhone") {
		t.Fatal(string(b), err)
	}
	id, err := e.useBluetooth("", strconv.FormatUint(p.Addr, 10), "Mo's iPhone")
	if err != nil {
		t.Fatal(err)
	}
	s := e.session(id)
	until(t, "it connects", func() bool {
		return s.apple.link.Status() == iphone.Status{Notes: "ready", Texts: "ready", Contacts: "ready"}
	})
	until(t, "the old text", func() bool { return e.allThreads(t, id).by("Jane Doe") != nil })
	if th := e.allThreads(t, id).by("Jane Doe"); th.Unread != 0 || th.No != "" || th.Numbers[0] != "+12105550142" {
		t.Errorf("%+v", th)
	}

	// A text arrives as a notification and as a text, and shows once.
	p.Receive(standin.Msg{Name: "Mom", From: "+12105550100", Text: "Dinner at 7?", At: time.Now()})
	until(t, "a new text", func() bool { th := e.allThreads(t, id).by("Mom"); return th != nil && th.Snippet == "Dinner at 7?" })
	time.Sleep(2500 * time.Millisecond)
	mom := e.allThreads(t, id).by("Mom")
	if mom.Unread != 1 || len(e.allThreads(t, id).Threads) != 2 {
		t.Errorf("%+v", e.allThreads(t, id))
	}
	if got := e.log(t, id, mom.ID); got != "Dinner at 7?" {
		t.Error(got)
	}
	if e.allThreads(t, id).by("Mom").Unread != 0 {
		t.Error("still unread after reading it")
	}
	if _, err := e.msg(t, id, "msg.send", map[string]any{"id": mom.ID, "text": "Yes"}); err != nil {
		t.Fatal(err)
	}
	if n := len(p.Sent); n != 1 || iphone.Address(p.Sent[0].From) != "2105550100" || p.Sent[0].Text != "Yes" {
		t.Fatalf("%+v", p.Sent)
	}
	time.Sleep(2500 * time.Millisecond) // the phone lists it too
	if got := e.log(t, id, mom.ID); got != "Dinner at 7? | me: Yes" {
		t.Error(got)
	}

	// The same words twice are two texts.
	p.Receive(standin.Msg{Name: "Mom", From: "+12105550100", Text: "ok", At: time.Now().Add(time.Second)})
	until(t, "ok", func() bool { return strings.HasSuffix(e.log(t, id, mom.ID), "ok") })
	time.Sleep(2 * time.Second)
	p.Receive(standin.Msg{Name: "Mom", From: "+12105550100", Text: "ok", At: time.Now().Add(5 * time.Second)})
	until(t, "ok again", func() bool { return strings.HasSuffix(e.log(t, id, mom.ID), "ok | ok") })

	// A group: the phone hands it over as if it was from one person. It must not
	// look like that, or an answer would go to the wrong place.
	p.Receive(standin.Msg{Name: "Jane Doe", From: "+12105550142", Text: "Who brings cake?", At: time.Now()})
	p.Notify(iphone.Note{App: iphone.Messages, Title: "Jane Doe", Subtitle: "Family", Text: "Who brings cake?", Category: iphone.CategorySocial, No: "Clear"})
	until(t, "the group", func() bool { return e.allThreads(t, id).by("Family") != nil })
	time.Sleep(2500 * time.Millisecond)
	fam := e.allThreads(t, id).by("Family")
	if got := e.log(t, id, fam.ID); got != "Jane Doe: Who brings cake?" || fam.No == "" {
		t.Error(got, fam)
	}
	if got := e.log(t, id, e.allThreads(t, id).by("Jane Doe").ID); got != "Are you coming?" {
		t.Error("the group's message is in Jane's own: ", got)
	}
	if _, err := e.msg(t, id, "msg.send", map[string]any{"id": fam.ID, "text": "me"}); err == nil {
		t.Error("answered a group")
	}

	// A name with two numbers isn't guessed at.
	p.Notify(iphone.Note{App: iphone.Messages, Title: "Sam", Text: "hey", Category: iphone.CategorySocial, No: "Clear"})
	until(t, "Sam", func() bool { return e.allThreads(t, id).by("Sam") != nil })
	if th := e.allThreads(t, id).by("Sam"); th.No == "" || len(th.Numbers) != 0 {
		t.Errorf("%+v", th)
	}
	p.Receive(standin.Msg{Name: "Sam", From: "2105550112", Text: "hey", At: time.Now()})
	until(t, "Sam's number", func() bool {
		th := e.allThreads(t, id).by("Sam")
		return th != nil && len(th.Numbers) == 1 && th.No == ""
	})

	// Answering and clearing notifications.
	notif := func(title string) *Notif {
		e.mu.Lock()
		defer e.mu.Unlock()
		for _, n := range s.sortedNotifs() {
			if n.Title == title && !strings.Contains(n.Text, "\n") {
				return n
			}
		}
		return nil
	}
	until(t, "a reply button", func() bool { n := notif("Mom"); return n != nil && len(n.Actions) == 1 && n.Actions[0].Reply })
	n := notif("Mom")
	if _, err := s.request(context.Background(), "notif.action", map[string]any{"key": n.Key, "i": n.Actions[0].I, "text": "From the notification"}); err != nil {
		t.Fatal(err)
	}
	if got := p.Sent[len(p.Sent)-1]; got.Text != "From the notification" || iphone.Address(got.From) != "2105550100" {
		t.Errorf("%+v", got)
	}
	if _, err := s.request(context.Background(), "notif.dismiss", map[string]any{"key": n.Key}); err != nil {
		t.Fatal(err)
	}
	until(t, "it's cleared", func() bool { e.mu.Lock(); defer e.mu.Unlock(); return s.notifs[n.Key] == nil })

	// A call.
	p.Notify(iphone.Note{App: "com.apple.mobilephone", Title: "Dad", Text: "mobile", Category: iphone.CategoryIncomingCall, Yes: "Answer", No: "Decline"})
	until(t, "it rings", func() bool { e.mu.Lock(); defer e.mu.Unlock(); return strings.Contains(string(s.call), `"ringing"`) })
	if _, err := s.request(context.Background(), "call.end", nil); err != nil {
		t.Fatal(err)
	}
	until(t, "it stops", func() bool { e.mu.Lock(); defer e.mu.Unlock(); return s.call == nil })
	p.Play("Song", "Band", "Album", true)
	until(t, "music", func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		return strings.Contains(string(s.media), `"Song"`) && strings.Contains(string(s.info), `"battery":76`)
	})

	// Everything is still there after a restart, and gone after removing the phone.
	b := e.book(id)
	b.save()
	b2 := &chatBook{path: b.path, chats: map[string]*chat{}}
	b2.load()
	if len(b2.chats) != len(b.chats) || len(b2.chats) < 4 {
		t.Error(len(b2.chats), len(b.chats))
	}
	if st, _ := json.Marshal(e.state()); !strings.Contains(string(st), `"radio":{"name":"Mo's iPhone","notes":"ready"`) {
		t.Error(string(st))
	}
	if err := e.forget(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b.path); err == nil {
		t.Error("the messages are still on this computer")
	}
}

// An Android phone whose texts are off still shows the chats in its notifications.
func TestChatsFromNotifications(t *testing.T) {
	e, _ := start(t)
	f, _ := pairPhone(t, e)
	perm, sms := true, `[{"id":7,"name":"Jane Doe","numbers":["+12105550142"],"snippet":"old","date":1000,"unread":0}]`
	acted := make(chan string, 4)
	go func() {
		for {
			k, b, err := f.Read()
			if err != nil {
				return
			}
			var m Msg
			if k != FrameJSON || json.Unmarshal(b, &m) != nil || m.T != "req" {
				continue
			}
			r := Msg{T: "res", ID: m.ID, R: json.RawMessage(`{"ok":true}`)}
			switch m.M {
			case "sms.threads":
				if r.R = json.RawMessage(sms); !perm {
					r.R, r.E = nil, "permission:sms"
				}
			case "sms.messages":
				r.R = json.RawMessage(`[{"id":"s1","text":"old","date":1000,"me":false}]`)
			case "notif.action":
				acted <- string(m.P)
			}
			_ = f.WriteJSON(r)
		}
	}()
	now := time.Now().UnixMilli()
	send := func(key, pkg, app, title string, sms, group bool, msgs string) {
		_ = f.WriteJSON(Msg{T: "notif", P: json.RawMessage(`{"key":"` + key + `","pkg":"` + pkg + `","app":"` + app + `","title":"` + title + `","text":"x","time":` + strconv.FormatInt(now, 10) +
			`,"kind":"msg","actions":[{"i":0,"title":"Mark read"},{"i":1,"title":"Reply","reply":true}],"chat":{"title":"` + title + `","sms":` + strconv.FormatBool(sms) + `,"group":` + strconv.FormatBool(group) + `,"msgs":` + msgs + `}}`)})
	}
	at := func(s int64) string { return strconv.FormatInt(now+s*1000, 10) }
	send("k1", "com.google.android.apps.messaging", "Messages", "Jane Doe", true, false, `[{"who":"Jane Doe","text":"rich one","time":`+at(-30)+`}]`)
	send("k1", "com.google.android.apps.messaging", "Messages", "Jane Doe", true, false, `[{"who":"Jane Doe","text":"rich one","time":`+at(-30)+`},{"who":"Jane Doe","text":"rich two","time":`+at(-20)+`}]`)
	send("k2", "com.whatsapp", "WhatsApp", "Family", false, true, `[{"who":"Ali","text":"hi all","time":`+at(-9)+`}]`)
	until(t, "WhatsApp", func() bool { return e.allThreads(t, "phone-1").by("Family") != nil })

	a := e.allThreads(t, "phone-1") // texts are on: the chat belongs to the texts with Jane
	if len(a.Threads) != 2 || a.Problem != "" || a.by("Jane Doe").Snippet != "rich two" || a.by("Family").App != "WhatsApp" {
		t.Errorf("%+v", a)
	}
	if got := e.log(t, "phone-1", a.by("Jane Doe").ID); got != "old | rich one | rich two" {
		t.Error(got)
	}
	perm = false // texts are off: it stands by itself
	a = e.allThreads(t, "phone-1")
	if len(a.Threads) != 2 || a.Problem != "permission:sms" {
		t.Errorf("%+v", a)
	}
	jane := a.by("Jane Doe")
	if got := e.log(t, "phone-1", jane.ID); got != "rich one | rich two" {
		t.Error(got)
	}
	if _, err := e.msg(t, "phone-1", "msg.send", map[string]any{"id": jane.ID, "text": "answer"}); err != nil {
		t.Fatal(err)
	}
	if got := <-acted; !strings.Contains(got, `"k1"`) || !strings.Contains(got, `"i":1`) || !strings.Contains(got, "answer") {
		t.Error(got)
	}
	// The phone then shows the answer in the notification as well.
	send("k1", "com.google.android.apps.messaging", "Messages", "Jane Doe", true, false, `[{"who":"Jane Doe","text":"rich two","time":`+at(-20)+`},{"who":"","text":"answer","time":`+strconv.FormatInt(time.Now().UnixMilli()+40, 10)+`}]`)
	// Its own answer without a time, in between: it stays where it belongs, once.
	send("k3", "com.google.android.apps.messaging", "Messages", "Omar", true, false, `[{"who":"Omar","text":"one","time":`+at(-60)+`},{"who":"","text":"two","time":0},{"who":"Omar","text":"three","time":`+at(-40)+`}]`)
	send("k3", "com.google.android.apps.messaging", "Messages", "Omar", true, false, `[{"who":"","text":"two","time":0},{"who":"Omar","text":"three","time":`+at(-40)+`},{"who":"Omar","text":"four","time":`+at(-10)+`}]`)
	until(t, "Omar", func() bool { o := e.allThreads(t, "phone-1").by("Omar"); return o != nil && o.Snippet == "four" })
	if got := e.log(t, "phone-1", e.allThreads(t, "phone-1").by("Omar").ID); got != "one | me: two | three | four" {
		t.Error(got)
	}
	_ = f.WriteJSON(Msg{T: "notif.gone", P: json.RawMessage(`{"key":"k1"}`)})
	until(t, "the notification goes", func() bool { return e.allThreads(t, "phone-1").by("Jane Doe").No != "" })
	if got := e.log(t, "phone-1", jane.ID); got != "rich one | rich two | me: answer" {
		t.Error(got)
	}
	if _, err := e.msg(t, "phone-1", "msg.send", map[string]any{"id": jane.ID, "text": "x"}); err == nil {
		t.Error("answered through a notification that is gone")
	}
	if got := e.log(t, "phone-1", a.by("Family").ID); got != "Ali: hi all" {
		t.Error(got)
	}
}

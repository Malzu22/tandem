package iphone_test

import (
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Malzu22/tandem/iphone"
	"github.com/Malzu22/tandem/iphone/standin"
)

type heard struct {
	mu       sync.Mutex
	status   iphone.Status
	notes    map[uint32]iphone.Note
	texts    []iphone.Text
	contacts []iphone.Contact
	media    *iphone.Media
	battery  int
}

func (h *heard) events() iphone.Events {
	in := func(f func()) { h.mu.Lock(); f(); h.mu.Unlock() }
	return iphone.Events{
		Status:   func(s iphone.Status) { in(func() { h.status = s }) },
		Note:     func(n iphone.Note) { in(func() { h.notes[n.UID] = n }) },
		Gone:     func(u uint32) { in(func() { delete(h.notes, u) }) },
		Cleared:  func() { in(func() { h.notes = map[uint32]iphone.Note{} }) },
		Media:    func(m *iphone.Media) { in(func() { h.media = m }) },
		Battery:  func(b int) { in(func() { h.battery = b }) },
		Texts:    func(l []iphone.Text) { in(func() { h.texts = append(h.texts, l...) }) },
		Contacts: func(l []iphone.Contact) { in(func() { h.contacts = l }) },
	}
}

func (h *heard) wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 1200; i++ {
		h.mu.Lock()
		y := ok()
		h.mu.Unlock()
		if y {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	t.Fatalf("%s: never happened. status %+v, %d notes, %d texts, %d contacts, media %+v", what, h.status, len(h.notes), len(h.texts), len(h.contacts), h.media)
}

func TestLink(t *testing.T) {
	p := standin.New("Mo's iPhone")
	long := strings.Repeat("A long one with ünïcode and العربية. ", 60)
	p.Cards = "BEGIN:VCARD\r\nVERSION:3.0\r\nN:Doe;Jane;;;\r\nFN:Jane Doe\r\nTEL;TYPE=CELL:+1 (210) 555-0142\r\nitem1.EMAIL;TYPE=INTERNET:jane@example.com\r\nEND:VCARD\r\n" +
		"BEGIN:VCARD\r\nVERSION:3.0\r\nN:;Mom;;;\r\nFN:Mom\r\nTEL;TYPE=HOME:2105550100\r\nEND:VCARD\r\n"
	p.Receive(standin.Msg{Name: "Jane Doe", From: "+12105550142", Text: long, At: time.Now().Add(-time.Hour)})
	p.Receive(standin.Msg{From: "+18005550199", Text: `Code <42> & "more" sender_addressing='+1666'`, At: time.Now().Add(-time.Minute)})
	h := &heard{notes: map[uint32]iphone.Note{}}
	var l *iphone.Link
	_, _, _ = p.Serve(func(_ uint64, c io.ReadWriteCloser) { l.Reports(c); c.Close() })
	l = iphone.Start(p, iphone.Found{Addr: p.Addr, Name: p.Name}, h.events())
	defer l.Close()
	h.wait(t, "everything connects", func() bool { return h.status == iphone.Status{Notes: "ready", Texts: "ready", Contacts: "ready"} })
	h.wait(t, "the old texts", func() bool { return len(h.texts) == 2 })
	if got := h.texts[0]; got.Text != strings.TrimRight(long, "\n") || got.Name != "Jane Doe" || got.With != "+12105550142" || got.Me {
		t.Errorf("long text: %+v", got)
	}
	if got := h.texts[1]; got.Text != `Code <42> & "more" sender_addressing='+1666'` || got.With != "+18005550199" || got.Name != "" {
		t.Errorf("odd text: %+v", got)
	}
	h.wait(t, "old notifications", func() bool { return len(h.notes) == 2 })
	for _, n := range h.notes {
		if !n.Old || n.AppName != "Messages" {
			t.Errorf("old note: %+v", n)
		}
	}
	if len(h.contacts) != 3 || h.contacts[0] != (iphone.Contact{Name: "Jane Doe", Number: "+1 (210) 555-0142", Type: "Mobile"}) || h.contacts[1].Type != "Email" {
		t.Errorf("contacts: %+v", h.contacts)
	}

	p.Receive(standin.Msg{Name: "Mom", From: "2105550100", Text: "Dinner at 7?\nBring bread", At: time.Now()})
	h.wait(t, "a new text", func() bool { return len(h.texts) == 3 && h.texts[2].Text == "Dinner at 7?\nBring bread" })
	h.wait(t, "its notification", func() bool {
		for _, n := range h.notes {
			if n.Title == "Mom" && !n.Old && n.Text == "Dinner at 7?\nBring bread" {
				return true
			}
		}
		return false
	})

	for _, w := range []string{"Yes!\nOn my way 🚗", long + long, "BEGIN:MSG\nEND:MSG"} {
		if err := l.Send("2105550100", w); err != nil {
			t.Fatal(err)
		}
		got := p.Sent[len(p.Sent)-1]
		if strings.ReplaceAll(got.Text, "\u200b", "") != w || got.From != "2105550100" {
			t.Errorf("sent %q, arrived %q to %q", w, got.Text, got.From)
		}
	}
	h.wait(t, "what was sent shows up", func() bool { return h.texts[len(h.texts)-1].Me })

	call := p.Notify(iphone.Note{App: "com.apple.mobilephone", Title: "Dad", Text: "Incoming Call", Category: iphone.CategoryIncomingCall, Yes: "Answer", No: "Decline"})
	h.wait(t, "a call", func() bool { return h.notes[call].Yes == "Answer" })
	if err := l.Act(call, false); err != nil {
		t.Fatal(err)
	}
	h.wait(t, "the call is over", func() bool { _, ok := h.notes[call]; return !ok })

	p.Play("A Song With A Rather Long Name", "Somebody", "Album", true)
	h.wait(t, "music", func() bool {
		return h.media != nil && h.media.Playing && h.media.Title == "A Song With A Rather Long Name" && h.media.Artist == "Somebody" && h.media.Dur > 214*time.Second
	})
	if err := l.Play("pause"); err != nil {
		t.Fatal(err)
	}
	h.wait(t, "paused", func() bool { return !h.media.Playing })
	h.wait(t, "battery", func() bool { return h.battery == 76 })

	p.Leave()
	h.wait(t, "it leaves", func() bool { return h.status.Notes == "away" && h.status.Texts == "away" })
	if err := l.Send("1", "x"); err == nil {
		t.Error("sent a text without a phone")
	}
	p.Back()
	l.Again()
	h.wait(t, "it comes back", func() bool { return h.status.Notes == "ready" && h.status.Texts == "ready" })
}

func TestBlocked(t *testing.T) {
	p := standin.New("iPhone")
	p.Allow(false)
	h := &heard{notes: map[uint32]iphone.Note{}}
	var l *iphone.Link
	_, _, _ = p.Serve(func(_ uint64, c io.ReadWriteCloser) { l.Reports(c); c.Close() })
	l = iphone.Start(p, iphone.Found{Addr: p.Addr, Name: p.Name}, h.events())
	defer l.Close()
	h.wait(t, "it says no", func() bool { return h.status.Notes == "missing" && h.status.Texts == "blocked" })
	p.Allow(true)
	l.Again()
	h.wait(t, "it says yes", func() bool { return h.status == iphone.Status{Notes: "ready", Texts: "ready", Contacts: "ready"} })
}

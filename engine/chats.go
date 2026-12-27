package engine

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Malzu22/tandem/iphone"
)

// Conversations that Tandem keeps itself, because the phone doesn't hand them
// over whole: an iPhone's texts, and on Android the chats that only show up as
// notifications (WhatsApp, and Google's own chat messages, which it keeps apart
// from ordinary texts).

type chatMsg struct {
	Me     bool   `json:"me,omitempty"`
	From   string `json:"from,omitempty"` // in a group
	Text   string `json:"text"`
	At     int64  `json:"at"`
	Handle string `json:"handle,omitempty"` // the phone's own name for it, once known
}

type chat struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Pkg     string    `json:"pkg,omitempty"`
	App     string    `json:"app,omitempty"` // empty for texts
	SMS     bool      `json:"sms,omitempty"`
	Numbers []string  `json:"numbers,omitempty"`
	Group   bool      `json:"group,omitempty"`
	Unread  int       `json:"unread,omitempty"`
	Msgs    []chatMsg `json:"msgs"`

	notif string // the notification that an answer goes through
	reply int
}

func (c *chat) last() chatMsg {
	if len(c.Msgs) == 0 {
		return chatMsg{}
	}
	return c.Msgs[len(c.Msgs)-1]
}

const (
	maxChats = 300
	maxMsgs  = 400
	sameTime = 10 * time.Minute
)

// put adds a message, unless it's there already. It says whether it was new.
func (c *chat) put(m chatMsg) bool {
	near := func(a, b int64, d time.Duration) bool { return a-b <= d.Milliseconds() && b-a <= d.Milliseconds() }
	for i := len(c.Msgs) - 1; i >= 0; i-- {
		x := &c.Msgs[i]
		if x.Me != m.Me || !sameText(x.Text, m.Text) {
			continue
		}
		switch {
		case m.Handle != "" && x.Handle == "" && near(x.At, m.At, sameTime): // now it's known for sure
			x.Handle, x.At = m.Handle, m.At
			if len(m.Text) > len(x.Text) {
				x.Text = m.Text
			}
			c.sort()
			return false
		case m.Handle != "" && (x.Handle == m.Handle || near(x.At, m.At, time.Second)):
			return false
		case m.Handle == "" && near(x.At, m.At, 3*time.Minute):
			return false
		}
	}
	c.Msgs = append(c.Msgs, m)
	c.sort()
	if len(c.Msgs) > maxMsgs {
		c.Msgs = append([]chatMsg{}, c.Msgs[len(c.Msgs)-maxMsgs:]...)
	}
	return true
}

// has looks for a message among the newest ones.
func (c *chat) has(m chatMsg, most int) bool {
	for _, x := range c.Msgs[max(0, len(c.Msgs)-most):] {
		if x.Me == m.Me && sameText(x.Text, m.Text) {
			return true
		}
	}
	return false
}

func (c *chat) sort() {
	sort.SliceStable(c.Msgs, func(i, j int) bool { return c.Msgs[i].At < c.Msgs[j].At })
}

// sameText compares without what changes on the way. A notification can hold
// just the beginning of a long message.
func sameText(a, b string) bool {
	a, b = strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " ")
	if len(a) > len(b) {
		a, b = b, a
	}
	return a == b || len(a) > 180 && strings.HasPrefix(b, strings.TrimRight(a, "….  "))
}

// chatBook holds the conversations of one phone.
type chatBook struct {
	mu    sync.Mutex
	path  string
	seal  Sealer
	chats map[string]*chat
	names map[string]string // by number, from the phone's contacts
	dirty bool
	saver *time.Timer
}

// Sealer encrypts for the person who is signed in to this computer.
type Sealer interface {
	Seal([]byte) ([]byte, error)
	Unseal([]byte) ([]byte, error)
}

func (e *Engine) book(id string) *chatBook {
	e.mu.Lock()
	defer e.mu.Unlock()
	b := e.books[id]
	if b == nil {
		b = &chatBook{path: e.dataPath("chats-" + safeName(id)), chats: map[string]*chat{}, names: map[string]string{}}
		b.seal, _ = e.opt.Desktop.(Sealer)
		b.load()
		e.books[id] = b
	}
	return b
}

func (b *chatBook) load() {
	raw, err := os.ReadFile(b.path)
	if err != nil {
		return
	}
	if b.seal != nil {
		if raw, err = b.seal.Unseal(raw); err != nil {
			log.Print("chats: ", err)
			return
		}
	}
	var l []*chat
	if json.Unmarshal(raw, &l) == nil {
		for _, c := range l {
			b.chats[c.ID] = c
		}
	}
}

func (b *chatBook) changed() { // b.mu is held
	if b.dirty {
		return
	}
	b.dirty = true
	b.saver = time.AfterFunc(3*time.Second, b.save)
}

func (b *chatBook) save() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.dirty {
		return
	}
	b.dirty = false
	l := b.list()
	for _, c := range l[min(len(l), maxChats):] {
		delete(b.chats, c.ID)
	}
	raw, err := json.Marshal(l[:min(len(l), maxChats)])
	if err == nil && b.seal != nil {
		raw, err = b.seal.Seal(raw)
	}
	if err == nil {
		if err = os.WriteFile(b.path+".new", raw, 0o600); err == nil {
			err = os.Rename(b.path+".new", b.path)
		}
	}
	if err != nil {
		log.Print("chats: ", err)
	}
}

func (b *chatBook) list() []*chat { // b.mu is held; the newest first
	l := make([]*chat, 0, len(b.chats))
	for _, c := range b.chats {
		l = append(l, c)
	}
	sort.Slice(l, func(i, j int) bool {
		if x, y := l[i].last().At, l[j].last().At; x != y {
			return x > y
		}
		return l[i].ID < l[j].ID
	})
	return l
}

func (e *Engine) dropBook(id string) {
	b := e.book(id)
	b.mu.Lock()
	b.dirty = false
	b.chats = map[string]*chat{}
	_ = os.Remove(b.path)
	b.mu.Unlock()
	e.mu.Lock()
	delete(e.books, id)
	e.mu.Unlock()
}

// ---- texts on an iPhone ----

func (b *chatBook) nameOf(number string) string { return b.names[iphone.Address(number)] }

// numberOf finds the one number that a name can stand for.
func (b *chatBook) numberOf(name string) string {
	if n := iphone.Address(name); len(n) >= 7 && strings.Trim(n, "0123456789") == "" || strings.Contains(n, "@") {
		return name // the notification shows the number itself
	}
	found := ""
	for _, c := range b.chats { // whoever wrote from it before
		if !c.Group && len(c.Numbers) == 1 && c.Name == name {
			if found != "" && iphone.Address(found) != iphone.Address(c.Numbers[0]) {
				return "" // two of them: no guessing who an answer goes to
			}
			found = c.Numbers[0]
		}
	}
	if found != "" {
		return found
	}
	for a, n := range b.names {
		if n == name && !strings.Contains(a, "@") {
			if found != "" {
				return ""
			}
			found = a
		}
	}
	return found
}

// addText files a text that the iPhone handed over.
func (b *chatBook) addText(t iphone.Text) (fresh bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	at := t.Date.UnixMilli()
	if t.Date.IsZero() {
		at = time.Now().UnixMilli()
	}
	name := t.Name
	if name == "" {
		name = b.nameOf(t.With)
	}
	if !t.Me {
		// Someone's message to a group comes as if it was just from them. The
		// notification knows better.
		for _, c := range b.chats {
			if c.Group && at-c.last().At < sameTime.Milliseconds() {
				for _, m := range c.Msgs {
					if m.From == name && sameText(m.Text, t.Text) && abs(m.At-at) < (3*time.Minute).Milliseconds() {
						return false
					}
				}
			}
		}
	}
	id := "a:" + iphone.Address(t.With)
	c := b.chats[id]
	if c == nil {
		c = &chat{ID: id, Numbers: []string{t.With}}
		b.chats[id] = c
	}
	if name != "" {
		c.Name = name
		if old := b.chats["n:"+name]; old != nil && !t.Me { // known by name only until now
			for _, m := range old.Msgs {
				c.put(m)
			}
			c.Unread += old.Unread
			delete(b.chats, old.ID)
		}
	}
	n := len(c.Msgs)
	fresh = c.put(chatMsg{Me: t.Me, Text: t.Text, At: at, Handle: t.Handle})
	if n > 0 && fresh && !t.Me && time.Since(time.UnixMilli(at)) < 2*time.Minute {
		c.Unread++
	}
	b.changed()
	return fresh
}

func abs(v int64) int64 { return max(v, -v) }

// addNote files a text that so far is only a notification.
func (b *chatBook) addNote(n iphone.Note) {
	if n.Text == "" || n.Title == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	m := chatMsg{Text: n.Text, At: n.Date.UnixMilli()}
	var c *chat
	if n.Subtitle != "" { // a group: its name is below the sender's
		if c = b.chats["g:"+n.Subtitle]; c == nil {
			c = &chat{ID: "g:" + n.Subtitle, Name: n.Subtitle, Group: true}
			b.chats[c.ID] = c
		}
		m.From = n.Title
		for _, o := range b.chats { // it may have arrived as a text from one person already
			if o.Group || o.Name != n.Title {
				continue
			}
			for i, x := range o.Msgs {
				if !x.Me && sameText(x.Text, m.Text) && abs(x.At-m.At) < (3*time.Minute).Milliseconds() {
					o.Msgs = append(o.Msgs[:i:i], o.Msgs[i+1:]...)
					o.Unread = max(0, o.Unread-1)
					if len(o.Msgs) == 0 {
						delete(b.chats, o.ID)
					}
					break
				}
			}
		}
	} else if to := b.numberOf(n.Title); to != "" {
		id := "a:" + iphone.Address(to)
		if c = b.chats[id]; c == nil {
			c = &chat{ID: id, Numbers: []string{to}}
			if iphone.Address(n.Title) != iphone.Address(to) {
				c.Name = n.Title
			}
			b.chats[id] = c
		}
	} else if c = b.chats["n:"+n.Title]; c == nil {
		c = &chat{ID: "n:" + n.Title, Name: n.Title}
		b.chats[c.ID] = c
	}
	if c.put(m) && !n.Old {
		c.Unread++
	}
	b.changed()
}

func (b *chatBook) setContacts(l []iphone.Contact) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.names = map[string]string{}
	for _, c := range l {
		b.names[iphone.Address(c.Number)] = c.Name
	}
	for _, c := range b.chats {
		if len(c.Numbers) == 1 {
			if n := b.nameOf(c.Numbers[0]); n != "" {
				c.Name = n
			}
		}
	}
	b.changed()
}

// ---- chats in Android's notifications ----

// ChatInfo is the conversation in a notification.
type ChatInfo struct {
	Title string `json:"title"`
	Group bool   `json:"group,omitempty"`
	SMS   bool   `json:"sms,omitempty"` // from the phone's own app for texts
	Msgs  []struct {
		Who  string `json:"who,omitempty"` // empty for the phone's owner
		Text string `json:"text"`
		Time int64  `json:"time"`
	} `json:"msgs"`
}

func (b *chatBook) addChat(n *Notif) {
	if n.Chat == nil || n.Chat.Title == "" || len(n.Chat.Msgs) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	id := "c:" + n.Pkg + "|" + n.Chat.Title
	c := b.chats[id]
	if c == nil {
		c = &chat{ID: id, Name: n.Chat.Title, Pkg: n.Pkg, App: n.App, Group: n.Chat.Group, SMS: n.Chat.SMS}
		b.chats[id] = c
	}
	c.notif, c.reply = "", -1
	for _, a := range n.Actions {
		if a.Reply {
			c.notif, c.reply = n.Key, a.I
			break
		}
	}
	for i, m := range n.Chat.Msgs {
		x := chatMsg{Me: m.Who == "", Text: m.Text, At: m.Time}
		if x.At == 0 { // some phones don't say when their owner wrote; the messages around it do
			if c.has(x, 15) {
				continue
			}
			x.At = n.Time
			for _, later := range n.Chat.Msgs[i+1:] {
				if later.Time != 0 {
					x.At = later.Time - 1
					break
				}
			}
		}
		if c.Group && !x.Me {
			x.From = m.Who
		}
		x.Handle = time.UnixMilli(x.At).UTC().Format("20060102T150405.000")
		if c.put(x) && !x.Me && !n.Old {
			c.Unread++
		}
	}
	b.changed()
}

func (b *chatBook) lostNotif(key string) (had bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.chats {
		if c.notif == key {
			c.notif, had = "", true
		}
	}
	return had
}

// ---- what the Messages screen asks for ----

type thread struct {
	ID      any      `json:"id"`
	Name    string   `json:"name"`
	Numbers []string `json:"numbers"`
	Snippet string   `json:"snippet"`
	Date    int64    `json:"date"`
	Unread  int      `json:"unread"`
	App     string   `json:"app,omitempty"`
	Pkg     string   `json:"pkg,omitempty"`
	Group   bool     `json:"group,omitempty"`
	No      string   `json:"no,omitempty"` // why it can't be answered from here
}

type message struct {
	ID      string          `json:"id"`
	Text    string          `json:"text"`
	Date    int64           `json:"date"`
	Me      bool            `json:"me"`
	From    string          `json:"from,omitempty"`
	Failed  bool            `json:"failed,omitempty"`
	Pending bool            `json:"pending,omitempty"`
	Parts   json.RawMessage `json:"parts,omitempty"`
}

func (c *chat) messages() []message {
	l := make([]message, 0, len(c.Msgs))
	for _, m := range c.Msgs {
		l = append(l, message{Text: m.Text, Date: m.At, Me: m.Me, From: m.From})
	}
	return l
}

func (s *session) listed(c *chat) thread {
	m := c.last()
	t := thread{ID: c.ID, Name: c.Name, Numbers: c.Numbers, Snippet: m.Text, Date: m.At, Unread: c.Unread, App: c.App, Pkg: c.Pkg, Group: c.Group}
	if t.Numbers == nil {
		t.Numbers = []string{}
	}
	if c.SMS {
		t.App = ""
	}
	switch {
	case s.apple != nil && c.Group:
		t.No = "Group chats can be read here. To answer one, use your iPhone."
	case s.apple != nil && len(c.Numbers) == 0:
		t.No = "Tandem doesn’t know this number yet, so answer this one on your iPhone."
	case s.apple == nil && c.notif == "":
		t.No = "The notification of this chat is gone, so answer it on your phone."
	}
	return t
}

// messages answers what the Messages screen asks, for both kinds of phone.
func (s *session) messagesCall(ctx context.Context, method string, p json.RawMessage) (any, error) {
	var q struct {
		ID     any    `json:"id"`
		Number string `json:"number"`
		Text   string `json:"text"`
	}
	if err := json.Unmarshal(p, &q); err != nil {
		return nil, err
	}
	b := s.e.book(s.id)
	id, own := q.ID.(string)
	switch method {
	case "msg.threads":
		return s.threads(ctx, b)
	case "msg.messages":
		if own {
			b.mu.Lock()
			defer b.mu.Unlock()
			c := b.chats[id]
			if c == nil {
				return nil, errors.New("gone")
			}
			if c.Unread > 0 {
				c.Unread = 0
				b.changed()
			}
			return c.messages(), nil
		}
		raw, err := s.request(ctx, "sms.messages", map[string]any{"thread": q.ID})
		if err != nil {
			return nil, err
		}
		var l []message
		if err := json.Unmarshal(raw, &l); err != nil {
			return nil, err
		}
		return s.merged(l, q.ID, b), nil
	case "msg.send":
		if strings.TrimSpace(q.Text) == "" {
			return nil, errors.New("there's nothing to send yet")
		}
		if own {
			return nil, s.answerChat(ctx, b, id, q.Text)
		}
		if s.apple != nil {
			return nil, s.apple.send(q.Number, q.Text)
		}
		_, err := s.request(ctx, "sms.send", map[string]any{"number": q.Number, "text": q.Text})
		return nil, err
	}
	return nil, errors.New("unknown")
}

func (s *session) threads(ctx context.Context, b *chatBook) (any, error) {
	var res struct {
		Threads []thread `json:"threads"`
		Problem string   `json:"problem,omitempty"` // the phone's own texts are missing
	}
	res.Threads = []thread{}
	if s.apple == nil {
		raw, err := s.request(ctx, "sms.threads", nil)
		if err == nil {
			err = json.Unmarshal(raw, &res.Threads)
		}
		if err != nil {
			if !strings.HasPrefix(err.Error(), "permission:") {
				return nil, err
			}
			res.Problem = err.Error()
		}
	} else if st := s.apple.link.Status(); st.Texts != iphone.Ready {
		res.Problem = "texts:" + st.Texts
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	twins := map[string]string{}
	for _, c := range b.list() {
		if len(c.Msgs) == 0 {
			continue
		}
		if c.SMS && res.Problem == "" {
			if t := twin(res.Threads, c); t != nil {
				twins[key(t.ID)] = c.ID
				if m := c.last(); m.At > t.Date+5000 && !sameText(m.Text, t.Snippet) {
					t.Snippet, t.Date, t.Unread = m.Text, m.At, max(t.Unread, c.Unread)
				}
				continue
			}
		}
		res.Threads = append(res.Threads, s.listed(c))
	}
	sort.SliceStable(res.Threads, func(i, j int) bool { return res.Threads[i].Date > res.Threads[j].Date })
	s.twinMu.Lock()
	s.twins = twins
	s.twinMu.Unlock()
	return res, nil
}

func key(id any) string { b, _ := json.Marshal(id); return string(b) }

// twin finds the ordinary texts with the same person.
func twin(l []thread, c *chat) *thread {
	for i := range l {
		t := &l[i]
		if _, own := t.ID.(string); own || len(t.Numbers) == 0 {
			continue
		}
		if t.Name != "" && t.Name == c.Name || len(t.Numbers) == 1 && iphone.Address(t.Numbers[0]) == iphone.Address(c.Name) {
			return t
		}
	}
	return nil
}

// merged adds what only the notifications know.
func (s *session) merged(l []message, id any, b *chatBook) []message {
	s.twinMu.Lock()
	t := s.twins[key(id)]
	s.twinMu.Unlock()
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.chats[t]
	if c == nil {
		return l
	}
	c.Unread = 0
next:
	for _, m := range c.messages() {
		for _, x := range l {
			if x.Me == m.Me && sameText(x.Text, m.Text) && abs(x.Date-m.Date) < sameTime.Milliseconds() {
				continue next
			}
		}
		l = append(l, m)
	}
	sort.SliceStable(l, func(i, j int) bool { return l[i].Date < l[j].Date })
	return l
}

func (s *session) answerChat(ctx context.Context, b *chatBook, id, text string) error {
	b.mu.Lock()
	c := b.chats[id]
	if c == nil {
		b.mu.Unlock()
		return errors.New("gone")
	}
	no, notif, action, numbers := s.listed(c).No, c.notif, c.reply, c.Numbers
	b.mu.Unlock()
	if no != "" {
		return errors.New(no)
	}
	if s.apple != nil {
		return s.apple.send(numbers[0], text)
	}
	if _, err := s.request(ctx, "notif.action", map[string]any{"key": notif, "i": action, "text": text}); err != nil {
		return err
	}
	b.mu.Lock()
	c.put(chatMsg{Me: true, Text: text, At: time.Now().UnixMilli()})
	b.changed()
	b.mu.Unlock()
	s.e.broadcastJSON(map[string]any{"t": "sms", "device": s.id})
	return nil
}

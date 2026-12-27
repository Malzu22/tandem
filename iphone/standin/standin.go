// Package standin is a pretend iPhone, for tests and for looking at the screens
// without one. It answers the way the Bluetooth and Apple documents say a phone does.
package standin

import (
	"encoding/binary"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/Malzu22/tandem/iphone"
)

type Msg struct {
	Name, From string
	Me         bool
	Text       string
	At         time.Time
}

type Phone struct {
	Name string
	Addr uint64

	mu      sync.Mutex
	Paired  bool
	Near    bool
	Allowed bool // the switches on the iPhone
	msgs    []Msg
	Sent    []Msg
	notes   map[uint32]iphone.Note
	order   []uint32
	next    uint32
	gatt    *gatt
	accept  func(uint64, io.ReadWriteCloser)
	watch   bool
	conns   []net.Conn
	Pressed []string
	Invites int
	Track   [3]string
	Playing bool
	Battery byte
	Cards   string
}

func New(name string) *Phone {
	return &Phone{Name: name, Addr: 0xA1B2C3D4E5F6, Paired: true, Near: true, Allowed: true, notes: map[uint32]iphone.Note{}, next: 7, Battery: 76}
}

// ---- iphone.Radio ----

func (p *Phone) Phones() ([]iphone.Found, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.Paired {
		return nil, nil
	}
	return []iphone.Found{{Addr: p.Addr, Name: p.Name, Connected: p.Near}}, nil
}

func (p *Phone) Add() error { p.mu.Lock(); p.Paired = true; p.mu.Unlock(); return nil }
func (p *Phone) Invite(on bool) {
	p.mu.Lock()
	if on {
		p.Invites++
	}
	p.mu.Unlock()
}

type closer func()

func (c closer) Close() error { c(); return nil }

func (p *Phone) Serve(f func(uint64, io.ReadWriteCloser)) (io.Closer, <-chan struct{}, error) {
	p.mu.Lock()
	p.accept = f
	p.mu.Unlock()
	return closer(func() { p.mu.Lock(); p.accept = nil; p.mu.Unlock() }), make(chan struct{}), nil
}

func (p *Phone) Dial(addr uint64, service uint16) (io.ReadWriteCloser, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.Near || addr != p.Addr {
		return nil, iphone.ErrAway
	}
	if p.accept == nil {
		return nil, iphone.ErrNoService // an iPhone only shares texts with something that takes reports
	}
	a, b := net.Pipe()
	p.conns = append(p.conns, b)
	go p.serve(b, service)
	return a, nil
}

func (p *Phone) Open(f iphone.Found) (iphone.GATT, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.Near {
		return nil, iphone.ErrAway
	}
	p.gatt = &gatt{p: p, on: map[string]func([]byte){}}
	return p.gatt, nil
}

// Leave takes the phone out of reach, and Back brings it back.
func (p *Phone) Leave() {
	p.mu.Lock()
	p.Near, p.gatt = false, nil
	for _, c := range p.conns {
		c.Close()
	}
	p.conns = nil
	p.mu.Unlock()
}
func (p *Phone) Back() { p.mu.Lock(); p.Near = true; p.mu.Unlock() }

// ---- things that happen on the phone ----

// Receive is a text that arrives.
func (p *Phone) Receive(m Msg) {
	p.mu.Lock()
	p.msgs = append(p.msgs, m)
	h, watch, accept := len(p.msgs), p.watch, p.accept
	p.mu.Unlock()
	title := m.Name
	if title == "" {
		title = m.From
	}
	p.Notify(iphone.Note{App: "com.apple.MobileSMS", Title: title, Text: m.Text, Date: m.At, Category: iphone.CategorySocial, No: "Clear"})
	if watch && accept != nil {
		a, b := net.Pipe()
		go accept(p.Addr, a)
		go func() {
			defer b.Close()
			ask := func(q []byte) byte {
				if _, err := b.Write(q); err != nil {
					return 0
				}
				c, _, _ := read(b)
				return c
			}
			mns := []byte{0xbb, 0x58, 0x2b, 0x41, 0x42, 0x0c, 0x11, 0xdb, 0xb0, 0xde, 0x08, 0x00, 0x20, 0x0c, 0x9a, 0x66}
			if ask(pack(0x80, []byte{0x10, 0, 0x20, 0}, seq(0x46, mns))) != 0xA0 {
				return
			}
			x := fmt.Sprintf(`<?xml version="1.0"?><MAP-event-report version="1.0"><event type="NewMessage" handle="%016X" folder="TELECOM/MSG/INBOX" msg_type="SMS_GSM"/></MAP-event-report>`, h)
			ask(pack(0x02, nil, []byte{0xCB, 0, 0, 0, 1}, seq(0x42, []byte("x-bt/MAP-event-report\x00")), seq(0x4C, []byte{0x0F, 1, 0}), seq(0x48, []byte(x[:40]))))
			ask(pack(0x82, nil, []byte{0xCB, 0, 0, 0, 1}, seq(0x49, []byte(x[40:]))))
			ask(pack(0x81, nil, []byte{0xCB, 0, 0, 0, 1}))
		}()
	}
}

// Notify shows a notification, or changes one that has the same UID.
func (p *Phone) Notify(n iphone.Note) uint32 {
	p.mu.Lock()
	what := byte(1)
	if _, ok := p.notes[n.UID]; !ok {
		what = 0
		p.next++
		n.UID = p.next
		p.order = append(p.order, n.UID)
	}
	if n.Date.IsZero() {
		n.Date = time.Now()
	}
	p.notes[n.UID] = n
	g := p.gatt
	p.mu.Unlock()
	if g != nil {
		g.source(what, n, false)
	}
	return n.UID
}

func (p *Phone) Remove(uid uint32) {
	p.mu.Lock()
	n, ok := p.notes[uid]
	delete(p.notes, uid)
	g := p.gatt
	p.mu.Unlock()
	if ok && g != nil {
		g.source(2, n, false)
	}
}

func (p *Phone) Play(title, artist, album string, on bool) {
	p.mu.Lock()
	p.Track, p.Playing = [3]string{title, artist, album}, on
	g := p.gatt
	p.mu.Unlock()
	if g != nil {
		g.tell()
	}
}

// ---- Bluetooth LE: ANCS, AMS and the battery ----

type gatt struct {
	p     *Phone
	mu    sync.Mutex
	on    map[string]func([]byte)
	whole string
}

const (
	source  = "9FBF120D-6301-42D9-8C58-25E699A21DBD"
	control = "69D1D8F3-45E1-49A8-9821-9BBDFDAAD9D9"
	answers = "22EAC6E9-24D6-4BB5-BE44-B36ACE7C7BFB"
	remote  = "9B3C81D8-57B1-4A8A-B8DF-0E56F7CA51C2"
	update  = "2F7CABCE-808D-411F-9A0C-BB92BA96C102"
	entity  = "C6B2F38C-23AB-46D8-A6AB-A3A870BBD5D7"
	battery = "00002A19-0000-1000-8000-00805F9B34FB"
)

func (g *gatt) fire(char string, b []byte) {
	g.mu.Lock()
	f := g.on[char]
	g.mu.Unlock()
	if f != nil {
		f(b)
	}
}

func (g *gatt) source(what byte, n iphone.Note, old bool) {
	var f byte
	if n.Silent {
		f |= 1
	}
	if old {
		f |= 4
	}
	if n.Yes != "" {
		f |= 8
	}
	if n.No != "" {
		f |= 16
	}
	g.fire(source, binary.LittleEndian.AppendUint32([]byte{what, f, n.Category, 1}, n.UID))
}

func (g *gatt) tell() {
	g.p.mu.Lock()
	t, on := g.p.Track, g.p.Playing
	g.p.mu.Unlock()
	st := "0,0.0,31.5"
	if on {
		st = "1,1.0,31.5"
	}
	g.fire(update, append([]byte{0, 0, 0}, "Music"...))
	g.fire(update, append([]byte{0, 1, 0}, st...))
	for i, v := range map[byte]string{0: t[1], 1: t[2], 2: t[0], 3: "214.6"} {
		cut := byte(0)
		if len(v) > 17 { // what fits in the smallest packet
			g.mu.Lock()
			g.whole = v
			g.mu.Unlock()
			v, cut = v[:17], 1
		}
		g.fire(update, append([]byte{2, i, cut}, v...))
	}
}

func (g *gatt) Listen(service, char string, f func([]byte)) error {
	if !g.p.allowed() && service != "0000180F-0000-1000-8000-00805F9B34FB" {
		return iphone.ErrNoService
	}
	g.mu.Lock()
	g.on[char] = f
	g.mu.Unlock()
	if char == source {
		go func() {
			g.p.mu.Lock()
			var l []iphone.Note
			for _, u := range g.p.order {
				if n, ok := g.p.notes[u]; ok {
					l = append(l, n)
				}
			}
			g.p.mu.Unlock()
			for _, n := range l {
				g.source(0, n, true)
			}
		}()
	}
	return nil
}

func (g *gatt) Write(service, char string, b []byte) error {
	if !g.Alive() {
		return errors.New("gone")
	}
	switch char {
	case update:
		if b[0] == 2 {
			go g.tell()
		}
	case remote:
		g.p.mu.Lock()
		g.p.Pressed = append(g.p.Pressed, fmt.Sprintf("media %d", b[0]))
		if b[0] < 2 {
			g.p.Playing = b[0] == 0
		}
		g.p.mu.Unlock()
		go g.tell()
	case control:
		return g.ask(b)
	}
	return nil
}

func (g *gatt) ask(b []byte) error {
	out := func(r []byte) { // in pieces, as over the air
		go func() {
			for len(r) > 0 {
				n := min(len(r), 20)
				g.fire(answers, r[:n])
				r = r[n:]
			}
		}()
	}
	add := func(r []byte, id byte, v string) []byte {
		return append(binary.LittleEndian.AppendUint16(append(r, id), uint16(len(v))), v...)
	}
	switch b[0] {
	case 0:
		uid := binary.LittleEndian.Uint32(b[1:])
		g.p.mu.Lock()
		n, ok := g.p.notes[uid]
		g.p.mu.Unlock()
		if !ok {
			return errors.New("invalid parameter")
		}
		r := append([]byte{}, b[:5]...)
		for i := 5; i < len(b); i++ {
			most := 1 << 20
			id := b[i]
			if id >= 1 && id <= 3 {
				most = int(binary.LittleEndian.Uint16(b[i+1:]))
				i += 2
			}
			v := [...]string{n.App, n.Title, n.Subtitle, n.Text, fmt.Sprint(len(n.Text)), n.Date.Format("20060102T150405"), n.Yes, n.No}[id]
			r = add(r, id, v[:min(len(v), most)])
		}
		out(r)
	case 1:
		app := string(b[1 : len(b)-2])
		names := map[string]string{"com.apple.MobileSMS": "Messages", "net.whatsapp.WhatsApp": "WhatsApp", "com.apple.mobilephone": "Phone", "com.apple.mobilemail": "Mail", "com.burbn.instagram": "Instagram"}
		out(add(append([]byte{}, b[:len(b)-1]...), 0, names[app]))
	case 2:
		uid := binary.LittleEndian.Uint32(b[1:])
		g.p.mu.Lock()
		g.p.Pressed = append(g.p.Pressed, fmt.Sprintf("%d %d", uid, b[5]))
		g.p.mu.Unlock()
		go g.p.Remove(uid)
	}
	return nil
}

func (g *gatt) Read(service, char string) ([]byte, error) {
	switch char {
	case battery:
		return []byte{g.p.Battery}, nil
	case entity:
		g.mu.Lock()
		defer g.mu.Unlock()
		return []byte(g.whole), nil
	}
	return nil, iphone.ErrNoService
}

func (g *gatt) Alive() bool { g.p.mu.Lock(); defer g.p.mu.Unlock(); return g.p.gatt == g }
func (g *gatt) Close() {
	g.p.mu.Lock()
	if g.p.gatt == g {
		g.p.gatt = nil
	}
	g.p.mu.Unlock()
}

func (p *Phone) allowed() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.Allowed }

// Allow turns the switches on the iPhone on or off.
func (p *Phone) Allow(on bool) { p.mu.Lock(); p.Allowed = on; p.mu.Unlock() }

// ---- classic Bluetooth: MAP and PBAP ----

func read(r io.Reader) (byte, []byte, error) {
	h := make([]byte, 3)
	if _, err := io.ReadFull(r, h); err != nil {
		return 0, nil, err
	}
	b := make([]byte, int(h[1])<<8+int(h[2])-3)
	_, err := io.ReadFull(r, b)
	return h[0], b, err
}

func seq(id byte, v []byte) []byte {
	return append([]byte{id, byte((len(v) + 3) >> 8), byte(len(v) + 3)}, v...)
}

func pack(code byte, extra []byte, parts ...[]byte) []byte {
	b := append([]byte{code, 0, 0}, extra...)
	for _, p := range parts {
		b = append(b, p...)
	}
	b[1], b[2] = byte(len(b)>>8), byte(len(b))
	return b
}

func (p *Phone) serve(c net.Conn, service uint16) {
	defer c.Close()
	const most = 700 // small, so that things come in pieces
	path := []string{}
	var pending []byte // what is still to be sent
	var up []byte      // what is being received
	var upHead map[byte][]byte
	say := func(b []byte) bool { _, err := c.Write(b); return err == nil }
	for {
		code, b, err := read(c)
		if err != nil {
			return
		}
		switch code {
		case 0x80:
			if !p.allowed() {
				say(pack(0xC3, []byte{0x10, 0, 2, 0xBC}))
				continue
			}
			want := "bb582b40"
			if service == 0x112F {
				want = "796135f0"
			}
			if h := headers(b[4:]); fmt.Sprintf("%x", h[0x46][:4]) != want {
				say(pack(0xC6, []byte{0x10, 0, 2, 0xBC}))
				continue
			}
			say(pack(0xA0, []byte{0x10, 0, most >> 8, most & 0xff}, []byte{0xCB, 0, 0, 0, 9}, seq(0x4A, headers(b[4:])[0x46])))
			continue
		case 0x81:
			say(pack(0xA0, nil))
			return
		case 0x85:
			h := headers(b[2:]) // flags and constants come before any header
			if string(h[0xCB]) != "\x00\x00\x00\x09" || b[0] != 2 {
				say(pack(0xC0, nil))
				continue
			}
			if n := utf(h[0x01]); n == "" {
				path = nil
			} else {
				path = append(path, n)
			}
			say(pack(0xA0, nil))
			continue
		}
		h := headers(b)
		if string(h[0xCB]) != "\x00\x00\x00\x09" {
			say(pack(0xC0, nil))
			continue
		}
		switch code {
		case 0x83:
			if h[0x42] != nil {
				switch strings.TrimRight(string(h[0x42]), "\x00") {
				case "x-bt/MAP-msg-listing":
					if strings.Join(path, "/") != "telecom/msg" {
						say(pack(0xC4, nil))
						continue
					}
					pending = []byte(p.listing(utf(h[0x01]), h[0x4C]))
				case "x-bt/message":
					m := p.message(utf(h[0x01]))
					if m == "" {
						say(pack(0xC4, nil))
						continue
					}
					pending = []byte(m)
				case "x-bt/phonebook":
					if utf(h[0x01]) != "telecom/pb.vcf" {
						say(pack(0xC4, nil))
						continue
					}
					pending = []byte(p.Cards)
				default:
					say(pack(0xC0, nil))
					continue
				}
			}
			n := min(len(pending), most-40)
			part := pending[:n]
			pending = pending[n:]
			if len(pending) > 0 {
				say(pack(0x90, nil, seq(0x48, part)))
			} else {
				say(pack(0xA0, nil, seq(0x49, part)))
			}
		case 0x02, 0x82:
			if len(b)+3 > most {
				say(pack(0xCD, nil))
				return
			}
			if upHead == nil {
				upHead = h
			}
			up = append(append(up, h[0x48]...), h[0x49]...)
			if code == 0x02 {
				say(pack(0x90, nil))
				continue
			}
			typ, data := strings.TrimRight(string(upHead[0x42]), "\x00"), string(up)
			name := utf(upHead[0x01])
			up, upHead = nil, nil
			switch typ {
			case "x-bt/MAP-NotificationRegistration":
				p.mu.Lock()
				p.watch = true
				p.mu.Unlock()
				say(pack(0xA0, nil))
			case "x-bt/message":
				m, ok := envelope(data)
				if !ok || name != "outbox" {
					say(pack(0xC0, nil))
					continue
				}
				p.mu.Lock()
				p.Sent = append(p.Sent, m)
				p.msgs = append(p.msgs, m)
				n := len(p.msgs)
				p.mu.Unlock()
				u := []byte{}
				for _, r := range utf16.Encode([]rune(fmt.Sprintf("%016X\x00", n))) {
					u = append(u, byte(r>>8), byte(r))
				}
				say(pack(0xA0, nil, seq(0x01, u)))
			default:
				say(pack(0xC0, nil))
			}
		default:
			say(pack(0xD1, nil))
		}
	}
}

// envelope reads a bMessage the strict way: every line and the length must be right.
func envelope(s string) (Msg, bool) {
	i := strings.Index(s, "LENGTH:")
	if i < 0 || !strings.HasPrefix(s, "BEGIN:BMSG\r\nVERSION:1.0\r\n") || !strings.HasSuffix(s, "END:BBODY\r\nEND:BENV\r\nEND:BMSG\r\n") || strings.Contains(strings.ReplaceAll(s, "\r\n", ""), "\n") {
		return Msg{}, false
	}
	var n int
	fmt.Sscanf(s[i:], "LENGTH:%d\r\n", &n)
	b := s[i:]
	b = b[strings.Index(b, "\r\n")+2:]
	if len(b) < n || !strings.HasPrefix(b[n:], "END:BBODY") || !strings.HasPrefix(b, "BEGIN:MSG\r\n") || !strings.HasSuffix(b[:n], "\r\nEND:MSG\r\n") {
		return Msg{}, false
	}
	t := strings.TrimSuffix(strings.TrimPrefix(b[:n], "BEGIN:MSG\r\n"), "\r\nEND:MSG\r\n")
	to := s[strings.Index(s, "TEL:")+4:]
	return Msg{From: to[:strings.Index(to, "\r\n")], Me: true, Text: strings.ReplaceAll(t, "\r\n", "\n"), At: time.Now()}, true
}

func (p *Phone) listing(folder string, params []byte) string {
	most := 1024
	for i := 0; i+1 < len(params); i += 2 + int(params[i+1]) {
		if params[i] == 1 {
			most = int(params[i+2])<<8 + int(params[i+3])
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	b := "<?xml version='1.0' encoding='utf-8' standalone='yes' ?>\n<MAP-msg-listing version=\"1.0\">\n"
	for i := len(p.msgs) - 1; i >= 0 && most > 0; i-- {
		m := p.msgs[i]
		if m.Me != (folder == "sent") {
			continue
		}
		most--
		sub := []rune(strings.ReplaceAll(m.Text, "\n", " "))
		sub = sub[:min(len(sub), 60)]
		who := fmt.Sprintf(`sender_name="%s" sender_addressing="%s" recipient_addressing="+15550001111"`, html.EscapeString(m.Name), html.EscapeString(m.From))
		if m.Me {
			who = fmt.Sprintf(`sender_name="" sender_addressing="+15550001111" recipient_name="%s" recipient_addressing="%s"`, html.EscapeString(m.Name), html.EscapeString(m.From))
		}
		b += fmt.Sprintf(`<msg handle="%016X" subject="%s" datetime="%s" %s type="SMS_GSM" size="%d" text="yes" reception_status="complete" attachment_size="0" priority="no" read="yes" sent="no" protected="no"/>`+"\n",
			i+1, html.EscapeString(string(sub)), m.At.Format("20060102T150405"), who, len(m.Text))
	}
	return b + "</MAP-msg-listing>"
}

func (p *Phone) message(handle string) string {
	var i int
	fmt.Sscanf(handle, "%X", &i)
	p.mu.Lock()
	defer p.mu.Unlock()
	if i < 1 || i > len(p.msgs) {
		return ""
	}
	m := p.msgs[i-1]
	msg := "BEGIN:MSG\r\n" + strings.ReplaceAll(m.Text, "\n", "\r\n") + "\r\nEND:MSG\r\n"
	from, to := m.From, "+15550001111"
	if m.Me {
		from, to = to, from
	}
	return "BEGIN:BMSG\r\nVERSION:1.0\r\nSTATUS:READ\r\nTYPE:SMS_GSM\r\nFOLDER:telecom/msg/inbox\r\nBEGIN:VCARD\r\nVERSION:2.1\r\nN:" + m.Name + "\r\nTEL:" + from +
		"\r\nEND:VCARD\r\nBEGIN:BENV\r\nBEGIN:VCARD\r\nVERSION:2.1\r\nN:\r\nTEL:" + to + "\r\nEND:VCARD\r\nBEGIN:BBODY\r\nCHARSET:UTF-8\r\nLENGTH:" + fmt.Sprint(len(msg)) + "\r\n" + msg +
		"END:BBODY\r\nEND:BENV\r\nEND:BMSG\r\n"
}

func headers(b []byte) map[byte][]byte {
	h := map[byte][]byte{}
	for len(b) > 0 {
		n, skip := 0, 1
		switch b[0] >> 6 {
		case 2:
			n = 2
		case 3:
			n = 5
		default:
			if len(b) < 3 {
				return h
			}
			n, skip = int(b[1])<<8+int(b[2]), 3
		}
		if n < skip || n > len(b) {
			return h
		}
		h[b[0]] = append([]byte{}, b[skip:n]...)
		b = b[n:]
	}
	return h
}

func utf(b []byte) string {
	var u []uint16
	for i := 0; i+1 < len(b); i += 2 {
		if c := uint16(b[i])<<8 | uint16(b[i+1]); c != 0 {
			u = append(u, c)
		}
	}
	return string(utf16.Decode(u))
}

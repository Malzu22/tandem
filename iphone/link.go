package iphone

import (
	"errors"
	"io"
	"log"
	"sort"
	"sync"
	"time"
)

// Radio is this computer's Bluetooth.
type Radio interface {
	// Phones lists the phones that are paired with this computer.
	Phones() ([]Found, error)
	// Dial opens one of a phone's classic services.
	Dial(addr uint64, service uint16) (io.ReadWriteCloser, error)
	// Serve offers this computer's side of the texts, which is how an iPhone
	// knows to share them, and hands over the connections that phones make.
	// gone is closed when it ends, for example because Bluetooth was turned off.
	Serve(accept func(addr uint64, c io.ReadWriteCloser)) (stop io.Closer, gone <-chan struct{}, err error)
	// Open connects to a phone's Bluetooth LE side.
	Open(f Found) (GATT, error)
	// Invite makes this computer visible to an iPhone that isn't connected.
	Invite(on bool)
	// Add opens the system's own window for pairing a phone.
	Add() error
}

// GATT is a connection to a phone's Bluetooth LE side.
type GATT interface {
	Listen(service, char string, f func([]byte)) error
	Write(service, char string, b []byte) error
	Read(service, char string) ([]byte, error)
	Alive() bool
	Close()
}

// Found is a paired phone.
type Found struct {
	Addr      uint64 `json:"addr,string"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
}

var (
	ErrOff       = errors.New("Bluetooth is off")
	ErrAway      = errors.New("the iPhone isn't in reach")
	ErrNoService = errors.New("the iPhone doesn't offer that")
	ErrNotPaired = errors.New("not paired")
	ErrRefused   = errors.New("not allowed on the iPhone")
)

const (
	serviceMAS  = 0x1132
	servicePBAP = 0x112F
)

// Text is a text message on the iPhone.
type Text struct {
	Handle string
	Me     bool
	With   string // the other side's number or address
	Name   string
	Text   string
	Date   time.Time
	Read   bool
}

// How one part of the connection is doing.
const (
	Waiting = "waiting" // trying
	Ready   = "ready"
	Blocked = "blocked" // the iPhone says no: a switch on it is off
	Away    = "away"
	Off     = "off" // Bluetooth is off on this computer
	Missing = "missing"
)

// Status is what the setup screen shows.
type Status struct {
	Notes    string `json:"notes"`
	Texts    string `json:"texts"`
	Contacts string `json:"contacts"`
}

// Events is what a Link tells. Every function is called from one of the
// link's own goroutines.
type Events struct {
	Status   func(Status)
	Note     func(Note)
	Gone     func(uid uint32)
	Cleared  func() // the notifications start over
	Media    func(*Media)
	Battery  func(int)
	Texts    func([]Text)
	Contacts func([]Contact)
}

// Link keeps the connection to one iPhone.
type Link struct {
	radio Radio
	phone Found
	ev    Events

	stop chan struct{}
	once sync.Once
	wg   sync.WaitGroup

	mu     sync.Mutex
	status Status
	gatt   GATT

	reading sync.Mutex // the contacts
	telling sync.Mutex // the status

	kick  chan struct{} // look for new texts
	works chan func(*mapClient) error
	redo  chan struct{} // try again now
}

func Start(r Radio, f Found, ev Events) *Link {
	l := &Link{radio: r, phone: f, ev: ev, stop: make(chan struct{}), kick: make(chan struct{}, 1), works: make(chan func(*mapClient) error), redo: make(chan struct{}, 2),
		status: Status{Waiting, Waiting, Waiting}}
	l.wg.Add(2)
	go func() { defer l.wg.Done(); l.runNotes() }()
	go func() { defer l.wg.Done(); l.runTexts() }()
	return l
}

func (l *Link) Close() {
	l.once.Do(func() {
		close(l.stop)
		l.mu.Lock()
		if l.gatt != nil {
			l.gatt.Close()
		}
		l.mu.Unlock()
	})
}

// Again tries right away instead of waiting.
func (l *Link) Again() {
	for i := 0; i < 2; i++ {
		select {
		case l.redo <- struct{}{}:
		default:
		}
	}
}

func (l *Link) Status() Status { l.mu.Lock(); defer l.mu.Unlock(); return l.status }

func (l *Link) set(f func(*Status)) {
	l.mu.Lock()
	old := l.status
	f(&l.status)
	now := l.status
	l.mu.Unlock()
	if old != now {
		log.Printf("iPhone: notifications %s, texts %s, contacts %s", now.Notes, now.Texts, now.Contacts)
		l.telling.Lock() // so that the last one told is the one that is true
		l.ev.Status(l.Status())
		l.telling.Unlock()
	}
}

func (l *Link) sleep(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-l.stop:
		return false
	case <-l.redo:
	case <-t.C:
	}
	return true
}

func state(err error) string {
	var no refused
	switch {
	case errors.Is(err, ErrOff):
		return Off
	case errors.Is(err, ErrAway), errors.Is(err, errLost):
		return Away
	case errors.Is(err, ErrNotPaired), errors.Is(err, ErrNoService):
		return Missing
	case errors.As(err, &no), errors.Is(err, ErrRefused):
		return Blocked
	}
	return Waiting
}

// ---- notifications and music ----

func (l *Link) runNotes() {
	wait := 3 * time.Second
	for {
		began := time.Now()
		err := l.notes()
		l.radio.Invite(false)
		if err != nil {
			log.Print("iPhone notifications: ", err)
		}
		l.set(func(s *Status) { s.Notes = state(err) })
		if time.Since(began) > time.Minute {
			wait = 3 * time.Second
		}
		if !l.sleep(wait) {
			return
		}
		wait = min(wait*2, 25*time.Second)
	}
}

var errLost = errors.New("the connection was lost")

var probeAfter = 75 * time.Second

func (l *Link) notes() error {
	select {
	case <-l.stop:
		return nil
	default:
	}
	l.radio.Invite(true)
	g, err := l.radio.Open(l.phone)
	if err != nil {
		return err
	}
	l.mu.Lock()
	l.gatt = g
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.gatt = nil
		l.mu.Unlock()
		g.Close()
	}()

	data := make(chan []byte, 256)
	source := make(chan sourceEvent, 1024)
	if err := g.Listen(ancsService, ancsData, func(b []byte) {
		select {
		case data <- b:
		default:
		}
	}); err != nil {
		return err
	}
	l.ev.Cleared()
	if err := g.Listen(ancsService, ancsSource, func(b []byte) {
		if e, ok := parseSource(b); ok {
			select {
			case source <- e:
			default:
			}
		}
	}); err != nil {
		return err
	}
	l.radio.Invite(false)
	l.set(func(s *Status) { s.Notes = Ready })
	defer l.ev.Cleared() // they can't be answered any more
	l.look()
	l.Again() // the phone is here, so the texts can connect too

	tunes := make(chan []byte, 64)
	l.music(g, tunes)
	charge := make(chan int, 4)
	level := func(b []byte) {
		if len(b) > 0 && b[0] <= 100 {
			select {
			case charge <- int(b[0]):
			default:
			}
		}
	}
	if g.Listen(batteryService, batteryLevel, level) == nil {
		if b, err := g.Read(batteryService, batteryLevel); err == nil {
			level(b)
		}
	}

	names := map[string]string{}
	media := &Media{}
	alive := time.NewTicker(2 * time.Second)
	defer alive.Stop()
	dead, silent, heard := 0, 0, time.Now()
	fetch := func(req, head []byte, want int) (map[byte]string, error) {
		for len(data) > 0 {
			<-data
		}
		if err := g.Write(ancsService, ancsControl, req); err != nil {
			return nil, err
		}
		a := answer{head: head, want: want}
		late := time.NewTimer(5 * time.Second)
		defer late.Stop()
		for {
			select {
			case b := <-data:
				if got, ok := a.add(b); ok {
					return got, nil
				}
			case <-late.C:
				return nil, errors.New("no answer")
			case <-l.stop:
				return nil, errLost
			}
		}
	}
	for {
		select {
		case <-l.stop:
			return nil
		case e := <-source:
			heard = time.Now()
			if e.what == 2 {
				l.ev.Gone(e.uid)
				continue
			}
			req, attrs := askAbout(e)
			got, err := fetch(req, req[:5], len(attrs))
			if err != nil {
				if !g.Alive() {
					return errLost
				}
				continue // it was gone again already
			}
			n := e.note(got)
			if n.AppName = names[n.App]; n.AppName == "" && n.App != "" {
				q := askAppName(n.App)
				if r, err := fetch(q, q[:len(q)-1], 1); err == nil {
					names[n.App] = r[0]
				}
				n.AppName = names[n.App]
			}
			l.ev.Note(n)
			if n.App == Messages && !n.Old {
				l.look()
			}
		case b := <-tunes:
			if whole := media.update(b); whole != nil {
				if g.Write(amsService, amsWhole, whole) == nil {
					if v, err := g.Read(amsService, amsWhole); err == nil {
						media.set(whole[0], whole[1], string(v))
					}
				}
			}
			if len(tunes) == 0 {
				m := *media
				l.ev.Media(&m)
			}
		case c := <-charge:
			l.ev.Battery(c)
		case <-alive.C:
			if g.Alive() {
				dead = 0
			} else if dead++; dead >= 3 {
				l.ev.Media(nil)
				return errLost
			}
			// A switch that was turned off and on again on the iPhone leaves a
			// connection that looks fine but says nothing. So ask it something.
			if dead == 0 && time.Since(heard) > probeAfter {
				heard = time.Now()
				q := askAppName(Messages)
				if _, err := fetch(q, q[:len(q)-1], 1); err == nil {
					silent = 0
				} else if silent++; silent >= 2 {
					return errLost
				}
			}
		}
	}
}

// Messages is the iPhone's own app for texts.
const Messages = "com.apple.MobileSMS"

func (l *Link) music(g GATT, tunes chan []byte) {
	if err := g.Listen(amsService, amsUpdate, func(b []byte) {
		select {
		case tunes <- b:
		default:
		}
	}); err != nil {
		log.Print("iPhone music: ", err)
		return
	}
	_ = g.Listen(amsService, amsRemote, func([]byte) {}) // it only takes commands from someone listening
	for _, q := range [][]byte{{amsPlayer, 0, 1}, {amsTrack, 0, 1, 2, 3}} {
		if err := g.Write(amsService, amsUpdate, q); err != nil {
			log.Print("iPhone music: ", err)
		}
	}
}

func (l *Link) write(service, char string, b []byte) error {
	l.mu.Lock()
	g := l.gatt
	l.mu.Unlock()
	if g == nil {
		return ErrAway
	}
	return g.Write(service, char, b)
}

// Act presses one of a notification's two buttons. For most, the second clears it.
func (l *Link) Act(uid uint32, yes bool) error {
	return l.write(ancsService, ancsControl, doAction(uid, yes))
}

// Play sends a media button: play, pause, next, prev, louder, quieter.
func (l *Link) Play(cmd string) error {
	c, ok := mediaCommands[cmd]
	if !ok {
		return errors.New("an iPhone can't do that from here")
	}
	return l.write(amsService, amsRemote, []byte{c})
}

// ---- texts and contacts ----

func (l *Link) look() {
	select {
	case l.kick <- struct{}{}:
	default:
	}
}

// Reports takes a connection on which the phone says what changed.
func (l *Link) Reports(c io.ReadWriteCloser) { _ = serveEvents(c, func(event) { l.look() }) }

func (l *Link) runTexts() {
	wait := 4 * time.Second
	for {
		began := time.Now()
		err := l.texts()
		if err != nil {
			log.Print("iPhone texts: ", err)
		}
		l.set(func(s *Status) {
			if s.Texts = state(err); s.Contacts != Ready {
				s.Contacts = s.Texts
			}
		})
		if time.Since(began) > time.Minute {
			wait = 4 * time.Second
		}
		if !l.sleep(wait) {
			return
		}
		wait = min(wait*2, time.Minute)
	}
}

func (l *Link) texts() error {
	select {
	case <-l.stop:
		return nil
	default:
	}
	c, err := l.radio.Dial(l.phone.Addr, serviceMAS)
	if err != nil {
		if errors.Is(err, ErrNoService) {
			l.contacts()
		}
		return err
	}
	defer c.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-l.stop:
			c.Close()
		case <-done:
		}
	}()
	m, err := openMAP(c)
	if err != nil {
		return err
	}
	if err := m.watch(); err != nil {
		var no refused
		if !errors.As(err, &no) {
			return err
		}
		log.Print("iPhone texts: it won't report changes: ", err)
	}
	seen := map[string]bool{}
	if err := l.sync(m, seen, 60); err != nil {
		return err
	}
	l.set(func(s *Status) { s.Texts = Ready })
	go l.contacts()
	poll, polls := time.NewTicker(45*time.Second), 0
	defer poll.Stop()
	for {
		select {
		case <-l.stop:
			return nil
		case f := <-l.works:
			if err := f(m); err != nil {
				return err
			}
			l.look()
		case <-l.kick:
			// The notification can be a little ahead of the text itself.
			for _, d := range []time.Duration{300 * time.Millisecond, 1500 * time.Millisecond} {
				if !l.pause(d) {
					return nil
				}
				n := len(seen)
				if err := l.sync(m, seen, 12); err != nil {
					return err
				}
				if len(seen) > n {
					break
				}
			}
		case <-l.redo:
			go l.contacts()
		case <-poll.C:
			if polls++; polls%4 == 0 { // the switch may have been turned on since
				go l.contacts()
			}
			if err := l.sync(m, seen, 12); err != nil {
				return err
			}
		}
	}
}

func (l *Link) pause(d time.Duration) bool {
	select {
	case <-l.stop:
		return false
	case <-time.After(d):
		return true
	}
}

// sync gets the newest texts that weren't seen yet.
func (l *Link) sync(m *mapClient, seen map[string]bool, most int) error {
	var out []Text
	for _, folder := range []string{"inbox", "sent"} {
		list, err := m.list(folder, most)
		var no refused
		if errors.As(err, &no) && folder == "sent" {
			continue // not every iPhone shares this one
		}
		if err != nil {
			return err
		}
		for _, x := range list {
			key := folder + x.Handle
			if seen[key] {
				continue
			}
			t := Text{Handle: x.Handle, Me: folder == "sent", With: x.From, Name: x.Name, Text: x.Subject, Date: x.Date, Read: x.Read}
			b, err := m.message(x.Handle)
			if err != nil && !errors.As(err, &no) {
				return err
			}
			seen[key] = true
			if err == nil && b.Text != "" {
				t.Text = b.Text
			}
			if t.Me {
				if t.With, t.Name = x.To, x.ToName; t.With == "" && len(b.To) > 0 {
					t.With = b.To[0]
				}
			} else if t.With == "" {
				t.With = b.From
			}
			if t.Name == "" && !t.Me {
				t.Name = b.Name
			}
			if address(t.Name) == address(t.With) {
				t.Name = ""
			}
			if t.With != "" && t.Text != "" {
				out = append(out, t)
			}
		}
	}
	if len(out) > 0 {
		sort.SliceStable(out, func(i, j int) bool { return out[i].Date.Before(out[j].Date) })
		l.ev.Texts(out)
	}
	return nil
}

// patience is how long a text waits for its turn: longer while the phone is
// here but still handing over its older ones.
func (l *Link) patience() time.Duration {
	if s := l.Status(); s.Texts == Ready || s.Texts == Waiting && s.Notes == Ready {
		return 25 * time.Second
	}
	return 4 * time.Second
}

// Send has the iPhone send a text, as an iMessage if it can.
func (l *Link) Send(to, words string) error {
	res := make(chan error, 1)
	f := func(m *mapClient) error {
		_, err := m.send(to, words)
		res <- err
		var no refused
		if errors.As(err, &no) {
			return nil // the connection itself is fine
		}
		return err
	}
	select {
	case l.works <- f:
	case <-l.stop:
		return ErrAway
	case <-time.After(l.patience()):
		return ErrAway
	}
	select {
	case err := <-res:
		return err
	case <-time.After(40 * time.Second):
		return errors.New("timeout")
	}
}

func (l *Link) contacts() {
	if !l.reading.TryLock() {
		return
	}
	defer l.reading.Unlock()
	if l.Status().Contacts == Ready {
		return
	}
	c, err := l.radio.Dial(l.phone.Addr, servicePBAP)
	if err == nil {
		var list []Contact
		t := time.AfterFunc(90*time.Second, func() { c.Close() })
		list, err = readContacts(c)
		t.Stop()
		c.Close()
		if err == nil {
			l.ev.Contacts(list)
			l.set(func(s *Status) { s.Contacts = Ready })
			return
		}
	}
	log.Print("iPhone contacts: ", err)
	l.set(func(s *Status) { s.Contacts = state(err) })
}

// Address is what two ways of writing the same number have in common.
func Address(s string) string { return address(s) }

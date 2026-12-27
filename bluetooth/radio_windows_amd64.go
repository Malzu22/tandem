package bluetooth

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/Malzu22/tandem/iphone"
)

type radio struct {
	mu     sync.Mutex
	invite *invitation
}

// New is this computer's Bluetooth.
func New() iphone.Radio { return &radio{} }

const (
	gattNS = "Windows.Devices.Bluetooth.GenericAttributeProfile."
	advNS  = "Windows.Devices.Bluetooth.Advertisement."

	ancs = "7905F431-B5CE-4E99-A40F-4B1E122D00D0"
)

// on says whether there is a Bluetooth radio and it's switched on.
func on() error {
	f, err := factory("Windows.Devices.Bluetooth.BluetoothAdapter", "8b02fb6a-ac4c-4741-8661-8eab7d17ea9f")
	if err != nil {
		return err
	}
	defer f.release()
	a, err := f.async(8*time.Second, 8)
	if err != nil {
		return err
	}
	if a == nil {
		return iphone.ErrOff
	}
	defer a.release()
	r, err := a.async(8*time.Second, 13)
	if err != nil || r == nil {
		return nil // it's there, and that's all that can be said
	}
	defer r.release()
	if st, err := r.number(9); err == nil && st >= 2 {
		return iphone.ErrOff
	}
	return nil
}

type paired struct{ id, name string }

// lowEnergy lists what is paired over Bluetooth LE.
func lowEnergy() ([]paired, error) {
	s, err := factory("Windows.Devices.Bluetooth.BluetoothLEDevice", "5f12c06b-3bac-43e8-ad16-563271bd41c2")
	if err != nil {
		return nil, err
	}
	defer s.release()
	var sel uintptr
	if err := s.call(6, 1, uintptr(unsafe.Pointer(&sel))); err != nil {
		return nil, err
	}
	defer dropString(sel)
	d, err := factory("Windows.Devices.Enumeration.DeviceInformation", "c17f100e-3a46-4a78-8013-769dc9b97390")
	if err != nil {
		return nil, err
	}
	defer d.release()
	l, err := d.async(15*time.Second, 10, sel)
	if err != nil {
		return nil, err
	}
	defer l.release()
	var out []paired
	for _, x := range items(l) {
		id, _ := x.str(6)
		name, _ := x.str(7)
		x.release()
		out = append(out, paired{id, name})
	}
	return out, nil
}

func (r *radio) Phones() ([]iphone.Found, error) {
	if err := on(); err != nil {
		return nil, err
	}
	l := classicPhones()
	le, err := lowEnergy()
	if err != nil {
		log.Print("Bluetooth: ", err)
	}
next:
	for _, p := range le {
		a := addressOf(p.id)
		for _, f := range l {
			if f.Addr == a {
				continue next
			}
		}
		if strings.Contains(strings.ToLower(p.name), "iphone") {
			l = append(l, iphone.Found{Addr: a, Name: p.name})
		}
	}
	return l, nil
}

// Add opens the window in which Windows pairs a phone.
func (r *radio) Add() error {
	w := filepath.Join(os.Getenv("SystemRoot"), "System32", "DevicePairingWizard.exe")
	if _, err := os.Stat(w); err == nil {
		c := exec.Command(w)
		if err := c.Start(); err == nil {
			go func() { _ = c.Wait() }()
			return nil
		}
	}
	return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", "ms-settings:bluetooth").Start()
}

// ---- Bluetooth LE ----

type gatt struct {
	dev, dev3, session *com

	mu       sync.Mutex
	services map[string]*com
	chars    map[string]*com
	stops    []func()
	closed   bool
}

func (r *radio) Open(f iphone.Found) (iphone.GATT, error) {
	if err := on(); err != nil {
		return nil, err
	}
	le, err := lowEnergy()
	if err != nil {
		return nil, err
	}
	id := ""
	for _, p := range le {
		if addressOf(p.id) == f.Addr {
			id = p.id
		}
	}
	for _, p := range le {
		if id == "" && p.name == f.Name {
			id = p.id
		}
	}
	if id == "" {
		return nil, iphone.ErrNotPaired
	}
	s, err := factory("Windows.Devices.Bluetooth.BluetoothLEDevice", "c8cf1a19-f0b6-4bf0-8689-41303de2d9f4")
	if err != nil {
		return nil, err
	}
	defer s.release()
	h := newString(id)
	defer dropString(h)
	obj, err := s.async(10*time.Second, 6, h)
	if err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, iphone.ErrAway
	}
	defer obj.release()
	g := &gatt{services: map[string]*com{}, chars: map[string]*com{}}
	if g.dev, err = obj.as(guid("b5ee2f7b-4ad8-4642-ac48-80a0b500e887")); err == nil {
		g.dev3, err = obj.as(guid("aee9e493-44ac-40dc-af33-b2c13c01ca46"))
	}
	if err != nil {
		g.Close()
		return nil, err
	}
	g.hold(obj)
	return g, nil
}

// hold asks Windows to stay connected to the phone whenever it's near.
func (g *gatt) hold(obj *com) {
	d4, err := obj.as(guid("2b605031-2248-4b2f-acf0-7cee36fc5870"))
	if err != nil {
		return
	}
	defer d4.release()
	id, err := d4.get(6)
	if err != nil {
		return
	}
	defer id.release()
	f, err := factory(gattNS+"GattSession", "2e65b95c-539f-4db7-82a8-73bdbbf73ebf")
	if err != nil {
		return
	}
	defer f.release()
	s, err := f.async(8*time.Second, 6, uintptr(unsafe.Pointer(id)))
	if err != nil || s == nil {
		return
	}
	g.session = s
	if can, err := s.flag(7); err == nil && can {
		_ = s.call(8, 1)
	}
}

func (g *gatt) Alive() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return false
	}
	st, err := g.dev.number(9)
	return err == nil && st == 1
}

func (g *gatt) Close() {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	g.closed = true
	stops, chars, services := g.stops, g.chars, g.services
	g.mu.Unlock()
	for _, f := range stops {
		f()
	}
	for _, c := range chars {
		c.release()
	}
	for _, s := range services {
		s.close()
	}
	g.session.close()
	g.dev3.release()
	g.dev.close()
}

// said turns the outcome of talking to the phone into an error.
func said(res *com, err error) error {
	if err != nil {
		if errors.Is(err, errSlow) {
			return iphone.ErrAway
		}
		return err
	}
	if res == nil {
		return iphone.ErrAway
	}
	st, err := res.number(6)
	if err != nil {
		return err
	}
	switch st {
	case 0:
		return nil
	case 1:
		return iphone.ErrAway
	case 3:
		return iphone.ErrRefused
	}
	// The phone's own reason, such as "not allowed yet".
	if p, err := res.get(7); err == nil && p != nil {
		defer p.release()
		if v, err := p.number(6); err == nil {
			switch v & 0xff {
			case 0x05, 0x08, 0x0C, 0x0F:
				return iphone.ErrRefused
			}
		}
	}
	return fmt.Errorf("the iPhone turned that down (%d)", st)
}

var iidService3 = guid("b293a950-0c53-437c-a9b3-5c3210c6e569")

func (g *gatt) service(uuid string) (*com, error) { // g.mu is held
	if s := g.services[uuid]; s != nil {
		return s, nil
	}
	res, err := g.dev3.async(20*time.Second, 11, uintptr(unsafe.Pointer(guid(uuid))), 1)
	if err := said(res, err); err != nil {
		res.release()
		return nil, fmt.Errorf("service %s: %w", uuid[:8], err)
	}
	defer res.release()
	l, err := res.get(8)
	if err != nil {
		return nil, err
	}
	defer l.release()
	var s *com
	for _, x := range items(l) {
		if s == nil {
			s, _ = x.as(iidService3)
		}
		x.release()
	}
	if s == nil {
		return nil, fmt.Errorf("service %s: %w", uuid[:8], iphone.ErrNoService)
	}
	op, err := s.start(10, 3) // shared with other programs
	if err == nil {
		if r, err := await(op, 10*time.Second); err == nil && r.num != 1 && r.num != 2 {
			s.close()
			return nil, fmt.Errorf("service %s: another program is using it (%d)", uuid[:8], r.num)
		}
	}
	g.services[uuid] = s
	return s, nil
}

func (g *gatt) char(service, uuid string) (*com, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return nil, iphone.ErrAway
	}
	if c := g.chars[uuid]; c != nil {
		return c, nil
	}
	s, err := g.service(service)
	if err != nil {
		return nil, err
	}
	res, err := s.async(15*time.Second, 14, uintptr(unsafe.Pointer(guid(uuid))), 1)
	if err := said(res, err); err != nil {
		res.release()
		return nil, fmt.Errorf("characteristic %s: %w", uuid[:8], err)
	}
	defer res.release()
	l, err := res.get(8)
	if err != nil {
		return nil, err
	}
	defer l.release()
	var c *com
	for _, x := range items(l) {
		if c == nil {
			c, _ = x.as(iidChar)
		}
		x.release()
	}
	if c == nil {
		return nil, iphone.ErrNoService
	}
	g.chars[uuid] = c
	return c, nil
}

const (
	charID    = "59cb50c1-5934-4f68-a198-eb864fa44e6b"
	changedID = "d21bdb54-06e3-4ed8-a263-acfac8ba7313"
)

var (
	iidChar    = guid(charID)
	iidChar3   = guid("3f3c663e-93d4-406b-b817-db81f8ed53b3")
	iidChanged = typedEventHandler(gattNS+"GattCharacteristic", charID, gattNS+"GattValueChangedEventArgs", changedID)
)

func (g *gatt) Listen(service, uuid string, f func([]byte)) error {
	c, err := g.char(service, uuid)
	if err != nil {
		return err
	}
	h := newHandler(iidChanged, func(args *com) {
		if b, err := args.get(6); err == nil {
			v := readBuffer(b)
			b.release()
			f(v)
		}
	})
	defer h.release() // Windows keeps its own
	var token int64
	if err := c.call(20, uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(&token))); err != nil {
		return err
	}
	stop := func() { _ = c.call(21, uintptr(token)) }
	c3, err := c.as(iidChar3)
	if err != nil {
		stop()
		return err
	}
	defer c3.release()
	res, err := c3.async(20*time.Second, 12, 1)
	if err := said(res, err); err != nil {
		res.release()
		stop()
		return fmt.Errorf("listening to %s: %w", uuid[:8], err)
	}
	res.release()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		stop()
		return iphone.ErrAway
	}
	g.stops = append(g.stops, stop)
	return nil
}

func (g *gatt) Write(service, uuid string, b []byte) error {
	c, err := g.char(service, uuid)
	if err != nil {
		return err
	}
	c3, err := c.as(iidChar3)
	if err != nil {
		return err
	}
	defer c3.release()
	buf, err := newBuffer(b)
	if err != nil {
		return err
	}
	defer buf.release()
	res, err := c3.async(10*time.Second, 11, uintptr(unsafe.Pointer(buf)), 0)
	defer res.release()
	return said(res, err)
}

func (g *gatt) Read(service, uuid string) ([]byte, error) {
	c, err := g.char(service, uuid)
	if err != nil {
		return nil, err
	}
	res, err := c.async(10*time.Second, 15, 1)
	defer res.release()
	if err != nil {
		return nil, err
	}
	if st, err := res.number(6); err != nil || st != 0 {
		return nil, errors.New("the iPhone didn't say")
	}
	b, err := res.get(7)
	if err != nil {
		return nil, err
	}
	defer b.release()
	return readBuffer(b), nil
}

// ---- being found ----

// invitation makes this computer visible as something that wants the iPhone's
// notifications, which is what makes an iPhone connect to it by itself.
type invitation struct{ provider, publisher *com }

func (r *radio) Invite(yes bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !yes {
		r.invite.stop()
		r.invite = nil
		return
	}
	if r.invite != nil || on() != nil {
		return
	}
	i := &invitation{}
	if err := i.offer(); err != nil {
		log.Print("Bluetooth: being visible: ", err)
	}
	if err := i.ask(); err != nil {
		log.Print("Bluetooth: asking for notifications: ", err)
	}
	r.invite = i
}

func (i *invitation) stop() {
	if i == nil {
		return
	}
	if i.publisher != nil {
		_ = i.publisher.call(9)
		i.publisher.release()
	}
	if i.provider != nil {
		_ = i.provider.call(12)
		i.provider.release()
	}
}

// offer is a small service of this computer's own that an iPhone can connect to.
func (i *invitation) offer() error {
	f, err := factory(gattNS+"GattServiceProvider", "31794063-5256-4054-a4f4-7bbe7755a57e")
	if err != nil {
		return err
	}
	defer f.release()
	res, err := f.async(8*time.Second, 6, uintptr(unsafe.Pointer(guid("7a1c0f10-54d3-4a5e-9f1b-0c6f3a1e5b01"))))
	if err != nil {
		return err
	}
	defer res.release()
	p, err := res.get(7)
	if err != nil {
		return err
	}
	if p == nil {
		return iphone.ErrOff
	}
	svc, err := p.get(6)
	if err != nil {
		p.release()
		return err
	}
	defer svc.release()
	if q, err := activate(gattNS+"GattLocalCharacteristicParameters", "faf73db4-4cff-44c7-8445-040e6ead0063"); err == nil {
		if b, err := newBuffer([]byte{1}); err == nil {
			_ = q.call(6, uintptr(unsafe.Pointer(b)))
			b.release()
		}
		_ = q.call(8, 2)  // it can be read
		_ = q.call(10, 2) // by something that is paired
		if c, err := svc.async(8*time.Second, 7, uintptr(unsafe.Pointer(guid("7a1c0f11-54d3-4a5e-9f1b-0c6f3a1e5b01"))), uintptr(unsafe.Pointer(q))); err == nil {
			c.release()
		}
		q.release()
	}
	q, err := activate(gattNS+"GattServiceProviderAdvertisingParameters", "e2ce31ab-6315-4c22-9bd7-781dbc3d8d82")
	if err != nil {
		p.release()
		return err
	}
	defer q.release()
	_ = q.call(6, 1)
	_ = q.call(8, 1)
	if err := p.call(11, uintptr(unsafe.Pointer(q))); err != nil {
		p.release()
		return err
	}
	i.provider = p
	return nil
}

// ask puts Apple's service in the air as one that this computer is looking for.
func (i *invitation) ask() error {
	p, err := activate(advNS+"BluetoothLEAdvertisementPublisher", "cde820f9-d9fa-43d6-a264-ddd8b7da8b78")
	if err != nil {
		return err
	}
	ad, err := p.get(7)
	if err != nil {
		p.release()
		return err
	}
	defer ad.release()
	list, err := ad.get(12)
	if err != nil {
		p.release()
		return err
	}
	defer list.release()
	g := guid(ancs)
	raw := (*[16]byte)(unsafe.Pointer(g))
	id := make([]byte, 16) // the last byte first
	for n, b := range append([]byte{}, raw[8:]...) {
		id[7-n] = b
	}
	for n, b := range []int{6, 7, 4, 5, 0, 1, 2, 3} {
		id[8+n] = raw[b]
	}
	buf, err := newBuffer(id)
	if err != nil {
		p.release()
		return err
	}
	defer buf.release()
	f, err := factory(advNS+"BluetoothLEAdvertisementDataSection", "e7a40942-a845-4045-bf7e-3e9971db8a6b")
	if err != nil {
		p.release()
		return err
	}
	defer f.release()
	var sec *com
	if err = f.call(6, 0x15, uintptr(unsafe.Pointer(buf)), uintptr(unsafe.Pointer(&sec))); err == nil {
		err = list.call(13, uintptr(unsafe.Pointer(sec))) // IVector.Append
		sec.release()
	}
	if err == nil {
		err = p.call(8)
	}
	if err != nil {
		p.release()
		return err
	}
	i.publisher = p
	return nil
}

var _ = syscall.GUID{}

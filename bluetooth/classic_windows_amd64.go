package bluetooth

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/Malzu22/tandem/iphone"
)

// Classic Bluetooth: Winsock knows it as address family 32.

var (
	ws2   = syscall.NewLazyDLL("ws2_32.dll")
	btapi = syscall.NewLazyDLL("BluetoothApis.dll")

	pSocket      = ws2.NewProc("socket")
	pConnect     = ws2.NewProc("connect")
	pBind        = ws2.NewProc("bind")
	pListen      = ws2.NewProc("listen")
	pAccept      = ws2.NewProc("accept")
	pGetSockName = ws2.NewProc("getsockname")
	pSetSockOpt  = ws2.NewProc("setsockopt")
	pSend        = ws2.NewProc("send")
	pRecv        = ws2.NewProc("recv")
	pClose       = ws2.NewProc("closesocket")
	pSetService  = ws2.NewProc("WSASetServiceW")

	pFirstDevice = btapi.NewProc("BluetoothFindFirstDevice")
	pNextDevice  = btapi.NewProc("BluetoothFindNextDevice")
	pCloseDevice = btapi.NewProc("BluetoothFindDeviceClose")
)

const badSocket = ^uintptr(0)

func failure(err error) error {
	var no syscall.Errno
	if !errors.As(err, &no) {
		return err
	}
	switch no {
	case 10047, 10050: // there is no Bluetooth, or it's off
		return fmt.Errorf("%w (%d)", iphone.ErrOff, no)
	case 10060, 10064, 10065, 10051:
		return fmt.Errorf("%w (%d)", iphone.ErrAway, no)
	case 10049, 10061, 10108, 10110:
		return fmt.Errorf("%w (%d)", iphone.ErrNoService, no)
	case 10013:
		return fmt.Errorf("%w (%d)", iphone.ErrNotPaired, no)
	}
	return err
}

// conn is a connection to one of the phone's services.
type conn struct {
	s    uintptr
	once sync.Once
}

func (c *conn) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	r, _, err := pRecv.Call(c.s, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0)
	if n := int32(r); n > 0 {
		return int(n), nil
	} else if n == 0 {
		return 0, io.EOF
	}
	return 0, failure(err)
}

func (c *conn) Write(b []byte) (int, error) {
	done := 0
	for done < len(b) {
		r, _, err := pSend.Call(c.s, uintptr(unsafe.Pointer(&b[done])), uintptr(len(b)-done), 0)
		n := int32(r)
		if n <= 0 {
			return done, failure(err)
		}
		done += int(n)
	}
	return done, nil
}

func (c *conn) Close() error {
	c.once.Do(func() { _, _, _ = pClose.Call(c.s) })
	return nil
}

var winsock sync.Once

func newSocket() (*conn, error) {
	winsock.Do(func() {
		var d syscall.WSAData
		_ = syscall.WSAStartup(0x202, &d)
	})
	s, _, err := pSocket.Call(32, 1, 3) // AF_BTH, SOCK_STREAM, BTHPROTO_RFCOMM
	if s == badSocket {
		return nil, failure(err)
	}
	yes := uint32(1)
	for _, o := range []uint32{0x80000001, 0x00000002} { // only a paired phone, and nothing in the clear
		_, _, _ = pSetSockOpt.Call(s, 3, uintptr(o), uintptr(unsafe.Pointer(&yes)), 4)
	}
	return &conn{s: s}, nil
}

func (r *radio) Dial(addr uint64, service uint16) (io.ReadWriteCloser, error) {
	c, err := newSocket()
	if err != nil {
		return nil, err
	}
	t := time.AfterFunc(30*time.Second, func() { c.Close() })
	a := sockaddr(addr, service, 0)
	n, _, err := pConnect.Call(c.s, uintptr(unsafe.Pointer(&a[0])), uintptr(len(a)))
	if !t.Stop() {
		return nil, iphone.ErrAway
	}
	if int32(n) != 0 {
		c.Close()
		return nil, failure(err)
	}
	return c, nil
}

// ---- this computer's side ----

type blob struct {
	size uint32
	data *byte
}

type querySet struct {
	size      uint32
	name      *uint16
	class     *syscall.GUID
	version   uintptr
	comment   *uint16
	namespace uint32
	provider  *syscall.GUID
	context   *uint16
	protocols uint32
	protocol  uintptr
	query     *uint16
	addresses uint32
	address   uintptr
	flags     uint32
	blob      *blob
}

// published is a service record that this computer shows.
type published struct {
	version uint32
	handle  uintptr
	raw     []byte
	blob    blob
	set     querySet
}

func publish(rec []byte) (*published, error) {
	p := &published{version: 1}
	// BTH_SET_SERVICE: two pointers, the class bits, five reserved, the length, the record.
	p.raw = make([]byte, 44+len(rec))
	*(**uint32)(unsafe.Pointer(&p.raw[0])) = &p.version
	*(**uintptr)(unsafe.Pointer(&p.raw[8])) = &p.handle
	binary.LittleEndian.PutUint32(p.raw[40:], uint32(len(rec)))
	copy(p.raw[44:], rec)
	p.blob = blob{uint32(len(p.raw)), &p.raw[0]}
	p.set = querySet{namespace: 16, blob: &p.blob}
	p.set.size = uint32(unsafe.Sizeof(p.set))
	r, _, err := pSetService.Call(uintptr(unsafe.Pointer(&p.set)), 0, 0)
	if int32(r) != 0 {
		return nil, failure(err)
	}
	return p, nil
}

func (p *published) remove() {
	if p != nil {
		_, _, _ = pSetService.Call(uintptr(unsafe.Pointer(&p.set)), 2, 0)
	}
}

type server struct {
	c    *conn
	recs []*published
	once sync.Once
}

func (s *server) Close() error {
	s.once.Do(func() {
		for _, r := range s.recs {
			r.remove()
		}
		s.c.Close()
	})
	return nil
}

func (r *radio) Serve(accept func(uint64, io.ReadWriteCloser)) (io.Closer, <-chan struct{}, error) {
	c, err := newSocket()
	if err != nil {
		return nil, nil, err
	}
	a := sockaddr(0, 0, 0xFFFFFFFF) // any free channel
	if n, _, err := pBind.Call(c.s, uintptr(unsafe.Pointer(&a[0])), uintptr(len(a))); int32(n) != 0 {
		c.Close()
		return nil, nil, failure(err)
	}
	if n, _, err := pListen.Call(c.s, 2); int32(n) != 0 {
		c.Close()
		return nil, nil, failure(err)
	}
	size := int32(len(a))
	if n, _, err := pGetSockName.Call(c.s, uintptr(unsafe.Pointer(&a[0])), uintptr(unsafe.Pointer(&size))); int32(n) != 0 {
		c.Close()
		return nil, nil, failure(err)
	}
	s := &server{c: c}
	p, err := publish(reports(a[26]))
	if err != nil {
		c.Close()
		return nil, nil, err
	}
	s.recs = append(s.recs, p)
	if p, err := publish(reader()); err == nil {
		s.recs = append(s.recs, p)
	} else {
		log.Print("Bluetooth: contacts record: ", err)
	}
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		for {
			from := make([]byte, 40)
			size := int32(len(from))
			n, _, _ := pAccept.Call(c.s, uintptr(unsafe.Pointer(&from[0])), uintptr(unsafe.Pointer(&size)))
			if n == badSocket {
				return
			}
			go accept(binary.LittleEndian.Uint64(from[2:]), &conn{s: n})
		}
	}()
	return s, gone, nil
}

// ---- the phones that are paired ----

type deviceInfo struct {
	size                             uint32
	addr                             uint64
	class                            uint32
	connected, remembered, authentic int32
	seen, used                       [8]uint16
	name                             [248]uint16
}

type deviceSearch struct {
	size                                          uint32
	authentic, remembered, unknown, conn, inquiry int32
	timeout                                       byte
	radio                                         uintptr
}

func classicPhones() (out []iphone.Found) {
	if pFirstDevice.Find() != nil {
		return nil
	}
	q := deviceSearch{authentic: 1, remembered: 1, conn: 1}
	q.size = uint32(unsafe.Sizeof(q))
	d := deviceInfo{}
	d.size = uint32(unsafe.Sizeof(d))
	h, _, _ := pFirstDevice.Call(uintptr(unsafe.Pointer(&q)), uintptr(unsafe.Pointer(&d)))
	if h == 0 {
		return nil
	}
	defer pCloseDevice.Call(h)
	for {
		if d.authentic != 0 && d.class>>8&0x1f == 2 { // a phone
			out = append(out, iphone.Found{Addr: d.addr, Name: syscall.UTF16ToString(d.name[:]), Connected: d.connected != 0})
		}
		d = deviceInfo{size: d.size}
		if r, _, _ := pNextDevice.Call(h, uintptr(unsafe.Pointer(&d))); r == 0 {
			return out
		}
	}
}

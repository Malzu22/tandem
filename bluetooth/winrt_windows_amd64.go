package bluetooth

import (
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// The Windows Runtime, called directly. Every object is a pointer to a table of
// functions: three of IUnknown, three of IInspectable, then its own from 6 on.
// The numbers used here are the order in Microsoft's own description.

var (
	combase = syscall.NewLazyDLL("combase.dll")

	pActivationFactory = combase.NewProc("RoGetActivationFactory")
	pActivateInstance  = combase.NewProc("RoActivateInstance")
	pCreateString      = combase.NewProc("WindowsCreateString")
	pDeleteString      = combase.NewProc("WindowsDeleteString")
	pStringBuffer      = combase.NewProc("WindowsGetStringRawBuffer")
	pMTAUsage          = combase.NewProc("CoIncrementMTAUsage")
)

type hresult uint32

func (h hresult) Error() string { return fmt.Sprintf("Windows error %08X", uint32(h)) }

type com struct{ vt *[64]uintptr }

// call runs function i of the object.
//
//go:uintptrescapes
func (c *com) call(i int, args ...uintptr) error {
	if c == nil {
		return hresult(0x80004003)
	}
	a := append([]uintptr{uintptr(unsafe.Pointer(c))}, args...)
	r, _, _ := syscall.SyscallN(c.vt[i], a...)
	if int32(r) < 0 {
		return hresult(r)
	}
	return nil
}

func (c *com) release() {
	if c != nil {
		_, _, _ = syscall.SyscallN(c.vt[2], uintptr(unsafe.Pointer(c)))
	}
}

// as asks the object for another of its interfaces.
func (c *com) as(iid *syscall.GUID) (*com, error) {
	var out *com
	err := c.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, err
}

// get calls a function whose only argument is where to put an object.
func (c *com) get(i int) (*com, error) {
	var out *com
	err := c.call(i, uintptr(unsafe.Pointer(&out)))
	return out, err
}

func (c *com) number(i int) (int32, error) {
	var out [2]int32 // some write fewer bytes, none more than eight
	err := c.call(i, uintptr(unsafe.Pointer(&out)))
	return out[0], err
}

func (c *com) flag(i int) (bool, error) {
	n, err := c.number(i)
	return n&0xff != 0, err
}

func (c *com) str(i int) (string, error) {
	var h uintptr
	if err := c.call(i, uintptr(unsafe.Pointer(&h))); err != nil {
		return "", err
	}
	return takeString(h), nil
}

// close ends an object that has an end, like a connection, and lets go of it.
func (c *com) close() {
	if c == nil {
		return
	}
	if x, err := c.as(iidClosable); err == nil {
		_ = x.call(6)
		x.release()
	}
	c.release()
}

func guid(s string) *syscall.GUID {
	b, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	if err != nil || len(b) != 16 {
		panic("bad GUID " + s)
	}
	return guidOf(b)
}

func guidOf(b []byte) *syscall.GUID {
	g := &syscall.GUID{Data1: binary.BigEndian.Uint32(b), Data2: binary.BigEndian.Uint16(b[4:]), Data3: binary.BigEndian.Uint16(b[6:])}
	copy(g.Data4[:], b[8:])
	return g
}

// generic works out the name of a handler's type from the types it takes, as
// Windows does: a hash of its description.
func generic(signature string) *syscall.GUID {
	ns, _ := hex.DecodeString("11f47ad57b7342c0abae878b1e16adee")
	h := sha1.Sum(append(ns, signature...))
	h[6] = h[6]&0x0f | 0x50
	h[8] = h[8]&0x3f | 0x80
	return guidOf(h[:16])
}

func typedEventHandler(sender, senderID, args, argsID string) *syscall.GUID {
	return generic(fmt.Sprintf("pinterface({9de1c534-6ae1-11e0-84e1-18a905bcc53f};rc(%s;{%s});rc(%s;{%s}))", sender, senderID, args, argsID))
}

var iidClosable = guid("30d5a829-7fa4-4026-83bb-d75bae4ea99e")

func newString(s string) uintptr {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return 0
	}
	var h uintptr
	_, _, _ = pCreateString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&h)))
	return h
}

func dropString(h uintptr) { _, _, _ = pDeleteString.Call(h) }

func takeString(h uintptr) string {
	if h == 0 {
		return ""
	}
	defer dropString(h)
	var n uint32
	r, _, _ := pStringBuffer.Call(h, uintptr(unsafe.Pointer(&n)))
	if r == 0 || n == 0 {
		return ""
	}
	return syscall.UTF16ToString(unsafe.Slice(*(**uint16)(unsafe.Pointer(&r)), n))
}

var startOnce sync.Once

// start makes the Windows Runtime usable from every thread.
func start() {
	startOnce.Do(func() {
		var cookie uintptr
		_, _, _ = pMTAUsage.Call(uintptr(unsafe.Pointer(&cookie)))
	})
}

var errOld = errors.New("this Windows is too old for that")

// factory gets what a class can do without an object of it.
func factory(class, iid string) (*com, error) {
	start()
	if pActivationFactory.Find() != nil {
		return nil, errOld
	}
	h := newString(class)
	defer dropString(h)
	var out *com
	r, _, _ := pActivationFactory.Call(h, uintptr(unsafe.Pointer(guid(iid))), uintptr(unsafe.Pointer(&out)))
	if int32(r) < 0 {
		return nil, hresult(r)
	}
	return out, nil
}

func activate(class, iid string) (*com, error) {
	start()
	if pActivateInstance.Find() != nil {
		return nil, errOld
	}
	h := newString(class)
	defer dropString(h)
	var out *com
	r, _, _ := pActivateInstance.Call(h, uintptr(unsafe.Pointer(&out)))
	if int32(r) < 0 {
		return nil, hresult(r)
	}
	defer out.release()
	return out.as(guid(iid))
}

var (
	iidAsync = guid("00000036-0000-0000-c000-000000000046")
	errSlow  = errors.New("Bluetooth didn't answer in time")
)

// await waits for something that Windows does in the background. The result is
// an object, or a number for the few that answer with one.
func await(op *com, most time.Duration) (r struct {
	obj *com
	num int32
}, err error) {
	if op == nil {
		return r, hresult(0x80004003)
	}
	defer op.release()
	info, err := op.as(iidAsync)
	if err != nil {
		return r, err
	}
	defer info.release()
	for end := time.Now().Add(most); ; time.Sleep(4 * time.Millisecond) {
		st, err := info.number(7)
		if err != nil {
			return r, err
		}
		if st == 1 {
			break
		}
		if st != 0 {
			if e, err := info.number(8); err == nil && e < 0 {
				return r, hresult(uint32(e))
			}
			return r, errors.New("Bluetooth stopped that")
		}
		if time.Now().After(end) {
			_ = info.call(9)
			return r, errSlow
		}
	}
	var out uintptr
	if err = op.call(8, uintptr(unsafe.Pointer(&out))); err != nil {
		return r, err
	}
	r.num = int32(out)
	r.obj = *(**com)(unsafe.Pointer(&out))
	return r, nil
}

// async calls a function that takes its time, and waits for what it gives.
//
//go:uintptrescapes
func (c *com) async(most time.Duration, i int, args ...uintptr) (*com, error) {
	op, err := c.start(i, args...)
	if err != nil {
		return nil, err
	}
	r, err := await(op, most)
	return r.obj, err
}

// start calls a function that gives back something to wait for.
//
//go:uintptrescapes
func (c *com) start(i int, args ...uintptr) (*com, error) {
	op := new(*com)
	keep.Store(op, true)
	defer keep.Delete(op)
	err := c.call(i, append(append([]uintptr{}, args...), uintptr(unsafe.Pointer(op)))...)
	return *op, err
}

var keep sync.Map // what Windows is writing to right now

// items lists what is in an IVectorView.
func items(v *com) (out []*com) {
	n, err := v.number(7)
	if err != nil {
		return nil
	}
	for i := int32(0); i < n; i++ {
		var x *com
		if v.call(6, uintptr(i), uintptr(unsafe.Pointer(&x))) == nil && x != nil {
			out = append(out, x)
		}
	}
	return out
}

// ---- bytes ----

var iidBytes = guid("905a0fef-bc53-11df-8c49-001e4fc686da")

func newBuffer(b []byte) (*com, error) {
	f, err := factory("Windows.Security.Cryptography.CryptographicBuffer", "320b7e22-3cb0-4cdf-8663-1d28910065eb")
	if err != nil {
		return nil, err
	}
	defer f.release()
	if len(b) == 0 {
		b = []byte{0}
	}
	var out *com
	err = f.call(9, uintptr(len(b)), uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&out)))
	return out, err
}

func readBuffer(buf *com) []byte {
	if buf == nil {
		return nil
	}
	n, err := buf.number(7)
	if err != nil || n <= 0 || n > 1<<20 {
		return nil
	}
	x, err := buf.as(iidBytes)
	if err != nil {
		return nil
	}
	defer x.release()
	var p *byte
	if x.call(3, uintptr(unsafe.Pointer(&p))) != nil || p == nil {
		return nil
	}
	return append([]byte{}, unsafe.Slice(p, n)...)
}

// ---- being called back ----

// handler is an object that Windows calls when something happens.
type handler struct {
	vt   *[4]uintptr
	iid  *syscall.GUID
	refs atomic.Int32
	f    func(args *com)
}

var (
	handlers  sync.Map // the ones Windows still holds
	handlerVT = [4]uintptr{
		syscall.NewCallback(func(h *handler, iid *syscall.GUID, out **handler) uintptr {
			if out == nil {
				return 0x80004003
			}
			if *iid == *iidUnknown || *iid == *iidAgile || *iid == *h.iid {
				h.refs.Add(1)
				*out = h
				return 0
			}
			*out = nil
			return 0x80004002
		}),
		syscall.NewCallback(func(h *handler) uintptr { return uintptr(h.refs.Add(1)) }),
		syscall.NewCallback(func(h *handler) uintptr {
			n := h.refs.Add(-1)
			if n == 0 {
				handlers.Delete(h)
			}
			return uintptr(n)
		}),
		syscall.NewCallback(func(h *handler, sender, args *com) uintptr {
			h.f(args)
			return 0
		}),
	}
	iidUnknown = guid("00000000-0000-0000-c000-000000000046")
	iidAgile   = guid("94ea2b94-e9cc-49e0-c0ff-ee64ca8f5b90")
)

func newHandler(iid *syscall.GUID, f func(args *com)) *handler {
	h := &handler{vt: &handlerVT, iid: iid, f: f}
	h.refs.Store(1)
	handlers.Store(h, true)
	return h
}

func (h *handler) release() {
	if h.refs.Add(-1) == 0 {
		handlers.Delete(h)
	}
}

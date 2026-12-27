// Package iphone talks to an iPhone over Bluetooth, the way a car or a watch
// does, with nothing installed on it: notifications and music over Bluetooth LE
// (Apple's ANCS and AMS), texts and contacts over classic Bluetooth (MAP and PBAP).
package iphone

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"unicode/utf16"
)

// OBEX carries both the texts and the contacts: one request, one answer.

const (
	opConnect    = 0x80
	opDisconnect = 0x81
	opPut        = 0x02
	opPutFinal   = 0x82
	opGetFinal   = 0x83
	opSetPath    = 0x85

	rspContinue = 0x90
	rspOK       = 0xA0

	hdrName      = 0x01
	hdrType      = 0x42
	hdrTarget    = 0x46
	hdrBody      = 0x48
	hdrEndOfBody = 0x49
	hdrWho       = 0x4A
	hdrParams    = 0x4C
	hdrConn      = 0xCB

	maxPacket = 0x4000
)

type header struct {
	id   byte
	data []byte // without its length; four bytes for hdrConn, one for the 0x80 ones
}

func text(id byte, s string) header {
	if s == "" {
		return header{id, nil}
	}
	u := append(utf16.Encode([]rune(s)), 0)
	b := make([]byte, 0, len(u)*2)
	for _, c := range u {
		b = binary.BigEndian.AppendUint16(b, c)
	}
	return header{id, b}
}

func kind(s string) header { return header{hdrType, append([]byte(s), 0)} }

func (h header) text() string {
	u := make([]uint16, 0, len(h.data)/2)
	for i := 0; i+1 < len(h.data); i += 2 {
		if c := binary.BigEndian.Uint16(h.data[i:]); c != 0 {
			u = append(u, c)
		}
	}
	return string(utf16.Decode(u))
}

func (h header) size() int {
	switch h.id >> 6 {
	case 2:
		return 2
	case 3:
		return 5
	}
	return 3 + len(h.data)
}

func appendHeaders(b []byte, hs []header) []byte {
	for _, h := range hs {
		b = append(b, h.id)
		if h.id>>6 < 2 {
			b = binary.BigEndian.AppendUint16(b, uint16(3+len(h.data)))
		}
		b = append(b, h.data...)
	}
	return b
}

var errPacket = errors.New("the phone sent something unreadable")

func parseHeaders(b []byte) ([]header, error) {
	var out []header
	for len(b) > 0 {
		id := b[0]
		n, skip := 0, 1
		switch id >> 6 {
		case 2:
			n = 2
		case 3:
			n = 5
		default:
			if len(b) < 3 {
				return nil, errPacket
			}
			n, skip = int(binary.BigEndian.Uint16(b[1:])), 3
		}
		if n < skip || n > len(b) {
			return nil, errPacket
		}
		out = append(out, header{id, b[skip:n]})
		b = b[n:]
	}
	return out, nil
}

func find(hs []header, id byte) *header {
	for i := range hs {
		if hs[i].id == id {
			return &hs[i]
		}
	}
	return nil
}

func body(hs []header) (b []byte) {
	for _, h := range hs {
		if h.id == hdrBody || h.id == hdrEndOfBody {
			b = append(b, h.data...)
		}
	}
	return b
}

// packet is a request or an answer. extra is what CONNECT and SETPATH put
// between the length and the headers.
func packet(code byte, extra []byte, hs ...header) []byte {
	b := append([]byte{code, 0, 0}, extra...)
	b = appendHeaders(b, hs)
	binary.BigEndian.PutUint16(b[1:], uint16(len(b)))
	return b
}

func readPacket(r io.Reader) (byte, []byte, error) {
	var h [3]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	n := int(binary.BigEndian.Uint16(h[1:]))
	if n < 3 {
		return 0, nil, errPacket
	}
	b := make([]byte, n-3)
	_, err := io.ReadFull(r, b)
	return h[0], b, err
}

// refused is an answer other than yes.
type refused byte

func (r refused) Error() string {
	switch byte(r) {
	case 0xC1, 0xC3:
		return "not allowed on the iPhone"
	case 0xC4:
		return "not found on the iPhone"
	}
	return fmt.Sprintf("the iPhone answered with code %X", byte(r))
}

// obex is a client's connection.
type obex struct {
	rw   io.ReadWriter
	conn *header
	max  int // the largest packet the phone takes
}

func (o *obex) ask(p []byte) (byte, []byte, error) {
	if _, err := o.rw.Write(p); err != nil {
		return 0, nil, err
	}
	return readPacket(o.rw)
}

func (o *obex) connect(target []byte) error {
	extra := []byte{0x10, 0, byte(maxPacket >> 8), byte(maxPacket & 0xff)}
	code, b, err := o.ask(packet(opConnect, extra, header{hdrTarget, target}))
	if err != nil {
		return err
	}
	if code != rspOK {
		return refused(code)
	}
	if len(b) < 4 {
		return errPacket
	}
	o.max = min(max(int(binary.BigEndian.Uint16(b[2:])), 255), maxPacket)
	hs, err := parseHeaders(b[4:])
	if err != nil {
		return err
	}
	if c := find(hs, hdrConn); c != nil {
		o.conn = &header{hdrConn, append([]byte{}, c.data...)}
	}
	return nil
}

func (o *obex) headers(hs ...header) []header {
	if o.conn != nil {
		return append([]header{*o.conn}, hs...)
	}
	return hs
}

// path goes into a folder, or to the top with "".
func (o *obex) path(name string) error {
	code, _, err := o.ask(packet(opSetPath, []byte{0x02, 0}, o.headers(text(hdrName, name))...))
	if err == nil && code != rspOK {
		err = refused(code)
	}
	return err
}

const maxBody = 24 << 20

// get asks for an object and collects all of it.
func (o *obex) get(hs ...header) (b []byte, first []header, err error) {
	req := packet(opGetFinal, nil, o.headers(hs...)...)
	for {
		code, p, err := o.ask(req)
		if err != nil {
			return nil, nil, err
		}
		if code != rspOK && code != rspContinue {
			return nil, nil, refused(code)
		}
		l, err := parseHeaders(p)
		if err != nil {
			return nil, nil, err
		}
		if first == nil {
			first = l
		}
		if b = append(b, body(l)...); len(b) > maxBody {
			return nil, nil, errPacket
		}
		if code == rspOK {
			return b, first, nil
		}
		req = packet(opGetFinal, nil, o.headers()...)
	}
}

// put sends an object, in as many packets as it needs.
func (o *obex) put(data []byte, hs ...header) ([]header, error) {
	hs = o.headers(hs...)
	for {
		room := o.max - 3 - 3
		for _, h := range hs {
			room -= h.size()
		}
		if room < 1 {
			return nil, errPacket
		}
		code, id, n := byte(opPutFinal), byte(hdrEndOfBody), len(data)
		if n > room {
			code, id, n = opPut, hdrBody, room
		}
		got, p, err := o.ask(packet(code, nil, append(hs, header{id, data[:n]})...))
		if err != nil {
			return nil, err
		}
		if code == opPutFinal {
			if got != rspOK {
				return nil, refused(got)
			}
			l, _ := parseHeaders(p)
			return l, nil
		}
		if got != rspContinue {
			return nil, refused(got)
		}
		data, hs = data[n:], o.headers()
	}
}

func (o *obex) bye() { _, _, _ = o.ask(packet(opDisconnect, nil, o.headers()...)) }

// param is one of MAP's and PBAP's application parameters.
func param(tag byte, v ...byte) []byte { return append([]byte{tag, byte(len(v))}, v...) }

func params(p ...[]byte) header {
	h := header{id: hdrParams}
	for _, x := range p {
		h.data = append(h.data, x...)
	}
	return h
}

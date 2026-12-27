// Package bluetooth is Windows' Bluetooth, as an iPhone needs it: Bluetooth LE
// through the Windows Runtime, and classic Bluetooth through Winsock.
package bluetooth

import (
	"encoding/binary"
	"strconv"
	"strings"
)

// The service records with which this computer says what it can do. An iPhone
// shares its texts and contacts only with something that has them.

func element(kind byte, b ...byte) []byte { // a sequence or text, with its length
	return append([]byte{kind, byte(len(b))}, b...)
}

func sequence(l ...[]byte) []byte {
	var b []byte
	for _, x := range l {
		b = append(b, x...)
	}
	return element(0x35, b...)
}

func uuid16(v uint16) []byte   { return []byte{0x19, byte(v >> 8), byte(v)} }
func uint16el(v uint16) []byte { return []byte{0x09, byte(v >> 8), byte(v)} }

type attribute struct {
	id    uint16
	value []byte
}

func record(l ...attribute) []byte {
	var b [][]byte
	for _, a := range l {
		b = append(b, uint16el(a.id), a.value)
	}
	return sequence(b...)
}

// reports is the record of the Message Notification Server (MAP 1.4, 7.1.2):
// where the iPhone reports new texts.
func reports(channel byte) []byte {
	return record(
		attribute{0x0001, sequence(uuid16(0x1133))},
		attribute{0x0004, sequence(sequence(uuid16(0x0100)), sequence(uuid16(0x0003), []byte{0x08, channel}), sequence(uuid16(0x0008)))},
		attribute{0x0005, sequence(uuid16(0x1002))},
		attribute{0x0009, sequence(sequence(uuid16(0x1134), uint16el(0x0102)))},
		attribute{0x0100, element(0x25, []byte("MAP MNS")...)},
		attribute{0x0317, []byte{0x0A, 0, 0, 0, 0x7F}},
	)
}

// reader is the record of a Phone Book Client (PBAP 1.2, 7.1.1).
func reader() []byte {
	return record(
		attribute{0x0001, sequence(uuid16(0x112E))},
		attribute{0x0005, sequence(uuid16(0x1002))},
		attribute{0x0009, sequence(sequence(uuid16(0x1130), uint16el(0x0102)))},
		attribute{0x0100, element(0x25, []byte("Phonebook Access PCE")...)},
	)
}

// addressOf finds the phone's address at the end of what Windows calls it:
// "BluetoothLE#BluetoothLE00:1a:7d:da:71:13-a4:83:e7:11:22:33".
func addressOf(id string) uint64 {
	if len(id) < 17 {
		return 0
	}
	v, err := strconv.ParseUint(strings.ReplaceAll(id[len(id)-17:], ":", ""), 16, 64)
	if err != nil {
		return 0
	}
	return v
}

// sockaddr is a SOCKADDR_BTH, which is packed: 2 + 8 + 16 + 4 bytes.
func sockaddr(addr uint64, service uint16, port uint32) []byte {
	b := binary.LittleEndian.AppendUint16(nil, 32)
	b = binary.LittleEndian.AppendUint64(b, addr)
	if service != 0 { // xxxxxxxx-0000-1000-8000-00805F9B34FB
		b = binary.LittleEndian.AppendUint32(b, uint32(service))
		b = append(b, 0, 0, 0, 0x10, 0x80, 0, 0, 0x80, 0x5F, 0x9B, 0x34, 0xFB)
	} else {
		b = append(b, make([]byte, 16)...)
	}
	return binary.LittleEndian.AppendUint32(b, port)
}

package iphone

import (
	"bytes"
	"encoding/binary"
	"strconv"
	"strings"
	"time"
)

// Notifications (Apple Notification Center Service) and music (Apple Media
// Service). The iPhone offers both to anything it is paired with and allowed
// to share notifications with, like a watch.

const (
	ancsService = "7905F431-B5CE-4E99-A40F-4B1E122D00D0"
	ancsSource  = "9FBF120D-6301-42D9-8C58-25E699A21DBD" // what appears and goes away
	ancsControl = "69D1D8F3-45E1-49A8-9821-9BBDFDAAD9D9" // questions about it
	ancsData    = "22EAC6E9-24D6-4BB5-BE44-B36ACE7C7BFB" // the answers

	amsService = "89D3502B-0F36-433A-8EF4-C502AD55F8DC"
	amsRemote  = "9B3C81D8-57B1-4A8A-B8DF-0E56F7CA51C2"
	amsUpdate  = "2F7CABCE-808D-411F-9A0C-BB92BA96C102"
	amsWhole   = "C6B2F38C-23AB-46D8-A6AB-A3A870BBD5D7"

	batteryService = "0000180F-0000-1000-8000-00805F9B34FB"
	batteryLevel   = "00002A19-0000-1000-8000-00805F9B34FB"
)

// What a notification is about, in the iPhone's numbering.
const (
	CategoryOther        = 0
	CategoryIncomingCall = 1
	CategoryMissedCall   = 2
	CategorySocial       = 4
)

// Note is a notification on the iPhone.
type Note struct {
	UID      uint32
	App      string // com.apple.MobileSMS
	AppName  string
	Title    string
	Subtitle string
	Text     string
	Date     time.Time
	Category byte
	Silent   bool
	Old      bool   // it was there before this computer connected
	Yes, No  string // what its two buttons say, if it has them
}

const (
	flagSilent = 1 << 0
	flagOld    = 1 << 2
	flagYes    = 1 << 3
	flagNo     = 1 << 4
)

type sourceEvent struct {
	what, flags, category byte // 0 added, 1 changed, 2 gone
	uid                   uint32
}

func parseSource(b []byte) (e sourceEvent, ok bool) {
	if len(b) < 8 || b[0] > 2 {
		return e, false
	}
	return sourceEvent{b[0], b[1], b[2], binary.LittleEndian.Uint32(b[4:])}, true
}

const (
	attrApp = iota
	attrTitle
	attrSubtitle
	attrText
	attrSize
	attrDate
	attrYes
	attrNo
)

// askAbout asks for everything worth showing about a notification. Only the
// title, subtitle and message come with a longest length.
func askAbout(e sourceEvent) (req []byte, attrs []byte) {
	req = binary.LittleEndian.AppendUint32([]byte{0}, e.uid)
	req = append(req, attrApp, attrTitle, 200, 0, attrSubtitle, 200, 0, attrText, 0x00, 0x08, attrDate)
	attrs = []byte{attrApp, attrTitle, attrSubtitle, attrText, attrDate}
	if e.flags&flagYes != 0 {
		req, attrs = append(req, attrYes), append(attrs, attrYes)
	}
	if e.flags&flagNo != 0 {
		req, attrs = append(req, attrNo), append(attrs, attrNo)
	}
	return req, attrs
}

func askAppName(app string) []byte { return append(append([]byte{1}, app...), 0, 0) }

func doAction(uid uint32, yes bool) []byte {
	b := binary.LittleEndian.AppendUint32([]byte{2}, uid)
	if yes {
		return append(b, 0)
	}
	return append(b, 1)
}

// answer collects what the phone sends back in pieces. The pieces don't say how
// many there are; the answer is whole once every attribute asked for is there.
type answer struct {
	head []byte // what it has to begin with
	want int
	buf  []byte
}

func (a *answer) add(b []byte) (map[byte]string, bool) {
	a.buf = append(a.buf, b...)
	n := min(len(a.buf), len(a.head))
	if !bytes.Equal(a.buf[:n], a.head[:n]) { // left over from something else
		a.buf = nil
		return nil, false
	}
	if len(a.buf) < len(a.head) {
		return nil, false
	}
	p, got := a.buf[len(a.head):], map[byte]string{}
	for i := 0; i < a.want; i++ {
		if len(p) < 3 {
			return nil, false
		}
		n := int(binary.LittleEndian.Uint16(p[1:]))
		if len(p) < 3+n {
			return nil, false
		}
		got[p[0]] = strings.ToValidUTF8(string(p[3:3+n]), "")
		p = p[3+n:]
	}
	return got, true
}

func (e sourceEvent) note(got map[byte]string) Note {
	n := Note{UID: e.uid, App: got[attrApp], Title: got[attrTitle], Subtitle: got[attrSubtitle], Text: got[attrText], Category: e.category,
		Silent: e.flags&flagSilent != 0, Old: e.flags&flagOld != 0, Yes: got[attrYes], No: got[attrNo]}
	if t, err := time.ParseInLocation("20060102T150405", got[attrDate], time.Local); err == nil {
		n.Date = t
	} else {
		n.Date = time.Now()
	}
	return n
}

// Media is what is playing.
type Media struct {
	App, Title, Artist, Album string
	Playing                   bool
	Pos, Dur                  time.Duration
	At                        time.Time // when Pos was right
}

const (
	amsPlayer = 0
	amsTrack  = 2
)

// update takes one change from the phone and says whether it needs the whole
// value read, because it was cut short.
func (m *Media) update(b []byte) (whole []byte) {
	if len(b) < 3 {
		return nil
	}
	if b[2]&1 != 0 {
		whole = []byte{b[0], b[1]}
	}
	m.set(b[0], b[1], strings.ToValidUTF8(string(b[3:]), ""))
	return whole
}

func (m *Media) set(entity, attr byte, v string) {
	secs := func(s string) time.Duration {
		f, _ := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
		return time.Duration(f * float64(time.Second))
	}
	switch [2]byte{entity, attr} {
	case [2]byte{amsPlayer, 0}:
		m.App = v
	case [2]byte{amsPlayer, 1}: // "state,speed,seconds"
		p := strings.Split(v, ",")
		m.Playing = p[0] == "1"
		if len(p) >= 3 {
			m.Pos, m.At = secs(p[2]), time.Now()
		}
	case [2]byte{amsTrack, 0}:
		m.Artist = v
	case [2]byte{amsTrack, 1}:
		m.Album = v
	case [2]byte{amsTrack, 2}:
		if v != m.Title {
			m.Pos, m.At = 0, time.Now()
		}
		m.Title = v
	case [2]byte{amsTrack, 3}:
		m.Dur = secs(v)
	}
}

// What the media buttons are called in AMS.
var mediaCommands = map[string]byte{"play": 0, "pause": 1, "toggle": 2, "next": 3, "prev": 4, "louder": 5, "quieter": 6}

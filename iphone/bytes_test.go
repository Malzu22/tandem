package iphone

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

// phone answers with fixed packets and keeps what it was sent.
type script struct {
	answers bytes.Buffer
	sent    []string
}

func (s *script) Write(b []byte) (int, error) {
	s.sent = append(s.sent, hex.EncodeToString(b))
	return len(b), nil
}
func (s *script) Read(b []byte) (int, error) { return s.answers.Read(b) }

func (s *script) say(h string) {
	b, err := hex.DecodeString(strings.ReplaceAll(h, " ", ""))
	if err != nil {
		panic(err)
	}
	s.answers.Write(b)
}

// The bytes on the wire, worked out by hand from the Bluetooth documents.
func TestOBEXBytes(t *testing.T) {
	s := &script{}
	s.say("a0 001f 10 00 0400 cb00000009 4a 0013 bb582b40420c11dbb0de0800200c9a66") // connected
	s.say("a0 0003")
	s.say("a0 0003")
	s.say("a0 0003")
	m, err := openMAP(s)
	if err != nil {
		t.Fatal(err)
	}
	s.say("a0 0003")
	if err := m.watch(); err != nil {
		t.Fatal(err)
	}
	s.say("90 0008 48 0005 3c4d") // "<M", and more to come
	s.say("a0 0007 49 0004 3e")   // ">"
	if _, err := m.list("inbox", 40); err != nil {
		t.Log(err)
	}
	want := []string{
		"80 001a 10 00 4000 46 0013 bb582b40420c11dbb0de0800200c9a66",
		"85 000d 02 00 cb00000009 01 0003",
		"85 001d 02 00 cb00000009 01 0013 00740065006c00650063006f006d0000",
		"85 0015 02 00 cb00000009 01 000b 006d007300670000",
		"82 0037 cb00000009 42 0025 " + hex.EncodeToString([]byte("x-bt/MAP-NotificationRegistration")) + "00 4c 0006 0e0101 49 0004 30",
		"83 003d cb00000009 01 000f 0069006e0062006f00780000 42 0018 " + hex.EncodeToString([]byte("x-bt/MAP-msg-listing")) + "00 4c 000e 01020028 02020000 1301ff",
		"83 0008 cb00000009",
	}
	for i, w := range want {
		if w = strings.ReplaceAll(w, " ", ""); i >= len(s.sent) || s.sent[i] != w {
			t.Errorf("packet %d\n got %s\nwant %s", i, s.sent[min(i, len(s.sent)-1)], w)
		}
	}
}

func TestANCSBytes(t *testing.T) {
	e, ok := parseSource([]byte{0, 0x18, 1, 1, 5, 0, 0, 0})
	if !ok || e.uid != 5 || e.category != CategoryIncomingCall {
		t.Fatalf("%+v", e)
	}
	q, attrs := askAbout(e)
	if got, want := hex.EncodeToString(q), "0005000000"+"00"+"01c800"+"02c800"+"030008"+"05"+"06"+"07"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got := hex.EncodeToString(askAppName("com.x")); got != "01636f6d2e780000" {
		t.Error(got)
	}
	if got := hex.EncodeToString(doAction(0x01020304, false)); got != "020403020101" {
		t.Error(got)
	}
	// An answer in pieces of any size, after something left over from before.
	full := append([]byte{}, q[:5]...)
	for _, id := range attrs {
		v := strings.Repeat(string('a'+rune(id)), int(id)*7)
		full = append(full, id, byte(len(v)), 0)
		full = append(full, v...)
	}
	for size := 1; size < 60; size++ {
		a := answer{head: q[:5], want: len(attrs)}
		if _, ok := a.add([]byte{1, 'c', 'o', 'm'}); ok {
			t.Fatal("took something else for an answer")
		}
		for p := full; ; p = p[size:] {
			if len(p) == 0 {
				t.Fatalf("size %d: never whole", size)
			}
			if got, ok := a.add(p[:min(size, len(p))]); ok {
				if len(p) > size || got[attrText] != strings.Repeat("d", 21) || got[attrNo] != strings.Repeat("h", 49) {
					t.Fatalf("size %d: %v", size, got)
				}
				break
			} else if len(p) <= size {
				t.Fatalf("size %d: not whole at the end", size)
			}
		}
	}
}

func TestReading(t *testing.T) {
	for in, want := range map[string]string{"+1 (210) 555-0142": "2105550142", "210.555.0142": "2105550142", "Jane@Example.com": "jane@example.com", "72645": "72645", "AMAZON": "amazon"} {
		if got := address(in); got != want {
			t.Errorf("address(%q) = %q", in, got)
		}
	}
	m := parseBMessage("BEGIN:BMSG\r\nVERSION:1.0\r\nSTATUS:UNREAD\r\nTYPE:MMS\r\nFOLDER:telecom/msg/INBOX\r\nBEGIN:VCARD\r\nVERSION:3.0\r\nFN:Ali\\, Jr\r\nN:Ali;Jr\r\nTEL:+964770000\r\nEND:VCARD\r\nBEGIN:BENV\r\nBEGIN:VCARD\r\nVERSION:3.0\r\nTEL:1\r\nEND:VCARD\r\nBEGIN:BBODY\r\nCHARSET:UTF-8\r\nLENGTH:30\r\nBEGIN:MSG\r\nمرحبا\r\nEND:MSG\r\nEND:BBODY\r\nEND:BENV\r\nEND:BMSG\r\n")
	if m.Text != "مرحبا" || m.Name != "Ali, Jr" || m.From != "+964770000" || len(m.To) != 1 || m.Read {
		t.Errorf("%+v", m)
	}
	l, err := parseListing([]byte("<MAP-msg-listing version=\"1.0\"><msg handle='1' subject='a\x00b &gt; &#x1F600;' datetime='20261226T194400-0600' sender_addressing='x'/><msg handle='2' subject='oops"))
	if err != nil || len(l) != 1 || l[0].Subject != "ab > 😀" || l[0].Date.Unix() != 1798335840 {
		t.Errorf("%+v %v", l, err)
	}
}

// A link that stops answering is given up and made again.
func TestSilence(t *testing.T) {
	old := probeAfter
	probeAfter = time.Second
	defer func() { probeAfter = old }()
	g := &deaf{}
	l := &Link{radio: g, stop: make(chan struct{}), kick: make(chan struct{}, 1), redo: make(chan struct{}, 2), ev: Events{Status: func(Status) {}, Cleared: func() {}, Media: func(*Media) {}}}
	done := make(chan error, 1)
	go func() { done <- l.notes() }()
	select {
	case err := <-done:
		if err != errLost {
			t.Error(err)
		}
	case <-time.After(20 * time.Second):
		t.Error("never noticed")
	}
}

type deaf struct{ Radio }

func (d *deaf) Invite(bool)                               {}
func (d *deaf) Open(Found) (GATT, error)                  { return d, nil }
func (d *deaf) Listen(string, string, func([]byte)) error { return nil }
func (d *deaf) Write(string, string, []byte) error        { return nil }
func (d *deaf) Read(string, string) ([]byte, error)       { return nil, ErrNoService }
func (d *deaf) Alive() bool                               { return true }
func (d *deaf) Close()                                    {}

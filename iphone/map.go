package iphone

import (
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Texts, over the Message Access Profile: what a car uses to read them out and
// answer them. The iPhone sends the answer itself, as an iMessage or as a text.

var (
	targetMAS = []byte{0xbb, 0x58, 0x2b, 0x40, 0x42, 0x0c, 0x11, 0xdb, 0xb0, 0xde, 0x08, 0x00, 0x20, 0x0c, 0x9a, 0x66}
	targetMNS = []byte{0xbb, 0x58, 0x2b, 0x41, 0x42, 0x0c, 0x11, 0xdb, 0xb0, 0xde, 0x08, 0x00, 0x20, 0x0c, 0x9a, 0x66}
)

// listed is a message in one of the phone's folders.
type listed struct {
	Handle  string
	Subject string // how the text begins
	Date    time.Time
	Name    string // of whoever wrote it
	From    string // number or address
	To      string
	ToName  string
	Read    bool
	Type    string
	Size    int
}

type mapClient struct{ o *obex }

func openMAP(rw io.ReadWriter) (*mapClient, error) {
	c := &mapClient{&obex{rw: rw}}
	if err := c.o.connect(targetMAS); err != nil {
		return nil, err
	}
	for _, f := range []string{"", "telecom", "msg"} {
		if err := c.o.path(f); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// watch asks the phone to say when something changes.
func (c *mapClient) watch() error {
	_, err := c.o.put([]byte("0"), kind("x-bt/MAP-NotificationRegistration"), params(param(0x0E, 1)))
	return err
}

func (c *mapClient) list(folder string, most int) ([]listed, error) {
	b, _, err := c.o.get(text(hdrName, folder), kind("x-bt/MAP-msg-listing"), params(
		param(0x01, byte(most>>8), byte(most)), // how many
		param(0x02, 0, 0),                      // from the newest
		param(0x13, 255),                       // as much of the text as fits
	))
	if err != nil {
		return nil, err
	}
	return parseListing(b)
}

func (c *mapClient) message(handle string) (bMessage, error) {
	b, _, err := c.o.get(text(hdrName, handle), kind("x-bt/message"), params(param(0x0A, 0), param(0x14, 1)))
	if err != nil {
		return bMessage{}, err
	}
	return parseBMessage(string(b)), nil
}

// send has the phone send a text. It answers when the phone has taken it.
func (c *mapClient) send(to, words string) (string, error) {
	hs, err := c.o.put([]byte(writeBMessage(to, words)), text(hdrName, "outbox"), kind("x-bt/message"), params(param(0x14, 1)))
	if err != nil {
		return "", err
	}
	if h := find(hs, hdrName); h != nil {
		return h.text(), nil
	}
	return "", nil
}

func parseListing(b []byte) ([]listed, error) {
	var out []listed
	d := xml.NewDecoder(strings.NewReader(cleanXML(b)))
	d.Strict = false
	for {
		t, err := d.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			if len(out) > 0 { // the rest is damaged, these are fine
				return out, nil
			}
			return nil, err
		}
		s, ok := t.(xml.StartElement)
		if !ok || s.Name.Local != "msg" {
			continue
		}
		var m listed
		for _, a := range s.Attr {
			switch a.Name.Local {
			case "handle":
				m.Handle = a.Value
			case "subject":
				m.Subject = a.Value
			case "datetime":
				m.Date = parseTime(a.Value)
			case "sender_name":
				m.Name = a.Value
			case "sender_addressing":
				m.From = a.Value
			case "recipient_addressing":
				m.To = a.Value
			case "recipient_name":
				m.ToName = a.Value
			case "read":
				m.Read = a.Value == "yes"
			case "type":
				m.Type = a.Value
			case "size":
				m.Size, _ = strconv.Atoi(a.Value)
			}
		}
		if m.Handle != "" {
			out = append(out, m)
		}
	}
}

// cleanXML drops what XML can't hold, which a text can.
func cleanXML(b []byte) string {
	return strings.Map(func(r rune) rune {
		if r == utf8.RuneError || r < 32 && r != '\t' && r != '\n' && r != '\r' || r == 0xFFFE || r == 0xFFFF {
			return -1
		}
		return r
	}, string(b))
}

// parseTime reads the phone's local time, with or without how far it is from UTC.
func parseTime(s string) time.Time {
	for _, f := range []string{"20060102T150405-0700", "20060102T150405Z0700"} {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	if t, err := time.ParseInLocation("20060102T150405", s, time.Local); err == nil {
		return t
	}
	return time.Time{}
}

// bMessage is a text in its envelope.
type bMessage struct {
	Name, From string
	To         []string
	Text       string
	Read       bool
}

func parseBMessage(s string) (m bMessage) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	head := s
	if i := strings.Index(s, "BEGIN:MSG\n"); i >= 0 {
		head = s[:i]
		t := s[i+len("BEGIN:MSG\n"):]
		if j := strings.LastIndex(t, "\nEND:MSG"); j >= 0 {
			t = t[:j]
		} else if strings.HasPrefix(t, "END:MSG") {
			t = ""
		}
		m.Text = strings.TrimRight(t, "\n")
	}
	inBody := false
	for _, l := range strings.Split(head, "\n") {
		k, v, _ := strings.Cut(l, ":")
		k, _, _ = strings.Cut(strings.ToUpper(k), ";")
		switch {
		case k == "STATUS":
			m.Read = v == "READ"
		case k == "BEGIN" && v == "BENV":
			inBody = true
		case (k == "TEL" || k == "EMAIL") && v != "":
			if inBody {
				m.To = append(m.To, v)
			} else if m.From == "" {
				m.From = v
			}
		case k == "FN" && !inBody && v != "":
			m.Name = unescape(v)
		case k == "N" && !inBody && m.Name == "":
			m.Name = structured(v)
		}
	}
	return m
}

// structured turns a vCard's "Last;First;..." around.
func structured(v string) string {
	p := splitEscaped(v)
	for len(p) < 5 {
		p = append(p, "")
	}
	var l []string
	for _, x := range []string{p[3], p[1], p[2], p[0], p[4]} {
		if x = strings.TrimSpace(x); x != "" {
			l = append(l, x)
		}
	}
	return strings.Join(l, " ")
}

func splitEscaped(v string) (out []string) {
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		switch {
		case v[i] == '\\' && i+1 < len(v):
			b.WriteString(v[i : i+2])
			i++
		case v[i] == ';':
			out = append(out, unescape(b.String()))
			b.Reset()
		default:
			b.WriteByte(v[i])
		}
	}
	return append(out, unescape(b.String()))
}

func unescape(v string) string {
	return strings.NewReplacer(`\\`, `\`, `\,`, `,`, `\;`, `;`, `\:`, `:`, `\n`, "\n", `\N`, "\n").Replace(v)
}

// writeBMessage puts a text in its envelope. LENGTH counts everything from
// BEGIN:MSG to the end of END:MSG, and lines end with CR LF.
func writeBMessage(to, words string) string {
	words = strings.ReplaceAll(strings.ReplaceAll(words, "\r\n", "\n"), "\r", "\n")
	// A line that says END:MSG would end the envelope early.
	words = strings.ReplaceAll(words, "END:MSG", "END\u200b:MSG")
	msg := "BEGIN:MSG\r\n" + strings.ReplaceAll(words, "\n", "\r\n") + "\r\nEND:MSG\r\n"
	to = strings.Map(func(r rune) rune {
		if r < 33 || r == ';' {
			return -1
		}
		return r
	}, to)
	return "BEGIN:BMSG\r\nVERSION:1.0\r\nSTATUS:READ\r\nTYPE:SMS_GSM\r\nFOLDER:telecom/msg/outbox\r\n" +
		"BEGIN:BENV\r\nBEGIN:VCARD\r\nVERSION:2.1\r\nN:\r\nTEL:" + to + "\r\nEND:VCARD\r\n" +
		fmt.Sprintf("BEGIN:BBODY\r\nCHARSET:UTF-8\r\nLENGTH:%d\r\n", len(msg)) + msg +
		"END:BBODY\r\nEND:BENV\r\nEND:BMSG\r\n"
}

// event is a change that the phone reports.
type event struct{ Type, Handle, Folder string }

func parseEvents(b []byte) (out []event) {
	d := xml.NewDecoder(strings.NewReader(cleanXML(b)))
	d.Strict = false
	for {
		t, err := d.Token()
		if err != nil {
			return out
		}
		if s, ok := t.(xml.StartElement); ok && s.Name.Local == "event" {
			var e event
			for _, a := range s.Attr {
				switch a.Name.Local {
				case "type":
					e.Type = a.Value
				case "handle":
					e.Handle = a.Value
				case "folder":
					e.Folder = a.Value
				}
			}
			out = append(out, e)
		}
	}
}

// serveEvents is this computer's half: the phone connects and reports changes.
func serveEvents(c io.ReadWriter, told func(event)) error {
	var data []byte
	for {
		code, p, err := readPacket(c)
		if err != nil {
			return err
		}
		var answer []byte
		switch code {
		case opConnect:
			answer = packet(rspOK, []byte{0x10, 0, byte(maxPacket >> 8), byte(maxPacket & 0xff)}, header{hdrConn, []byte{0, 0, 0, 1}}, header{hdrWho, targetMNS})
		case opPut, opPutFinal:
			hs, err := parseHeaders(p)
			if err != nil {
				return err
			}
			if data = append(data, body(hs)...); len(data) > 1<<20 {
				return errPacket
			}
			if code == opPut {
				answer = packet(rspContinue, nil)
				break
			}
			for _, e := range parseEvents(data) {
				told(e)
			}
			data = nil
			answer = packet(rspOK, nil)
		case opDisconnect:
			_, err := c.Write(packet(rspOK, nil))
			return err
		default:
			answer = packet(rspOK, nil)
		}
		if _, err := c.Write(answer); err != nil {
			return err
		}
	}
}

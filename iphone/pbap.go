package iphone

import (
	"encoding/base64"
	"io"
	"mime/quotedprintable"
	"strings"
)

// Contacts, over the Phone Book Access Profile.

var targetPBAP = []byte{0x79, 0x61, 0x35, 0xf0, 0xf0, 0xc5, 0x11, 0xd8, 0x09, 0x66, 0x08, 0x00, 0x20, 0x0c, 0x9a, 0x66}

// Contact is a number or address in the phone's contacts.
type Contact struct {
	Name   string `json:"name"`
	Number string `json:"number"`
	Type   string `json:"type"`
}

func readContacts(rw io.ReadWriter) ([]Contact, error) {
	o := &obex{rw: rw}
	if err := o.connect(targetPBAP); err != nil {
		return nil, err
	}
	defer o.bye()
	b, _, err := o.get(text(hdrName, "telecom/pb.vcf"), kind("x-bt/phonebook"), params(
		param(0x06, 0, 0, 0, 0, 0, 0, 1, 0x87), // version, name, number and email
		param(0x07, 1),                         // vCard 3.0
		param(0x04, 0xff, 0xff),                // all of them
		param(0x05, 0, 0),
	))
	if err != nil {
		return nil, err
	}
	return parseCards(string(b)), nil
}

func parseCards(s string) (out []Contact) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\n ", ""), "\n\t", "") // long lines are folded
	seen := map[string]bool{}
	var name string
	var nums []Contact
	for _, l := range strings.Split(s, "\n") {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		p := strings.Split(strings.ToUpper(k), ";")
		if i := strings.LastIndexByte(p[0], '.'); i >= 0 { // "item1.TEL"
			p[0] = p[0][i+1:]
		}
		v = decoded(v, p[1:])
		switch p[0] {
		case "BEGIN":
			name, nums = "", nil
		case "FN":
			if v != "" {
				name = unescape(v)
			}
		case "N":
			if name == "" {
				name = structured(v)
			}
		case "TEL", "EMAIL":
			if v = strings.TrimSpace(v); v != "" {
				nums = append(nums, Contact{Number: v, Type: label(p[0], p[1:])})
			}
		case "END":
			for _, c := range nums {
				if c.Name = name; name == "" {
					continue
				}
				if key := name + "|" + address(c.Number); !seen[key] {
					seen[key] = true
					out = append(out, c)
				}
			}
			name, nums = "", nil
		}
	}
	return out
}

func decoded(v string, p []string) string {
	for _, x := range p {
		switch {
		case strings.HasSuffix(x, "QUOTED-PRINTABLE"):
			if b, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(v))); err == nil {
				return string(b)
			}
		case x == "ENCODING=B", x == "ENCODING=BASE64":
			if b, err := base64.StdEncoding.DecodeString(v); err == nil {
				return string(b)
			}
		}
	}
	return v
}

func label(kind string, p []string) string {
	s := strings.Join(p, ",")
	switch {
	case kind == "EMAIL":
		return "Email"
	case strings.Contains(s, "CELL"):
		return "Mobile"
	case strings.Contains(s, "WORK"):
		return "Work"
	case strings.Contains(s, "HOME"):
		return "Home"
	}
	return "Phone"
}

// address is what two ways of writing the same number have in common.
func address(s string) string {
	if strings.Contains(s, "@") {
		return strings.ToLower(strings.TrimSpace(s))
	}
	d := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	if len(d) > 10 {
		d = d[len(d)-10:]
	}
	if d == "" {
		return strings.ToLower(strings.TrimSpace(s))
	}
	return d
}

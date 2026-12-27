package desktop

import (
	"bytes"
	"testing"
)

func TestSeal(t *testing.T) {
	s, msg := &Shell{}, []byte("Dinner at 7? 🚗")
	b, err := s.Seal(msg)
	if err != nil || bytes.Contains(b, []byte("Dinner")) {
		t.Fatal(b, err)
	}
	if got, err := s.Unseal(b); err != nil || !bytes.Equal(got, msg) {
		t.Fatal(got, err)
	}
	if _, err := s.Unseal([]byte("not sealed")); err == nil {
		t.Error("opened something that wasn't sealed")
	}
}

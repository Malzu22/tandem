package engine

import (
	"encoding/json"
	"time"
)

// Video frames start with one byte of flags and 8 bytes of time in
// microseconds. Flag 1 marks setup data, flag 2 a complete picture.
const (
	videoConfig = 1
	videoKey    = 2
)

// videoView is one open "phone screen" view on the computer.
type videoView struct {
	ch   chan []byte
	need bool // waiting for a complete picture
}

func (s *session) runVideo(f *Frames) {
	defer func() {
		s.vmu.Lock()
		s.config = nil
		s.vmu.Unlock()
	}()
	for {
		_ = f.Conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		k, b, err := f.Read()
		if err != nil {
			return
		}
		if k != FrameVideo || len(b) < 9 {
			continue
		}
		s.vmu.Lock()
		if b[0]&videoConfig != 0 {
			s.config = b
		}
		askKey := false
		for v := range s.viewers {
			if b[0]&videoConfig == 0 && v.need && b[0]&videoKey == 0 {
				continue
			}
			select {
			case v.ch <- b:
				if b[0]&videoKey != 0 {
					v.need = false
				}
			default: // the window can't keep up: skip ahead to the next full picture
				v.need, askKey = true, true
			}
		}
		n := len(s.viewers)
		s.vmu.Unlock()
		if askKey {
			_ = s.notify("mirror.key", nil)
		}
		if n == 0 && b[0]&videoKey != 0 {
			s.stopSoon()
		}
	}
}

func (s *session) watch() *videoView {
	v := &videoView{ch: make(chan []byte, 90), need: true}
	s.vmu.Lock()
	if s.stop != nil {
		s.stop.Stop()
		s.stop = nil
	}
	if s.config != nil {
		v.ch <- s.config
	}
	s.viewers[v] = true
	s.vmu.Unlock()
	_ = s.notify("mirror.key", nil)
	return v
}

// waiting reports whether a view still has no complete picture to start from.
func (s *session) waiting(v *videoView) bool {
	s.vmu.Lock()
	defer s.vmu.Unlock()
	return v.need
}

func (s *session) unwatch(v *videoView) {
	s.vmu.Lock()
	delete(s.viewers, v)
	s.vmu.Unlock()
	s.stopSoon()
}

// stopSoon ends screen sharing when nobody has watched for a while. The phone
// asks its owner again each time sharing starts, so a quick look at another
// page shouldn't end it.
func (s *session) stopSoon() {
	s.vmu.Lock()
	defer s.vmu.Unlock()
	if len(s.viewers) > 0 || s.stop != nil {
		return
	}
	s.stop = time.AfterFunc(3*time.Minute, func() {
		s.vmu.Lock()
		s.stop = nil
		n := len(s.viewers)
		s.vmu.Unlock()
		if n == 0 {
			_ = s.notify("mirror.stop", nil)
		}
	})
}

func (s *session) input(p json.RawMessage) { _ = s.f.WriteJSON(Msg{T: "input", P: p}) }

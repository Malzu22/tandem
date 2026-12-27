package engine

import (
	"encoding/json"
	"sync"
	"time"
)

// Video frames start with one byte of flags and 8 bytes of time in
// microseconds. Flag 1 marks setup data, flag 2 a complete picture.
const (
	videoConfig = 1
	videoKey    = 2
)

// stream is a live picture from the phone: its screen or its camera.
type stream struct {
	s       *session
	name    string        // "mirror" or "cam", as the phone knows it
	linger  time.Duration // how long it goes on when nobody is watching
	mu      sync.Mutex
	viewers map[*videoView]bool
	config  []byte // the last setup data
	stop    *time.Timer
}

func newStream(s *session, name string, linger time.Duration) *stream {
	return &stream{s: s, name: name, linger: linger, viewers: map[*videoView]bool{}}
}

// videoView is one open window on a live picture.
type videoView struct {
	ch   chan []byte
	need bool // waiting for a complete picture
}

func (v *stream) run(f *Frames) {
	defer func() {
		v.mu.Lock()
		v.config = nil
		v.mu.Unlock()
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
		v.mu.Lock()
		if b[0]&videoConfig != 0 {
			v.config = b
		}
		askKey := false
		for w := range v.viewers {
			if b[0]&videoConfig == 0 && w.need && b[0]&videoKey == 0 {
				continue
			}
			select {
			case w.ch <- b:
				if b[0]&videoKey != 0 {
					w.need = false
				}
			default: // the window can't keep up: skip ahead to the next full picture
				w.need, askKey = true, true
			}
		}
		n := len(v.viewers)
		v.mu.Unlock()
		if askKey {
			_ = v.s.notify(v.name+".key", nil)
		}
		if n == 0 && b[0]&videoKey != 0 {
			v.stopSoon()
		}
	}
}

func (v *stream) watch() *videoView {
	w := &videoView{ch: make(chan []byte, 90), need: true}
	v.mu.Lock()
	if v.stop != nil {
		v.stop.Stop()
		v.stop = nil
	}
	if v.config != nil {
		w.ch <- v.config
	}
	v.viewers[w] = true
	v.mu.Unlock()
	_ = v.s.notify(v.name+".key", nil)
	return w
}

// waiting reports whether a window still has no complete picture to start from.
func (v *stream) waiting(w *videoView) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return w.need
}

// lost is called when a window can't go on from the last picture: it fell behind
// or its decoder stopped. It then gets nothing until the next complete picture.
func (v *stream) lost(w *videoView) {
	v.mu.Lock()
	w.need = true
	v.mu.Unlock()
	_ = v.s.notify(v.name+".key", nil)
}

func (v *stream) unwatch(w *videoView) {
	v.mu.Lock()
	delete(v.viewers, w)
	v.mu.Unlock()
	v.stopSoon()
}

// stopSoon ends the live picture when nobody has watched for a while. For the
// screen that is minutes: the phone asks its owner again each time sharing
// starts, so a quick look at another page shouldn't end it. A camera goes off
// almost at once.
func (v *stream) stopSoon() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.viewers) > 0 || v.stop != nil {
		return
	}
	v.stop = time.AfterFunc(v.linger, func() {
		v.mu.Lock()
		v.stop = nil
		n := len(v.viewers)
		v.mu.Unlock()
		if n == 0 {
			_ = v.s.notify(v.name+".stop", nil)
		}
	})
}

func (s *session) input(p json.RawMessage) { _ = s.f.WriteJSON(Msg{T: "input", P: p}) }

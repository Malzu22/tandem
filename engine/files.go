package engine

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// TransferInfo describes one file on its way, or done.
type TransferInfo struct {
	ID     string    `json:"id"`
	Device string    `json:"device"`
	Dir    string    `json:"dir"` // "in": to this computer, "out": to the phone
	Name   string    `json:"name"`
	Size   int64     `json:"size"`
	Done   int64     `json:"done"`
	State  string    `json:"state"` // waiting, active, done, failed, cancelled
	Error  string    `json:"error,omitempty"`
	Path   string    `json:"path,omitempty"`
	At     time.Time `json:"at"`
}

// Transfer is a file on its way.
type Transfer struct {
	TransferInfo
	mu     sync.Mutex
	done   atomic.Int64 // bytes so far
	conn   chan *Frames
	cancel chan struct{}
	once   sync.Once
}

func (t *Transfer) snapshot() TransferInfo {
	t.mu.Lock()
	defer t.mu.Unlock()
	i := t.TransferInfo
	i.Done = t.done.Load()
	return i
}

func (e *Engine) newTransfer(dev, dir, name string, size int64) *Transfer {
	t := &Transfer{
		TransferInfo: TransferInfo{ID: randomID(9), Device: dev, Dir: dir, Name: name, Size: size, State: "waiting", At: time.Now()},
		conn:         make(chan *Frames, 1), cancel: make(chan struct{}),
	}
	e.mu.Lock()
	e.transfers = append(e.transfers, t)
	if len(e.transfers) > 60 {
		e.transfers = e.transfers[len(e.transfers)-60:]
	}
	e.mu.Unlock()
	e.changed()
	return t
}

func (e *Engine) set(t *Transfer, state string, err error) {
	t.mu.Lock()
	if t.State == "cancelled" {
		state, err = "cancelled", nil
	}
	t.State = state
	if err != nil {
		t.Error = err.Error()
	}
	t.mu.Unlock()
	e.changed()
}

func (e *Engine) cancelTransfer(id string) {
	e.mu.Lock()
	var t *Transfer
	for _, x := range e.transfers {
		if x.ID == id {
			t = x
		}
	}
	e.mu.Unlock()
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.State == "waiting" || t.State == "active" {
		t.State = "cancelled"
	}
	t.mu.Unlock()
	t.once.Do(func() { close(t.cancel) })
	e.changed()
}

// counter counts bytes, tells the interface now and then, and stops when the
// transfer is cancelled.
type counter struct {
	e    *Engine
	t    *Transfer
	r    io.Reader
	last time.Time
}

func (c *counter) Read(p []byte) (int, error) {
	select {
	case <-c.t.cancel:
		return 0, errors.New("cancelled")
	default:
	}
	n, err := c.r.Read(p)
	c.t.done.Add(int64(n))
	if time.Since(c.last) > 200*time.Millisecond {
		c.last = time.Now()
		c.e.changed()
	}
	return n, err
}

// deliver hands the phone's file connection to the transfer that waits for it.
func (e *Engine) deliver(id string, f *Frames) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, t := range e.transfers {
		if t.ID == id && t.Dir == "out" {
			select {
			case t.conn <- f:
				return true
			default:
				return false
			}
		}
	}
	return false
}

// sendFile sends one file to an Android phone. It returns when the phone has
// saved all of it. dir is a folder on the phone, or empty for the usual place.
func (e *Engine) sendFile(s *session, name, mime, dir string, size int64, body io.Reader) (*Transfer, error) {
	name = safeName(name)
	t := e.newTransfer(s.id, "out", name, size)
	err := func() error {
		if err := s.notify("offer", map[string]any{"transfer": t.ID, "name": name, "size": size, "mime": mime, "dir": dir}); err != nil {
			return errors.New("the phone isn't connected")
		}
		var f *Frames
		select {
		case f = <-t.conn:
		case <-t.cancel:
			return errors.New("cancelled")
		case <-time.After(25 * time.Second):
			return errors.New("the phone didn't answer")
		}
		defer f.Conn.Close()
		if err := f.WriteJSON(Welcome{T: "ok"}); err != nil {
			return errors.New("the connection to the phone was lost")
		}
		e.set(t, "active", nil)
		_ = f.Conn.SetWriteDeadline(time.Time{})
		n, err := io.CopyBuffer(struct{ io.Writer }{f.Conn}, io.LimitReader(&counter{e: e, t: t, r: body}, size), make([]byte, 256<<10))
		if err == nil && n != size {
			err = errors.New("the file changed while it was being sent")
		}
		if err != nil {
			return err
		}
		_ = f.Conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		var ack Welcome
		if err := f.ReadJSON(&ack); err != nil {
			return errors.New("the connection to the phone was lost")
		}
		if ack.T != "ok" {
			return errors.New(orElse(ack.Why, "the phone couldn't save it"))
		}
		return nil
	}()
	if err != nil {
		e.set(t, "failed", err)
		return t, err
	}
	e.set(t, "done", nil)
	return t, nil
}

// receiveFile saves a file that a phone is sending.
func (e *Engine) receiveFile(dev *Device, h Hello, f *Frames) {
	if h.Size < 0 {
		_ = f.WriteJSON(Welcome{T: "no", Why: "size"})
		return
	}
	if err := f.WriteJSON(Welcome{T: "ok"}); err != nil {
		return
	}
	t, err := e.save(dev, h.File, h.Size, f.R, func(d time.Duration) { _ = f.Conn.SetReadDeadline(time.Now().Add(d)) })
	if err != nil {
		_ = f.WriteJSON(Welcome{T: "no", Why: err.Error()})
		return
	}
	_ = f.WriteJSON(Welcome{T: "ok", Why: t.ID})
}

// save writes size bytes into the download folder. The file only gets its real
// name once all of it has arrived.
func (e *Engine) save(dev *Device, name string, size int64, r io.Reader, alive func(time.Duration)) (*Transfer, error) {
	name = safeName(name)
	t := e.newTransfer(dev.ID, "in", name, size)
	e.set(t, "active", nil)
	dir := e.cfg.settings().DownloadDir
	path, err := func() (string, error) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", fmt.Errorf("couldn't open the folder %s", dir)
		}
		tmp, err := os.CreateTemp(dir, ".tandem-*.part")
		if err != nil {
			return "", fmt.Errorf("couldn't write to %s", dir)
		}
		defer os.Remove(tmp.Name())
		defer tmp.Close()
		c := &counter{e: e, t: t, r: r}
		buf := make([]byte, 256<<10)
		var got int64
		for got < size {
			if alive != nil {
				alive(45 * time.Second)
			}
			n, err := c.Read(buf[:min(int64(len(buf)), size-got)])
			if n > 0 {
				if _, werr := tmp.Write(buf[:n]); werr != nil {
					return "", errors.New("the disk is full or the folder can't be written to")
				}
				got += int64(n)
			}
			if err != nil && got < size {
				if err.Error() == "cancelled" {
					return "", err
				}
				return "", errors.New("the connection was lost before all of it arrived")
			}
		}
		if err := tmp.Close(); err != nil {
			return "", err
		}
		return place(tmp.Name(), dir, name)
	}()
	if err != nil {
		log.Printf("receive %s: %v", name, err)
		e.set(t, "failed", err)
		return t, err
	}
	t.mu.Lock()
	t.Path = path
	t.mu.Unlock()
	e.set(t, "done", nil)
	e.toast("Saved "+filepath.Base(path), "From "+dev.Name, "")
	return t, nil
}

// place moves a finished file to its real name without replacing another one.
func place(tmp, dir, name string) (string, error) {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 10000; i++ {
		p := filepath.Join(dir, name)
		if i > 1 {
			p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		}
		// Claim the name first, so two files can't both take it.
		c, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		c.Close()
		if err := os.Rename(tmp, p); err != nil {
			os.Remove(p)
			return "", err
		}
		_ = os.Chmod(p, 0o644)
		return p, nil
	}
	return "", errors.New("too many files with this name")
}

var reserved = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true}

// safeName turns any name into one that Windows accepts, without a path.
func safeName(s string) string {
	if i := strings.LastIndexAny(s, `/\`); i >= 0 {
		s = s[i+1:]
	}
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"|?*`, r) {
			return '_'
		}
		return r
	}, s)
	s = strings.TrimRight(strings.TrimSpace(s), ". ")
	s = strings.TrimLeft(s, ".")
	base := strings.ToLower(strings.TrimSuffix(s, filepath.Ext(s)))
	if reserved[base] || (len(base) == 4 && (strings.HasPrefix(base, "com") || strings.HasPrefix(base, "lpt")) && base[3] >= '0' && base[3] <= '9') {
		s = "_" + s
	}
	if r := []rune(s); len(r) > 150 {
		ext := []rune(filepath.Ext(s))
		if len(ext) > 12 {
			ext = nil
		}
		s = string(r[:150-len(ext)]) + string(ext)
	}
	if s == "" {
		return "file"
	}
	return s
}

func orElse(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

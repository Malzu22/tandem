package engine

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

// The phone and the computer talk over TLS connections that the phone opens.
// Each one carries frames: 4 bytes length, 1 byte type, then the payload.
// The first frame is a "hello" that says what the connection is for:
//
//	control  everything that is a message
//	file     one file, as raw bytes after the hello
//	video    the phone's screen
const (
	FrameJSON  = 1
	FrameVideo = 2

	maxFrame = 32 << 20
)

// Msg is a message on the control connection.
type Msg struct {
	T    string          `json:"t"`
	ID   int64           `json:"id,omitempty"`
	M    string          `json:"m,omitempty"`
	P    json.RawMessage `json:"p,omitempty"`
	R    json.RawMessage `json:"r,omitempty"`
	E    string          `json:"e,omitempty"`
	More bool            `json:"more,omitempty"`
}

// Hello is the first message of every connection.
type Hello struct {
	T      string `json:"t"`
	Role   string `json:"role"`
	Device string `json:"device"`
	Key    string `json:"key,omitempty"`  // proves the phone is paired
	Pair   string `json:"pair,omitempty"` // the one-time code while pairing
	Name   string `json:"name,omitempty"`
	Model  string `json:"model,omitempty"`
	App    string `json:"app,omitempty"`

	// role "file"
	Dir      string `json:"dir,omitempty"` // "up": phone to computer, "down": computer to phone
	Transfer string `json:"transfer,omitempty"`
	File     string `json:"file,omitempty"`
	Size     int64  `json:"size,omitempty"`
	Mime     string `json:"mime,omitempty"`
}

// Welcome answers a Hello.
type Welcome struct {
	T     string   `json:"t"` // "ok" or "no"
	Why   string   `json:"why,omitempty"`
	PC    string   `json:"pc,omitempty"`
	PCID  string   `json:"pcid,omitempty"`
	Key   string   `json:"key,omitempty"`
	Hosts []string `json:"hosts,omitempty"`
}

// Frames wraps a connection with the framing above.
type Frames struct {
	Conn net.Conn
	R    *bufio.Reader
	wmu  sync.Mutex
}

func NewFrames(c net.Conn) *Frames { return &Frames{Conn: c, R: bufio.NewReaderSize(c, 64<<10)} }

func (f *Frames) Write(kind byte, payload []byte) error {
	f.wmu.Lock()
	defer f.wmu.Unlock()
	head := make([]byte, 5, 5+min(len(payload), 64<<10))
	binary.BigEndian.PutUint32(head, uint32(len(payload)))
	head[4] = kind
	_ = f.Conn.SetWriteDeadline(time.Now().Add(20 * time.Second))
	if len(payload) <= 64<<10 {
		_, err := f.Conn.Write(append(head, payload...))
		return err
	}
	if _, err := f.Conn.Write(head); err != nil {
		return err
	}
	_, err := f.Conn.Write(payload)
	return err
}

func (f *Frames) WriteJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return f.Write(FrameJSON, b)
}

func (f *Frames) Read() (byte, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(f.R, head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n > maxFrame {
		return 0, nil, errors.New("message too large")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(f.R, b)
	return head[4], b, err
}

func (f *Frames) ReadJSON(v any) error {
	k, b, err := f.Read()
	if err != nil {
		return err
	}
	if k != FrameJSON {
		return errors.New("unexpected message")
	}
	return json.Unmarshal(b, v)
}

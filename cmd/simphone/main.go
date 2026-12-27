// simphone stands in for a Samsung phone while developing and testing the
// computer side. Everything it shows is made up.
//
//	simphone 'http://192.168.1.5:47821/j/CODE#FINGERPRINT'
package main

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Malzu22/tandem/engine"
)

type sim struct {
	addr, fp, key, dir, video string
	f                         *engine.Frames
	mu                        sync.Mutex
	got                       []string // what the computer asked for
	sms                       []map[string]any
	stop                      chan struct{}
	keyframe                  chan struct{}
	info                      map[string]any
	role                      string // of the video that plays
	denied                    bool   // the texts
}

func main() {
	dir := flag.String("dir", "", "folder that plays the phone's storage")
	video := flag.String("video", "", "raw H.264 file that plays the phone's screen")
	call := flag.Bool("call", false, "start with an incoming call")
	flag.Parse()
	log.SetFlags(0)
	u, err := url.Parse(flag.Arg(0))
	if err != nil || u.Fragment == "" {
		log.Fatal("usage: simphone [-dir d] [-video v.h264] 'http://host:port/j/CODE#FINGERPRINT'")
	}
	host := u.Hostname()
	var port int
	fmt.Sscan(u.Port(), &port)
	s := &sim{addr: fmt.Sprintf("%s:%d", host, port-1), fp: u.Fragment, dir: *dir, video: *video}
	f, w, err := s.dial(engine.Hello{Role: "control", Pair: strings.TrimPrefix(u.Path, "/j/"), Name: "Galaxy S24 Ultra", Model: "SM-S928U"})
	if err != nil {
		log.Fatal(err)
	}
	s.key, s.f = w.Key, f
	fmt.Println("paired with", w.PC)
	s.hello()
	if *call {
		s.send("call", map[string]any{"state": "ringing", "name": "Sam Rivera", "number": "(210) 555-0144"})
	}
	go s.commands()
	for {
		var m engine.Msg
		if err := f.ReadJSON(&m); err != nil {
			log.Fatal("disconnected: ", err)
		}
		switch m.T {
		case "ping":
			_ = f.WriteJSON(engine.Msg{T: "pong"})
		case "req":
			go s.answer(m)
		case "offer":
			go s.receive(m.P)
		default:
			s.note(m.T + " " + string(m.P))
			if (m.T == "mirror.stop" && s.role == "video") || (m.T == "cam.stop" && s.role == "camera") {
				s.endVideo("stopped")
			}
			if (m.T == "mirror.key" || m.T == "cam.key") && s.keyframe != nil {
				select {
				case s.keyframe <- struct{}{}:
				default:
				}
			}
		}
	}
}

// commands lets a test drive the phone: each line of input is a message.
func (s *sim) commands() {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(nil, 8<<20)
	for sc.Scan() {
		var m engine.Msg
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if m.T == "deny" { // as when Android doesn't give the app the texts
			s.mu.Lock()
			s.denied = true
			s.mu.Unlock()
			s.info["caps"].(map[string]bool)["sms"] = false
			s.send("info", s.info)
			continue
		}
		if m.T == "upload" {
			var p struct{ Path string }
			_ = json.Unmarshal(m.P, &p)
			fmt.Println("upload", s.upload(p.Path))
			continue
		}
		_ = s.f.WriteJSON(m)
	}
}

func (s *sim) note(l string) { fmt.Println("<", l) }

func (s *sim) dial(h engine.Hello) (*engine.Frames, *engine.Welcome, error) {
	c, err := tls.Dial("tcp", s.addr, &tls.Config{InsecureSkipVerify: true, VerifyConnection: func(cs tls.ConnectionState) error {
		if engine.Fingerprint(cs.PeerCertificates[0].Raw) != s.fp {
			return errors.New("this is not the computer from the code")
		}
		return nil
	}})
	if err != nil {
		return nil, nil, err
	}
	h.T, h.Device, h.Key = "hello", "sim-galaxy", s.key
	f := engine.NewFrames(net.Conn(c))
	if err := f.WriteJSON(h); err != nil {
		return nil, nil, err
	}
	var w engine.Welcome
	if err := f.ReadJSON(&w); err != nil {
		return nil, nil, err
	}
	if w.T != "ok" {
		return nil, nil, errors.New("refused: " + w.Why)
	}
	return f, &w, nil
}

func (s *sim) send(t string, p any) {
	b, _ := json.Marshal(p)
	_ = s.f.WriteJSON(engine.Msg{T: t, P: b})
}

func (s *sim) upload(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return err.Error()
	}
	f, _, err := s.dial(engine.Hello{Role: "file", Dir: "up", File: filepath.Base(path), Size: int64(len(b))})
	if err != nil {
		return err.Error()
	}
	defer f.Conn.Close()
	if _, err := f.Conn.Write(b); err != nil {
		return err.Error()
	}
	var w engine.Welcome
	if err := f.ReadJSON(&w); err != nil {
		return err.Error()
	}
	return w.T
}

func (s *sim) receive(p json.RawMessage) {
	var o struct {
		Transfer, Name string
		Size           int64
	}
	_ = json.Unmarshal(p, &o)
	f, _, err := s.dial(engine.Hello{Role: "file", Dir: "down", Transfer: o.Transfer})
	if err != nil {
		s.note("offer failed " + err.Error())
		return
	}
	defer f.Conn.Close()
	b := make([]byte, o.Size)
	if _, err := io.ReadFull(f.R, b); err != nil {
		s.note("receive failed " + err.Error())
		return
	}
	if s.dir != "" {
		_ = os.WriteFile(filepath.Join(s.dir, o.Name), b, 0o644)
	}
	_ = f.WriteJSON(engine.Welcome{T: "ok"})
	s.note("received " + o.Name)
}

var now = time.Now()

func ago(d time.Duration) int64 { return now.Add(-d).UnixMilli() }

func (s *sim) hello() {
	s.info = map[string]any{
		"v": 3, "app": "1.2.0", "model": "Galaxy S24 Ultra", "android": 16, "battery": 82, "charging": true, "chargeMins": 34, "volume": 9, "maxVolume": 15,
		"volumes": map[string][]int{"media": {9, 15}, "ring": {11, 15}, "alarm": {12, 15}, "call": {5, 8}, "notif": {8, 15}},
		"ringer":  "normal", "dnd": false, "torch": false, "bright": 0.62, "autoBright": false, "rotate": true, "timeout": 60000, "bt": true, "airplane": false,
		"storage": []int64{143_000_000_000, 256_000_000_000}, "ram": []int64{4_600_000_000, 12_000_000_000}, "temp": 31.4,
		"nextAlarm": now.Add(14 * time.Hour).Truncate(time.Hour).UnixMilli(),
		"caps": map[string]bool{"notifs": true, "sms": true, "contacts": true, "calls": true, "calllog": true, "photos": true, "access": true,
			"settings": true, "dnd": true, "camera": true, "calendar": true, "files": true},
	}
	s.send("info", s.info)
	s.send("media", map[string]any{"pkg": "com.example.music", "app": "Music", "title": "Paper Lanterns", "artist": "The Long Drive", "album": "Hill Country", "art": "art1", "playing": true, "pos": 83000, "dur": 214000, "at": now.UnixMilli()})
	s.send("notifs", []map[string]any{
		{"key": "n0", "pkg": "maps", "app": "Maps", "title": "0.4 mi", "text": "Turn right onto Fredericksburg Rd", "time": ago(time.Second), "kind": "navigation", "ongoing": true},
		{"key": "n1", "pkg": "chat", "app": "WhatsApp", "title": "Lena Ortiz", "text": "The gelato sample pack is ready, can you pick it up before five?", "time": ago(4 * time.Minute), "kind": "msg", "chat": map[string]any{"title": "Lena Ortiz", "msgs": []map[string]any{{"who": "Lena Ortiz", "text": "Good morning!", "time": ago(9 * time.Minute)}, {"who": "", "text": "Morning! Any news?", "time": ago(8 * time.Minute)}, {"who": "Lena Ortiz", "text": "The gelato sample pack is ready, can you pick it up before five?", "time": ago(4 * time.Minute)}}}, "actions": []map[string]any{{"i": 0, "title": "Reply", "reply": true}, {"i": 1, "title": "Mark as read"}}},
		{"key": "n2", "pkg": "cal", "app": "Calendar", "title": "Closing walkthrough", "text": "Today at 4:30 PM, 5515 Main St", "time": ago(31 * time.Minute), "actions": []map[string]any{{"i": 0, "title": "Directions"}}},
		{"key": "n3", "pkg": "mail", "app": "Gmail", "title": "Auction House", "text": "Your run list for Monday is attached", "time": ago(2 * time.Hour), "actions": []map[string]any{{"i": 0, "title": "Archive"}, {"i": 1, "title": "Reply", "reply": true}}},
	})
}

var names = []string{"Sam Rivera", "Lena Ortiz", "Omar Haddad", "Priya Nair", "Jules Martin", "Tess Walker", "حسن الكعبي", "Dan Kowalski", "Ruth Adeyemi"}

func number(i int) string { return fmt.Sprintf("(210) 555-01%02d", 44+i) }

func (s *sim) answer(m engine.Msg) {
	r, err := s.do(m.M, m.P)
	res := engine.Msg{T: "res", ID: m.ID}
	if err != nil {
		res.E = err.Error()
	} else {
		res.R, _ = json.Marshal(r)
	}
	if m.M != "image" {
		s.note("req " + m.M + " " + string(m.P))
	}
	_ = s.f.WriteJSON(res)
}

func (s *sim) do(method string, raw json.RawMessage) (any, error) {
	var p struct {
		Kind, ID, Text, Number, Key, Cmd string
		Thread, From                     int64
		Size, Offset, Limit              int
		K, Path, What, Name, To, Title   string
		V                                any
	}
	_ = json.Unmarshal(raw, &p)
	ok := map[string]bool{"ok": true}
	s.mu.Lock()
	denied := s.denied
	s.mu.Unlock()
	if denied && strings.HasPrefix(method, "sms.") {
		return nil, errors.New("permission:sms")
	}
	switch method {
	case "sms.threads":
		last := []string{"Running ten minutes late, sorry!", "Photo", "The plates came in, I left them on your desk", "Thank you!!", "Can we move it to Thursday?", "👍", "وصلت، أنتظرك عند الباب", "Invoice 2041 is paid", "Call me when you're free"}
		var l []map[string]any
		for i, n := range names {
			l = append(l, map[string]any{"id": i + 1, "name": n, "numbers": []string{number(i)}, "snippet": last[i], "date": ago(time.Duration(i*i*47+6) * time.Minute), "unread": map[bool]int{true: 2}[i == 0]})
		}
		return l, nil
	case "sms.messages":
		if p.Thread != 1 {
			return []map[string]any{{"id": "s1", "text": "Hey, it's " + names[(p.Thread-1)%int64(len(names))], "date": ago(3 * time.Hour)}}, nil
		}
		l := []map[string]any{
			{"id": "s1", "text": "Are we still on for the showing today?", "date": ago(26 * time.Hour)},
			{"id": "s2", "me": true, "text": "Yes, 4:30 works. Bring the title paperwork and both keys please.", "date": ago(25*time.Hour + 40*time.Minute)},
			{"id": "s3", "text": "Got them. Here's the car after the detail", "date": ago(50 * time.Minute)},
			{"id": "m4", "parts": []map[string]string{{"id": "7", "mime": "image/jpeg"}}, "date": ago(49 * time.Minute)},
			{"id": "s5", "me": true, "text": "Looks brand new. Nice work", "date": ago(40 * time.Minute)},
			{"id": "s6", "text": "Traffic on 410 is stopped", "date": ago(7 * time.Minute)},
			{"id": "s7", "text": "Running ten minutes late, sorry!", "date": ago(6 * time.Minute)},
		}
		s.mu.Lock()
		l = append(l, s.sms...)
		s.mu.Unlock()
		return l, nil
	case "sms.send":
		s.mu.Lock()
		s.sms = append(s.sms, map[string]any{"id": fmt.Sprint("x", len(s.sms)), "me": true, "text": p.Text, "date": time.Now().UnixMilli()})
		s.mu.Unlock()
		s.send("sms", nil)
		return ok, nil
	case "contacts":
		var l []map[string]any
		for i, n := range names {
			l = append(l, map[string]any{"name": n, "number": number(i), "type": "Mobile", "starred": i < 3})
		}
		return l, nil
	case "calls.log":
		types := []string{"missed", "in", "out", "in", "missed", "out", "in"}
		var l []map[string]any
		for i, t := range types {
			l = append(l, map[string]any{"name": names[i], "number": number(i), "type": t, "date": ago(time.Duration(i*i*70+12) * time.Minute), "secs": i * 61})
		}
		l = append(l, map[string]any{"number": "(830) 555-0190", "type": "missed", "date": ago(74 * time.Hour), "secs": 0})
		return l, nil
	case "call.dial":
		s.send("call", map[string]any{"state": "active", "number": p.Number, "since": time.Now().UnixMilli()})
		return ok, nil
	case "call.answer":
		s.send("call", map[string]any{"state": "active", "name": "Sam Rivera", "number": number(0), "since": time.Now().UnixMilli()})
		return ok, nil
	case "call.end":
		s.send("call", nil)
		return ok, nil
	case "notif.dismiss":
		s.send("notif.gone", map[string]string{"key": p.Key})
		return ok, nil
	case "apps":
		var l []map[string]string
		for _, n := range []string{"Calculator", "Calendar", "Camera", "Chrome", "Clock", "Contacts", "Drive", "Files", "Gallery", "Gmail", "Instagram", "Maps", "Messages", "Music", "My Files", "Notes", "Phone", "Photos", "Play Store", "Samsung Health", "Settings", "Spotify", "Translate", "Wallet", "Weather", "WhatsApp", "YouTube"} {
			l = append(l, map[string]string{"pkg": "app." + n, "name": n})
		}
		return l, nil
	case "photos":
		var l []map[string]any
		for i := p.Offset; i < min(p.Offset+max(p.Limit, 1), 90); i++ {
			l = append(l, map[string]any{"id": fmt.Sprint(i), "name": fmt.Sprintf("2026%04d.jpg", 1200-i), "video": i%11 == 4, "secs": 14 + i, "w": 4000, "h": 3000, "size": 3_400_000, "date": ago(time.Duration(i) * 5 * time.Hour)})
		}
		return l, nil
	case "photo.get":
		b := picture("thumb", p.ID, 2000)
		f := filepath.Join(os.TempDir(), "IMG_"+p.ID+".jpg")
		_ = os.WriteFile(f, b, 0o644)
		go s.upload(f)
		return ok, nil
	case "ctl.set":
		s.mu.Lock()
		defer s.mu.Unlock()
		if v, is := s.info["volumes"].(map[string][]int)[strings.TrimPrefix(p.K, "vol.")]; is && strings.HasPrefix(p.K, "vol.") {
			v[0] = int(p.V.(float64))
			s.info["volume"] = s.info["volumes"].(map[string][]int)["media"][0]
		} else {
			s.info[p.K] = p.V
		}
		s.send("info", s.info)
		return ok, nil
	case "cal.list":
		day := time.UnixMilli(p.From)
		at := func(d, h, m int) int64 {
			return time.Date(day.Year(), day.Month(), day.Day()+d, h, m, 0, 0, day.Location()).UnixMilli()
		}
		t := time.Now()
		soon := t.Add(70 * time.Minute).Truncate(30 * time.Minute)
		l := []map[string]any{
			{"id": "1", "title": "Closing walkthrough", "start": soon.UnixMilli(), "end": soon.Add(time.Hour).UnixMilli(), "where": "5515 Main St", "color": "#ff6b4a", "cal": "Work"},
			{"id": "2", "title": "Dinner with Lena", "start": soon.Add(150 * time.Minute).UnixMilli(), "end": soon.Add(270 * time.Minute).UnixMilli(), "color": "#7b5cff", "cal": "Home"},
		}
		for i := 0; i < 28; i += 3 {
			l = append(l, map[string]any{"id": fmt.Sprint(10 + i), "title": []string{"Auction preview", "Dentist", "School pickup", "Oil change"}[i/3%4], "start": at(i, 9+i%5, 30), "end": at(i, 10+i%5, 30), "color": []string{"#1fb8a6", "#ffae35", "#ff6b4a"}[i/3%3], "cal": "Home"})
		}
		l = append(l, map[string]any{"id": "90", "title": "New Year's Day", "start": time.Date(t.Year()+1, 1, 1, 0, 0, 0, 0, t.Location()).UnixMilli(), "end": time.Date(t.Year()+1, 1, 2, 0, 0, 0, 0, t.Location()).UnixMilli(), "allDay": true, "color": "#1fb8a6", "cal": "Holidays"})
		return l, nil
	case "fs.list":
		f := func(n string, size int) map[string]any {
			return map[string]any{"name": n, "size": size, "date": ago(time.Duration(len(n)*7) * time.Hour)}
		}
		d := func(n string, k int) map[string]any {
			return map[string]any{"name": n, "dir": true, "count": k, "date": ago(time.Duration(len(n)*9) * time.Hour)}
		}
		switch p.Path {
		case "", "/":
			return map[string]any{"path": "", "items": []map[string]any{d("DCIM", 3), d("Documents", 8), d("Download", 5), d("Movies", 2), d("Music", 14), d("Pictures", 6), d("Recordings", 4)}}, nil
		}
		return map[string]any{"path": p.Path, "items": []map[string]any{d("Older", 12), f("Bill of sale.pdf", 214_000), f("Run list Monday.xlsx", 88_000), f("Car after detail.jpg", 3_800_000), f("Walkaround.mp4", 148_000_000), f("Voice note.m4a", 1_900_000)}}, nil
	case "fs.get", "screenshot", "cam.shoot":
		n := map[string]string{"screenshot": "Screenshot.jpg", "cam.shoot": "Photo.jpg"}[method]
		if n == "" {
			n = filepath.Base(p.Path)
		}
		f := filepath.Join(os.TempDir(), n)
		_ = os.WriteFile(f, picture("photo", n, 1600), 0o644)
		go s.upload(f)
		return map[string]any{"ok": true, "name": n}, nil
	case "cam.start":
		if s.video == "" {
			return nil, errors.New("permission:camera")
		}
		go s.play("camera")
		return ok, nil
	case "cam.stop":
		if s.role == "camera" {
			s.endVideo("stopped")
		}
		return ok, nil
	case "mirror.start":
		if s.video == "" {
			s.send("mirror", map[string]any{"state": "waiting"})
			return ok, nil
		}
		go s.play("video")
		return ok, nil
	case "image":
		return map[string]string{"mime": "image/jpeg", "data": base64.StdEncoding.EncodeToString(picture(p.Kind, p.ID, max(p.Size, 96)))}, nil
	case "ctl.panel", "wake", "vibrate", "url.open", "alarm.set", "timer.set", "alarm.show", "cal.add", "cal.open", "fs.delete", "fs.rename", "fs.mkdir", "cam.set", "cam.focus", "cam.flip", "setup.open",
		"media.cmd", "volume.set", "app.open", "maps.open", "notif.action", "notif.clear", "notif.open", "ring", "mirror.stop":
		return ok, nil
	}
	return nil, errors.New("unknown")
}

// picture draws a stand-in photo or app icon.
func picture(kind, id string, size int) []byte {
	h := fnv.New32a()
	_, _ = io.WriteString(h, kind+id)
	n := h.Sum32()
	hue := func(off float64) color.RGBA {
		a := float64(n%360)*math.Pi/180 + off
		c := func(p float64) uint8 { return uint8(120 + 95*math.Sin(a+p)) }
		return color.RGBA{c(0), c(2.1), c(4.2), 255}
	}
	w, ht := size, size
	if kind == "photo" || kind == "part" || kind == "file" {
		ht = size * 3 / 4
	}
	img := image.NewRGBA(image.Rect(0, 0, w, ht))
	a, b, c := hue(0), hue(0.9), hue(2.4)
	mix := func(x, y color.RGBA, t float64) color.RGBA {
		f := func(p, q uint8) uint8 { return uint8(float64(p)*(1-t) + float64(q)*t) }
		return color.RGBA{f(x.R, y.R), f(x.G, y.G), f(x.B, y.B), 255}
	}
	fw, fh := float64(w), float64(ht)
	for y := 0; y < ht; y++ {
		for x := 0; x < w; x++ {
			u, v := float64(x)/fw, float64(y)/fh
			p := mix(a, b, v)
			ridge := 0.62 + 0.09*math.Sin(u*5+float64(n%7)) + 0.04*math.Sin(u*13+float64(n%5))
			if v > ridge {
				p = mix(c, color.RGBA{20, 28, 40, 255}, (v-ridge)*1.4+0.25)
			}
			if d := math.Hypot(u-0.3-float64(n%40)/100, (v-0.3)*fh/fw); d < 0.09 {
				p = color.RGBA{250, 244, 225, 255}
			}
			img.SetRGBA(x, y, p)
		}
	}
	var out bytes.Buffer
	_ = jpeg.Encode(&out, img, &jpeg.Options{Quality: 84})
	return out.Bytes()
}

// play streams the video file as if it were the phone's screen.
func (s *sim) play(role string) {
	b, err := os.ReadFile(s.video)
	if err != nil {
		s.endVideo(err.Error())
		return
	}
	f, _, err := s.dial(engine.Hello{Role: role})
	if err != nil {
		s.endVideo(err.Error())
		return
	}
	defer f.Conn.Close()
	stop, keyframe := make(chan struct{}), make(chan struct{}, 1)
	s.stop, s.keyframe, s.role = stop, keyframe, role
	if role == "camera" {
		s.send("camera", map[string]any{"state": "on", "facing": "back", "turn": 0, "zoom": 1, "min": 0.6, "max": 10, "flash": true, "torch": false})
	} else {
		s.send("mirror", map[string]any{"state": "on", "w": 540, "h": 1170})
	}
	frames, setup := split(b)
	head := func(flag byte, t int) []byte {
		return append([]byte{flag, 0, 0, 0, 0}, byte(t>>24), byte(t>>16), byte(t>>8), byte(t))
	}
	_ = f.Write(engine.FrameVideo, append(head(1, 0), setup...))
	tick := time.NewTicker(time.Second / 30)
	defer tick.Stop()
	for i := 0; ; i++ {
		select {
		case <-stop:
			return
		case <-keyframe:
			i = 0
		case <-tick.C:
		}
		fr := frames[i%len(frames)]
		flag := byte(0)
		if fr.key {
			flag = 2
		}
		if f.Write(engine.FrameVideo, append(head(flag, int(time.Since(now).Microseconds())&0x7fffffff), fr.b...)) != nil {
			return
		}
	}
}

func (s *sim) endVideo(why string) {
	if s.stop != nil {
		close(s.stop)
		s.stop = nil
	}
	s.send("mirror", map[string]any{"state": "off", "why": why})
	s.send("camera", nil)
}

type frame struct {
	b   []byte
	key bool
}

// split cuts an Annex B file into setup data and pictures.
func split(b []byte) (fr []frame, setup []byte) {
	var units [][]byte
	start := -1
	for i := 0; i+3 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			if start >= 0 {
				units = append(units, bytes.TrimRight(b[start:i], "\x00"))
			}
			start = i + 3
		}
	}
	units = append(units, b[start:])
	for _, u := range units {
		full := append([]byte{0, 0, 0, 1}, u...)
		switch u[0] & 31 {
		case 7, 8:
			if len(fr) == 0 {
				setup = append(setup, full...)
			}
		case 5:
			fr = append(fr, frame{append(append([]byte{}, setup...), full...), true})
		case 1:
			fr = append(fr, frame{full, false})
		}
	}
	return
}

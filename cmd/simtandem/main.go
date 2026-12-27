// simtandem runs Tandem with a pretend iPhone, to look at the screens and test
// them without Bluetooth. It takes commands on standard input.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/Malzu22/tandem/engine"
	"github.com/Malzu22/tandem/iphone"
	"github.com/Malzu22/tandem/iphone/standin"
	"github.com/Malzu22/tandem/web"
)

type desktop struct{}

func (desktop) SetClipboard(string) error         { return nil }
func (desktop) Toast(a, b string)                 { log.Printf("toast: %s: %s", a, b) }
func (desktop) Open(s string) error               { log.Print("open: ", s); return nil }
func (desktop) Reveal(string) error               { return nil }
func (desktop) PickFolder(string) (string, error) { return "", nil }
func (desktop) SetStartup(bool) error             { return nil }
func (desktop) ShowWindow()                       {}
func (desktop) Quit()                             { os.Exit(0) }

func main() {
	dir := flag.String("data", "", "folder for settings")
	flag.Parse()
	p := standin.New("Mo’s iPhone")
	p.Paired, p.Allowed = false, false
	card := func(name string, tel ...string) {
		p.Cards += "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:" + name + "\r\n"
		for _, t := range tel {
			p.Cards += "TEL;TYPE=CELL:" + t + "\r\n"
		}
		p.Cards += "END:VCARD\r\n"
	}
	card("Jane Doe", "(210) 555-0142")
	card("Mom", "(210) 555-0100")
	card("Sam Rivera", "(210) 555-0144", "(210) 555-0145")
	ago := func(m int) time.Time { return time.Now().Add(-time.Duration(m) * time.Minute) }
	for _, m := range []standin.Msg{
		{Name: "Sam Rivera", From: "+12105550144", Text: "The parts came in. Want me to hold them for you?", At: ago(60 * 26)},
		{Name: "Sam Rivera", From: "+12105550144", Me: true, Text: "Yes please, I’ll be there Monday", At: ago(60 * 25)},
		{Name: "Mom", From: "+12105550100", Text: "Did you eat?", At: ago(200)},
		{Name: "Mom", From: "+12105550100", Me: true, Text: "Yes, just now", At: ago(190)},
		{Name: "Mom", From: "+12105550100", Text: "صور الأولاد حلوة جداً ❤️", At: ago(64)},
		{Name: "Jane Doe", From: "+12105550142", Text: "Are we still on for 7? The place on Broadway has a table by the window.", At: ago(12)},
	} {
		p.Receive(m)
	}
	e, err := engine.New(engine.Options{DataDir: *dir, Desktop: desktop{}, Web: web.Files, Radio: p, Hosts: []string{"192.168.1.20"},
		Defaults: engine.Settings{Name: "MOHAMMED-LAPTOP", DownloadDir: *dir + "/in", Appearance: "day"}})
	if err == nil {
		err = e.Start()
	}
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(e.UIURL())
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		f := strings.Split(in.Text(), "|")
		for len(f) < 5 {
			f = append(f, "")
		}
		switch f[0] {
		case "pair":
			_ = p.Add()
		case "allow":
			p.Allow(f[1] != "off")
		case "text":
			p.Receive(standin.Msg{Name: f[1], From: f[2], Text: f[3], At: time.Now()})
		case "note":
			p.Notify(iphone.Note{App: f[1], Title: f[2], Subtitle: f[3], Text: f[4], Category: iphone.CategorySocial, No: "Clear"})
		case "call":
			p.Notify(iphone.Note{App: "com.apple.mobilephone", Title: f[1], Text: "mobile", Category: iphone.CategoryIncomingCall, Yes: "Answer", No: "Decline"})
		case "music":
			p.Play(f[1], f[2], f[3], true)
		case "leave":
			p.Leave()
		case "back":
			p.Back()
		case "sent":
			for _, m := range p.Sent {
				fmt.Printf("sent %s: %s\n", m.From, m.Text)
			}
			fmt.Println("pressed", p.Pressed)
		}
		fmt.Println("ok")
	}
}

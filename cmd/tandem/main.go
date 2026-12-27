// Tandem connects phones to this computer.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Malzu22/tandem/bluetooth"
	"github.com/Malzu22/tandem/desktop"
	"github.com/Malzu22/tandem/engine"
	"github.com/Malzu22/tandem/web"
)

type instance struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
}

func main() {
	background := flag.Bool("background", false, "start without opening the window")
	data := flag.String("data", "", "folder for settings")
	port := flag.Int("port", 0, "network port for phones")
	hosts := flag.String("hosts", "", "addresses to show to phones, separated by commas")
	flag.Parse()

	dir := *data
	if dir == "" {
		base, err := os.UserConfigDir()
		if v := os.Getenv("LOCALAPPDATA"); v != "" {
			base, err = v, nil
		}
		if err != nil {
			fail(err)
		}
		dir = filepath.Join(base, "Tandem")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fail(err)
	}
	inst := filepath.Join(dir, "running.json")
	if replace(inst) {
		desktop.CloseWindow() // it belongs to the older one
	} else if show(inst, !*background) {
		return // it was already running
	}
	if f, err := os.OpenFile(filepath.Join(dir, "tandem.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600); err == nil {
		log.SetOutput(io.MultiWriter(f, os.Stderr))
		defer f.Close()
	}

	downloads := desktop.DownloadsDir()
	if downloads == "" {
		home, _ := os.UserHomeDir()
		downloads = filepath.Join(home, "Downloads")
	}
	name := desktop.ComputerName()
	if name == "" {
		if name, _ = os.Hostname(); name == "" {
			name = "My computer"
		}
	}
	sh := &desktop.Shell{Profile: filepath.Join(dir, "Window")}
	opt := engine.Options{
		DataDir: dir, Port: *port, Desktop: sh, Web: web.Files, Radio: bluetooth.New(),
		Defaults: engine.Settings{Name: name, DownloadDir: filepath.Join(downloads, "Tandem"), AutoClip: true, Toasts: true, Appearance: "auto"},
	}
	if *hosts != "" {
		opt.Hosts = strings.Split(*hosts, ",")
	}
	e, err := engine.New(opt)
	if err == nil {
		err = e.Start()
	}
	if err != nil {
		fail(err)
	}
	if e.Settings().StartWithPC {
		_ = sh.SetStartup(true) // this copy may be in another folder than the last one
	}
	sh.URL = e.UIURL()
	sh.HasWindow = e.HasWindow
	sh.OnCopy = e.Copied
	quit := make(chan struct{})
	sh.OnQuit = func() {
		select {
		case <-quit:
		default:
			close(quit)
		}
	}
	b, _ := json.Marshal(instance{e.UIPort(), e.Token()})
	_ = os.WriteFile(inst, b, 0o600)
	log.Printf("Tandem %s is running", engine.Version)

	go sh.Run()
	if !*background {
		sh.ShowWindow()
	}
	<-quit
	_ = os.Remove(inst)
	e.Close()
	sh.Stop()
	time.Sleep(200 * time.Millisecond)
}

// replace closes a Tandem of another version that is still running, so that
// opening a new download is all it takes to update.
func replace(file string) bool {
	res := ask(file, "GET", "state")
	if res == nil {
		return false
	}
	var s struct{ Version string }
	err := json.NewDecoder(res.Body).Decode(&s)
	res.Body.Close()
	if err != nil || s.Version == "" || s.Version == engine.Version {
		return false
	}
	if res = ask(file, "POST", "do/quit"); res == nil {
		return false
	}
	res.Body.Close()
	for i := 0; i < 60; i++ {
		time.Sleep(100 * time.Millisecond)
		if _, err := os.Stat(file); err != nil {
			time.Sleep(600 * time.Millisecond) // it still has to let go of the network ports
			return true
		}
	}
	return false
}

// show asks a Tandem that is already running to come to the front.
func show(file string, window bool) bool {
	method, path := "POST", "do/show"
	if !window {
		method, path = "GET", "state"
	}
	res := ask(file, method, path)
	if res == nil {
		return false
	}
	res.Body.Close()
	return true
}

// ask talks to the Tandem that is running. It returns nil if there is none.
func ask(file, method, path string) *http.Response {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var i instance
	if json.Unmarshal(b, &i) != nil {
		return nil
	}
	r, err := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d/%s", i.Port, path), nil)
	if err != nil {
		return nil
	}
	r.Header.Set("X-Tandem-Token", i.Token)
	c := http.Client{Timeout: 3 * time.Second}
	res, err := c.Do(r)
	if err != nil {
		return nil
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		return nil
	}
	return res
}

func fail(err error) {
	log.Print(err)
	desktop.ShowError("Tandem couldn't start.\n\n" + err.Error())
	os.Exit(1)
}

// Package desktop is Tandem's side of the operating system: the icon next to
// the clock, notifications, the clipboard and the window.
package desktop

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
)

// Shell implements engine.Desktop.
type Shell struct {
	URL       string // the interface
	Profile   string // where the window keeps its own files
	HasWindow func() bool
	OnCopy    func(text string)
	OnQuit    func()

	mu   sync.Mutex
	impl shell
}

// ShowWindow brings the window to the front, or opens it.
func (s *Shell) ShowWindow() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.HasWindow != nil && s.HasWindow() && raiseWindow() {
		return
	}
	if bin := findAppBrowser(); bin != "" {
		cmd := exec.Command(bin,
			"--app="+s.URL,
			"--user-data-dir="+s.Profile,
			"--no-first-run", "--no-default-browser-check", "--disable-sync",
			"--disable-background-mode", "--disable-extensions", "--disable-default-apps",
			"--disable-component-update", "--disable-background-networking",
			"--disable-features=Translate,msEdgeSidebarV2,msImplicitSignin",
			"--autoplay-policy=no-user-gesture-required",
			"--window-size=1240,800",
		)
		if err := cmd.Start(); err == nil {
			log.Printf("window: %s", filepath.Base(bin))
			go func() { _ = cmd.Wait() }()
			return
		}
	}
	_ = s.Open(s.URL)
}

func (s *Shell) Quit() {
	if s.OnQuit != nil {
		s.OnQuit()
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

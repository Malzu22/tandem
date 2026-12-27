//go:build !windows

package desktop

import (
	"errors"
	"os/exec"
	"sync"
)

// On other systems Tandem has no icon or notifications. This is enough to
// develop and test the rest of it.
type shell struct {
	mu     sync.Mutex
	clip   string
	toasts []string
}

func (s *Shell) Run()  { select {} }
func (s *Shell) Stop() {}

func (s *Shell) SetClipboard(t string) error {
	s.impl.mu.Lock()
	s.impl.clip = t
	s.impl.mu.Unlock()
	return nil
}

func (s *Shell) Clipboard() string {
	s.impl.mu.Lock()
	defer s.impl.mu.Unlock()
	return s.impl.clip
}

func (s *Shell) Toast(title, text string) {
	s.impl.mu.Lock()
	s.impl.toasts = append(s.impl.toasts, title+": "+text)
	s.impl.mu.Unlock()
}

func (s *Shell) Toasts() []string {
	s.impl.mu.Lock()
	defer s.impl.mu.Unlock()
	return append([]string{}, s.impl.toasts...)
}

func (s *Shell) Open(p string) error               { return exec.Command("xdg-open", p).Start() }
func (s *Shell) Reveal(p string) error             { return s.Open(p) }
func (s *Shell) PickFolder(string) (string, error) { return "", errors.New("not available here") }
func (s *Shell) SetStartup(bool) error             { return errors.New("only available on Windows") }

func findAppBrowser() string {
	p, _ := exec.LookPath("google-chrome")
	return p
}
func raiseWindow() bool    { return false }
func CloseWindow()         {}
func ShowError(string)     {}
func ComputerName() string { return "" }
func DownloadsDir() string { return "" }

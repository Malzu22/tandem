package engine

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Device is a phone that has been paired.
type Device struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"` // "android" or "iphone"
	Model    string    `json:"model,omitempty"`
	KeyHash  string    `json:"keyHash"`
	Added    time.Time `json:"added"`
	LastSeen time.Time `json:"lastSeen"`
	BT       uint64    `json:"bt,omitempty,string"` // an iPhone's Bluetooth address
	BTName   string    `json:"btName,omitempty"`
}

// Settings are the person's choices.
type Settings struct {
	Name        string `json:"name"`
	DownloadDir string `json:"downloadDir"`
	AutoClip    bool   `json:"autoClip"` // copy on the computer, paste on the phone
	Toasts      bool   `json:"toasts"`   // show phone notifications in Windows
	StartWithPC bool   `json:"startWithPC"`
	Appearance  string `json:"appearance"` // "auto" (by time of day), "day" or "night"
	Wallpaper   string `json:"wallpaper"`  // a built-in one, or "photo:" and when it was chosen
}

type config struct {
	mu       sync.Mutex
	path     string
	PCID     string    `json:"pcid"`
	Settings Settings  `json:"settings"`
	Devices  []*Device `json:"devices"`
	Port     int       `json:"port,omitempty"` // the one that worked last time
	UIPort   int       `json:"uiPort,omitempty"`
	Told     bool      `json:"told"` // knows that closing the window doesn't quit
}

func loadConfig(dir string, defaults Settings) (*config, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	c := &config{path: filepath.Join(dir, "settings.json"), Settings: defaults}
	if b, err := os.ReadFile(c.path); err == nil {
		if err := json.Unmarshal(b, c); err != nil {
			// Keep the damaged file for a look, and start clean.
			_ = os.Rename(c.path, c.path+".damaged")
			c = &config{path: c.path, Settings: defaults}
		}
	}
	if c.PCID == "" {
		c.PCID = randomID(8)
	}
	return c, c.save()
}

// save writes the settings; the caller doesn't hold mu.
func (c *config) save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

func (c *config) device(id string) *Device {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, d := range c.Devices {
		if d.ID == id {
			cp := *d
			return &cp
		}
	}
	return nil
}

func (c *config) byKey(key string) *Device {
	h := hashKey(key)
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, d := range c.Devices {
		if d.KeyHash == h {
			cp := *d
			return &cp
		}
	}
	return nil
}

func (c *config) put(d Device) error {
	c.mu.Lock()
	found := false
	for i, x := range c.Devices {
		if x.ID == d.ID {
			c.Devices[i] = &d
			found = true
		}
	}
	if !found {
		c.Devices = append(c.Devices, &d)
	}
	c.mu.Unlock()
	return c.save()
}

func (c *config) remove(id string) error {
	c.mu.Lock()
	keep := c.Devices[:0]
	for _, d := range c.Devices {
		if d.ID != id {
			keep = append(keep, d)
		}
	}
	c.Devices = keep
	c.mu.Unlock()
	return c.save()
}

func (c *config) settings() Settings {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Settings
}

func (c *config) list() []Device {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Device, 0, len(c.Devices))
	for _, d := range c.Devices {
		out = append(out, *d)
	}
	return out
}

func randomID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashKey(k string) string {
	h := sha256.Sum256([]byte("tandem:" + k))
	return hex.EncodeToString(h[:])
}

// certificate loads or makes this computer's certificate. Phones remember its
// fingerprint from the QR code, so nothing else on the network can pose as it.
func certificate(dir string) (tls.Certificate, string, error) {
	path := filepath.Join(dir, "identity.pem")
	if b, err := os.ReadFile(path); err == nil {
		if c, err := tls.X509KeyPair(b, b); err == nil {
			return c, fingerprint(c), nil
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	tpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "Tandem"},
		NotBefore:    time.Now().Add(-48 * time.Hour),
		NotAfter:     time.Now().AddDate(30, 0, 0),
		DNSNames:     []string{"tandem.local"},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	b := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})...)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return tls.Certificate{}, "", err
	}
	c, err := tls.X509KeyPair(b, b)
	return c, fingerprint(c), err
}

func fingerprint(c tls.Certificate) string { return Fingerprint(c.Certificate[0]) }

// Fingerprint is how a certificate is written in the QR code.
func Fingerprint(der []byte) string {
	h := sha256.Sum256(der)
	return base64.RawURLEncoding.EncodeToString(h[:])
}

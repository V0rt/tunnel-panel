package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Ingress struct {
	Hostname string `json:"hostname"`
	Service  string `json:"service"`
}

type Tunnel struct {
	Name        string    `json:"name"`
	UUID        string    `json:"uuid"`
	Credentials string    `json:"credentials"`
	Ingress     []Ingress `json:"ingress"`
	Autostart   bool      `json:"autostart"`
	CreatedAt   time.Time `json:"created_at"`
}

type Manifest struct {
	Version int      `json:"version"`
	Tunnels []Tunnel `json:"tunnels"`
}

type manifestStore struct {
	mu   sync.Mutex
	path string
	m    Manifest
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)
var hostRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
var svcRe = regexp.MustCompile(`^(https?|tcp|ssh|rdp)://[^\s]+$`)

func loadManifest(path string) (*manifestStore, error) {
	s := &manifestStore{path: path, m: Manifest{Version: 1}}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(data, &s.m); err != nil {
		return nil, fmt.Errorf("manifest %s: %w", path, err)
	}
	if s.m.Version == 0 {
		s.m.Version = 1
	}
	// The manifest may be edited by hand (see README). Validate before the
	// values reach shell scripts, paths and YAML.
	for _, t := range s.m.Tunnels {
		if err := validateTunnelName(t.Name); err != nil {
			return nil, fmt.Errorf("manifest %s: туннель %q: %w", path, t.Name, err)
		}
		if err := validateIngress(t.Ingress); err != nil {
			return nil, fmt.Errorf("manifest %s: туннель %q: %w", path, t.Name, err)
		}
		if uuidRe.FindString(t.UUID) != t.UUID {
			return nil, fmt.Errorf("manifest %s: туннель %q: uuid %q не похож на UUID Cloudflare", path, t.Name, t.UUID)
		}
		if !filepath.IsAbs(t.Credentials) || strings.ContainsAny(t.Credentials, " \t\r\n\"'") {
			return nil, fmt.Errorf("manifest %s: туннель %q: credentials %q — нужен абсолютный путь без пробелов и кавычек", path, t.Name, t.Credentials)
		}
	}
	return s, nil
}

func (s *manifestStore) save() error {
	data, err := json.MarshalIndent(s.m, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path, append(data, '\n'), 0o600)
}

func (s *manifestStore) List() []Tunnel {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Tunnel, len(s.m.Tunnels))
	copy(out, s.m.Tunnels)
	return out
}

func (s *manifestStore) Get(name string) (Tunnel, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.m.Tunnels {
		if t.Name == name {
			return t, true
		}
	}
	return Tunnel{}, false
}

func (s *manifestStore) Upsert(t Tunnel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.m.Tunnels {
		if s.m.Tunnels[i].Name == t.Name {
			s.m.Tunnels[i] = t
			return s.save()
		}
	}
	s.m.Tunnels = append(s.m.Tunnels, t)
	return s.save()
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

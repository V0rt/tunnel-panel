package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateTunnelName(t *testing.T) {
	valid := []string{"a", "app", "my-tunnel", "a1-b2", strings31()}
	for _, name := range valid {
		if err := validateTunnelName(name); err != nil {
			t.Errorf("%q rejected: %v", name, err)
		}
	}
	invalid := []string{"", "-a", "My_Tunnel", "with space", "UPPER", strings32()}
	for _, name := range invalid {
		if err := validateTunnelName(name); err == nil {
			t.Errorf("%q accepted, want error", name)
		}
	}
}

func strings31() string { return "a" + repeat('b', 30) }
func strings32() string { return "a" + repeat('b', 31) }

func repeat(c byte, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = c
	}
	return string(b)
}

func TestValidateIngress(t *testing.T) {
	if err := validateIngress(nil); err != nil {
		t.Fatalf("empty ingress rejected: %v", err)
	}
	ok := []Ingress{
		{Hostname: "app.example.com", Service: "http://192.168.1.50:8080"},
		{Hostname: "ssh.example.com", Service: "ssh://192.168.1.50:22"},
	}
	if err := validateIngress(ok); err != nil {
		t.Fatalf("valid ingress rejected: %v", err)
	}
	cases := [][]Ingress{
		{{Hostname: "", Service: "http://192.168.1.50:8080"}},
		{{Hostname: "app.example.com"}},
		{{Hostname: "app.example.com", Service: "192.168.1.50:8080"}},
		{{Hostname: "bad host", Service: "http://192.168.1.50:8080"}},
		{{Hostname: "app.example.com", Service: "http://a:1"}, {Hostname: "app.example.com", Service: "http://b:2"}},
	}
	for i, in := range cases {
		if err := validateIngress(in); err == nil {
			t.Errorf("case %d accepted, want error", i)
		}
	}
}

func TestLoadManifestRejectsInvalidEntry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	bad := `{"version":1,"tunnels":[{"name":"Bad_Name","uuid":"00000000-0000-0000-0000-000000000000"}]}`
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadManifest(path); err == nil {
		t.Fatal("manifest with invalid tunnel name was accepted")
	}

	badUUID := `{"version":1,"tunnels":[{"name":"app","uuid":"not-a-uuid","credentials":"/opt/c.json"}]}`
	if err := os.WriteFile(path, []byte(badUUID), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadManifest(path); err == nil {
		t.Fatal("manifest with invalid uuid was accepted")
	}

	badCreds := `{"version":1,"tunnels":[{"name":"app","uuid":"00000000-0000-0000-0000-000000000000","credentials":"relative\npath: x"}]}`
	if err := os.WriteFile(path, []byte(badCreds), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadManifest(path); err == nil {
		t.Fatal("manifest with relative credentials path was accepted")
	}

	good := `{"version":1,"tunnels":[{"name":"app","uuid":"00000000-0000-0000-0000-000000000000","credentials":"/opt/etc/cloudflared/.cloudflared/00000000-0000-0000-0000-000000000000.json","ingress":[],"autostart":false}]}`
	if err := os.WriteFile(path, []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := loadManifest(path)
	if err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	if _, ok := s.Get("app"); !ok {
		t.Fatal("tunnel not loaded")
	}
}

func TestLoadManifestMissingIsEmpty(t *testing.T) {
	s, err := loadManifest(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil {
		t.Fatalf("missing manifest: %v", err)
	}
	if len(s.List()) != 0 {
		t.Fatal("missing manifest did not start empty")
	}
}

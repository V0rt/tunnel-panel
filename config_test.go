package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadConfigDefaults(t *testing.T) {
	c, err := LoadConfig(filepath.Join(t.TempDir(), "absent.conf"))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if c.Addr != "192.168.1.1:8080" || c.SessionTTL != 12*time.Hour || c.CookieSecure {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestLoadConfigOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "panel.conf")
	body := "# comment\naddr=127.0.0.1:9000\nsession_ttl_hours=3\ncookie_secure=true\nunknown=ignored\nsession_ttl_hours=0\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if c.Addr != "127.0.0.1:9000" {
		t.Fatalf("addr = %q", c.Addr)
	}
	if c.SessionTTL != 3*time.Hour {
		t.Fatalf("session ttl = %v, want 3h (0 must be ignored)", c.SessionTTL)
	}
	if !c.CookieSecure {
		t.Fatal("cookie_secure not parsed")
	}
}

func TestConfigSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "panel.conf")
	c := defaultConfig()
	c.Addr = "10.0.0.1:8081"
	c.SessionTTL = 6 * time.Hour
	c.CookieSecure = true
	c.SetPasswordHash("pbkdf2-sha256$1$c2FsdA$a2V5")
	if err := c.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %v, want 0600", fi.Mode().Perm())
	}
	back, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if back.Addr != c.Addr || back.SessionTTL != c.SessionTTL || !back.CookieSecure {
		t.Fatalf("round trip mismatch: %+v", back)
	}
	if back.PasswordHashValue() != c.PasswordHashValue() {
		t.Fatal("password hash not preserved")
	}
}

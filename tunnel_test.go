package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testConfig(t *testing.T) *Config {
	t.Helper()
	dir := t.TempDir()
	c := defaultConfig()
	c.StateDir = filepath.Join(dir, "state")
	c.PidDir = filepath.Join(dir, "run")
	c.LogDir = filepath.Join(dir, "log")
	c.InitDir = filepath.Join(dir, "init.d")
	c.Cloudflared = "/opt/home/cloudflared"
	if err := ensureDirs(c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSyncTunnelRespectsAutostart(t *testing.T) {
	c := testConfig(t)
	tun := Tunnel{
		Name:      "app",
		UUID:      "11111111-1111-1111-1111-111111111111",
		Ingress:   []Ingress{{Hostname: "app.example.com", Service: "http://192.168.1.50:8080"}},
		Autostart: true,
	}
	if err := c.SyncTunnel(tun); err != nil {
		t.Fatalf("SyncTunnel: %v", err)
	}
	run := c.tunnelRunScript(tun.Name)
	data, err := os.ReadFile(run)
	if err != nil {
		t.Fatalf("run.sh missing: %v", err)
	}
	if !strings.Contains(string(data), "4194304") {
		t.Fatal("script does not rotate an oversized log")
	}
	if fi, err := os.Stat(run); err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatalf("run.sh mode: %v %v", fi, err)
	}
	if _, err := os.Stat(c.tunnelConf(tun.Name)); err != nil {
		t.Fatalf("config.yml missing: %v", err)
	}
	boot := c.tunnelScript(tun.Name)
	if data, err := os.ReadFile(boot); err != nil || !strings.Contains(string(data), run) {
		t.Fatalf("boot script missing or does not exec run.sh: %v", err)
	}

	tun.Autostart = false
	if err := c.SyncTunnel(tun); err != nil {
		t.Fatalf("SyncTunnel without autostart: %v", err)
	}
	if _, err := os.Stat(boot); !os.IsNotExist(err) {
		t.Fatalf("boot script still present: %v", err)
	}
	if _, err := os.Stat(run); err != nil {
		t.Fatalf("run.sh removed with autostart: %v", err)
	}
	if _, err := os.Stat(c.tunnelConf(tun.Name)); err != nil {
		t.Fatalf("config.yml removed with autostart: %v", err)
	}
}

func TestSyncTunnelEmptyIngressGetsCatchAll(t *testing.T) {
	c := testConfig(t)
	tun := Tunnel{Name: "empty", UUID: "22222222-2222-2222-2222-222222222222", Autostart: true}
	if err := c.SyncTunnel(tun); err != nil {
		t.Fatalf("SyncTunnel: %v", err)
	}
	data, err := os.ReadFile(c.tunnelConf(tun.Name))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "http_status:404") {
		t.Fatalf("config.yml without catch-all:\n%s", data)
	}
}

func TestLogTail(t *testing.T) {
	c := testConfig(t)
	path := c.tunnelLog("app")
	var b strings.Builder
	for i := 0; i < 500; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	tail := c.LogTail("app", 50)
	if len(tail) != 50 {
		t.Fatalf("got %d lines, want 50", len(tail))
	}
	if tail[len(tail)-1] != "line 499" {
		t.Fatalf("last line = %q", tail[len(tail)-1])
	}

	if got := c.LogTail("app", -1); len(got) != 300 {
		t.Fatalf("negative lines: got %d, want default 300", len(got))
	}
	if got := c.LogTail("absent", 10); len(got) != 0 {
		t.Fatalf("missing log: got %d lines", len(got))
	}
}

func TestCountConnsCachesBySize(t *testing.T) {
	c := testConfig(t)
	path := c.tunnelLog("app")
	content := "old noise\nRegistered tunnel connection\n" +
		"=== 2026-01-01T00:00:00+0000 start ===\n" +
		"Registered tunnel connection\nRegistered tunnel connection\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := c.countConns("app"); got != 2 {
		t.Fatalf("countConns = %d, want 2 (only after the start marker)", got)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("Registered tunnel connection\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if got := c.countConns("app"); got != 3 {
		t.Fatalf("countConns after append = %d, want 3", got)
	}
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	if got := c.countConns("app"); got != 0 {
		t.Fatalf("countConns after truncate = %d, want 0", got)
	}
}

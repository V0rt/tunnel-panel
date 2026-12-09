package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config is a flat key=value file at /opt/etc/tunnel-panel/tunnel-panel.conf.
type Config struct {
	Addr         string
	PasswordHash string
	Cloudflared  string
	Home         string // HOME for cloudflared; credentials land in $Home/.cloudflared
	OriginCert   string // cert.pem for tunnel create / route dns
	StateDir     string
	PidDir       string
	LogDir       string
	InitDir      string
	SessionTTL   time.Duration
	CookieSecure bool // Secure-флаг cookie; при HTTPS включается автоматически

	mu sync.RWMutex // защищает PasswordHash

	connMu sync.Mutex
	conns  map[string]connCache
}

// connCache avoids re-reading a whole tunnel log on every state poll.
type connCache struct {
	size  int64
	count int
}

func (c *Config) PasswordHashValue() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.PasswordHash
}

func (c *Config) SetPasswordHash(h string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.PasswordHash = h
}

func defaultConfig() *Config {
	return &Config{
		Addr:        "192.168.1.1:8080",
		Cloudflared: "/opt/home/cloudflared",
		Home:        "/opt/etc/cloudflared",
		OriginCert:  "/opt/etc/cloudflared/cert.pem",
		StateDir:    "/opt/etc/tunnel-panel",
		PidDir:      "/opt/var/run",
		LogDir:      "/opt/var/log",
		InitDir:     "/opt/etc/init.d",
		SessionTTL:  12 * time.Hour,
		conns:       map[string]connCache{},
	}
}

func LoadConfig(path string) (*Config, error) {
	c := defaultConfig()
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return c, nil // first start: defaults, caller writes the file
		}
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "addr":
			c.Addr = v
		case "password_hash":
			c.PasswordHash = v
		case "cloudflared":
			c.Cloudflared = v
		case "home":
			c.Home = v
		case "origin_cert":
			c.OriginCert = v
		case "state_dir":
			c.StateDir = v
		case "pid_dir":
			c.PidDir = v
		case "log_dir":
			c.LogDir = v
		case "init_dir":
			c.InitDir = v
		case "session_ttl_hours":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				c.SessionTTL = time.Duration(n) * time.Hour
			}
		case "cookie_secure":
			switch strings.ToLower(v) {
			case "1", "true", "yes", "on":
				c.CookieSecure = true
			case "0", "false", "no", "off":
				c.CookieSecure = false
			}
		}
	}
	return c, sc.Err()
}

func (c *Config) Save(path string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# tunnel-panel config — generated %s\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(&b, "addr=%s\n", c.Addr)
	fmt.Fprintf(&b, "password_hash=%s\n", c.PasswordHashValue())
	fmt.Fprintf(&b, "cloudflared=%s\n", c.Cloudflared)
	fmt.Fprintf(&b, "home=%s\n", c.Home)
	fmt.Fprintf(&b, "origin_cert=%s\n", c.OriginCert)
	fmt.Fprintf(&b, "state_dir=%s\n", c.StateDir)
	fmt.Fprintf(&b, "pid_dir=%s\n", c.PidDir)
	fmt.Fprintf(&b, "log_dir=%s\n", c.LogDir)
	fmt.Fprintf(&b, "init_dir=%s\n", c.InitDir)
	fmt.Fprintf(&b, "session_ttl_hours=%d\n", int(c.SessionTTL.Hours()))
	if c.CookieSecure {
		fmt.Fprintf(&b, "cookie_secure=true\n")
	}
	return writeFileAtomic(path, []byte(b.String()), 0o600)
}

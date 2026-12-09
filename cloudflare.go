package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var uuidRe = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// cfRun runs a cloudflared management command. Management commands authenticate
// through the origin certificate, not through tunnel credentials.
func (c *Config) cfRun(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Cloudflared, args...)
	cmd.Env = append(os.Environ(),
		"TUNNEL_ORIGIN_CERT="+c.OriginCert,
		"HOME="+c.Home,
	)
	cmd.Dir = filepath.Dir(c.Cloudflared)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

var (
	versionMu  sync.Mutex
	versionStr string
)

// Version is memoized, but a failed probe is not: a timeout during boot must
// not pin "неизвестно" for the whole lifetime of the panel.
// versionText убирает дублирующий префикс: `cloudflared --version` печатает
// `cloudflared version 2026.12.0 (built ...)`, а в шапке панели уже стоит
// подпись `cloudflared`.
func versionText(out string) string {
	return strings.TrimPrefix(strings.TrimSpace(out), "cloudflared ")
}

func (c *Config) Version() string {
	versionMu.Lock()
	defer versionMu.Unlock()
	if versionStr != "" {
		return versionStr
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, c.Cloudflared, "--version").CombinedOutput()
	if err != nil {
		return "неизвестно"
	}
	versionStr = versionText(string(out))
	if versionStr == "" {
		return "неизвестно"
	}
	return versionStr
}

func clip(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 600 {
		return "…" + s[len(s)-600:]
	}
	return s
}

func (c *Config) CreateTunnel(name string) (Tunnel, error) {
	out, err := c.cfRun("tunnel", "create", name)
	if err != nil {
		return Tunnel{}, fmt.Errorf("cloudflared tunnel create: %s", clip(out))
	}
	uuid := uuidRe.FindString(out)
	if uuid == "" {
		return Tunnel{}, fmt.Errorf("UUID не найден в выводе: %s", clip(out))
	}
	cred := filepath.Join(c.Home, ".cloudflared", uuid+".json")
	if _, err := os.Stat(cred); err != nil {
		// The tunnel already exists in Cloudflare; without the manifest it
		// would be unreachable from the panel, so try to undo the create.
		note := "; удалите вручную: cloudflared tunnel delete " + uuid
		if derr := c.DeleteTunnel(uuid); derr == nil {
			note = "; туннель удалён из Cloudflare"
		}
		return Tunnel{}, fmt.Errorf("credentials не появились: %s%s", cred, note)
	}
	return Tunnel{
		Name:        name,
		UUID:        uuid,
		Credentials: cred,
		Autostart:   true,
		CreatedAt:   time.Now().UTC(),
	}, nil
}

// RouteDNS creates the CNAME. An existing record pointing at the tunnel is not
// an error: cloudflared refuses to overwrite, and we keep the record as is.
// DeleteTunnel removes a tunnel from Cloudflare. It compensates for creates
// that cannot be recorded in the manifest, so they do not become orphans.
func (c *Config) DeleteTunnel(uuid string) error {
	out, err := c.cfRun("tunnel", "delete", "-f", uuid)
	if err != nil {
		return fmt.Errorf("tunnel delete: %s", clip(out))
	}
	return nil
}

func (c *Config) RouteDNS(name, hostname string) (warning string, err error) {
	out, err := c.cfRun("tunnel", "route", "dns", name, hostname)
	if err == nil {
		return "", nil
	}
	low := strings.ToLower(out)
	if strings.Contains(low, "already exists") || strings.Contains(low, "already configured") {
		return fmt.Sprintf("%s: DNS-запись уже существует, оставлена как есть", hostname), nil
	}
	return "", fmt.Errorf("route dns %s: %s", hostname, clip(out))
}

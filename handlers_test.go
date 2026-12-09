package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// withGlobals sets the package-level state handlers rely on and restores it
// afterwards, so tests do not leak into each other.
func withGlobals(t *testing.T) *Config {
	t.Helper()
	dir := t.TempDir()
	c, err := LoadConfig(filepath.Join(dir, "missing.conf"))
	if err != nil {
		t.Fatal(err)
	}
	c.StateDir = filepath.Join(dir, "state")
	c.PidDir = filepath.Join(dir, "run")
	c.LogDir = filepath.Join(dir, "log")
	c.InitDir = filepath.Join(dir, "init.d")
	if err := ensureDirs(c); err != nil {
		t.Fatal(err)
	}
	m, err := loadManifest(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	oldCfg, oldMf, oldSessions, oldAppLog, oldRoute := cfg, mf, sessions, appLog, routeDNS
	oldLimiter, oldConfPath := limiter, confPath
	t.Cleanup(func() {
		cfg, mf, sessions, appLog, routeDNS = oldCfg, oldMf, oldSessions, oldAppLog, oldRoute
		limiter, confPath = oldLimiter, oldConfPath
	})
	hash, _ := HashPassword("old-password")
	c.SetPasswordHash(hash)
	cfg = c
	mf = m
	sessions = newSessionStore(time.Hour)
	appLog = newAppLogger(filepath.Join(dir, "app.log"))
	p := filepath.Join(dir, "panel.conf")
	confPath = &p
	return c
}

func postJSON(h http.HandlerFunc, target, body, csrf string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func TestRouteHostnamesOnlyNew(t *testing.T) {
	withGlobals(t)
	var called []string
	routeDNS = func(name, hostname string) (string, error) {
		called = append(called, hostname)
		return "", nil
	}
	old := []Ingress{{Hostname: "a.example.com"}, {Hostname: "old.example.com"}}
	cur := []Ingress{{Hostname: "a.example.com"}, {Hostname: "b.example.com"}}
	warnings := routeHostnames("app", old, cur)
	if len(warnings) != 0 {
		t.Fatalf("warnings: %v", warnings)
	}
	if len(called) != 1 || called[0] != "b.example.com" {
		t.Fatalf("DNS was routed for %v, want only b.example.com", called)
	}
}

func TestRouteHostnamesReportsFailures(t *testing.T) {
	withGlobals(t)
	routeDNS = func(name, hostname string) (string, error) {
		return "", io.ErrUnexpectedEOF
	}
	warnings := routeHostnames("app", nil, []Ingress{{Hostname: "b.example.com"}})
	if len(warnings) != 1 || !strings.Contains(warnings[0], "b.example.com") {
		t.Fatalf("warnings = %v, want one entry for b.example.com", warnings)
	}
}

func TestCreateValidationHappensBeforeCloudflare(t *testing.T) {
	withGlobals(t)
	// cfg.Cloudflared points nowhere: reaching Cloudflare would fail the test
	// differently, but the handler must not even try.
	cases := []struct{ name, body string }{
		{"bad-name", `{"name":"Bad_Name","hostname":"a.example.com","service":"http://192.168.1.5:80"}`},
		{"bad-host", `{"name":"app","hostname":"http://not-a-host","service":"http://192.168.1.5:80"}`},
		{"bad-service", `{"name":"app","hostname":"a.example.com","service":"javascript:alert(1)"}`},
		{"half-rule", `{"name":"app","hostname":"a.example.com"}`},
	}
	for _, tc := range cases {
		rec := postJSON(handleCreate, "/api/tunnel/create", tc.body, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: code = %d, want 400 (%s)", tc.name, rec.Code, rec.Body.String())
		}
	}
	if list := mf.List(); len(list) != 0 {
		t.Fatalf("manifest changed on rejected create: %+v", list)
	}
}

func TestAPIRequiresSessionAndCSRF(t *testing.T) {
	withGlobals(t)
	req := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	rec := httptest.NewRecorder()
	handleAPI(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session: code = %d, want 401", rec.Code)
	}

	s := sessions.Create()
	req = httptest.NewRequest(http.MethodPost, "/api/tunnel/start", strings.NewReader(`{"name":"app"}`))
	req.AddCookie(&http.Cookie{Name: "tp_session", Value: s.Token})
	rec = httptest.NewRecorder()
	handleAPI(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("no CSRF: code = %d, want 403", rec.Code)
	}
}

func TestLogoutOnlyPostAndCSRF(t *testing.T) {
	withGlobals(t)
	s := sessions.Create()
	req := httptest.NewRequest(http.MethodGet, "/logout", nil)
	req.AddCookie(&http.Cookie{Name: "tp_session", Value: s.Token})
	rec := httptest.NewRecorder()
	handleLogout(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET logout: code = %d, want 405", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/logout", nil)
	req.AddCookie(&http.Cookie{Name: "tp_session", Value: s.Token})
	rec = httptest.NewRecorder()
	handleLogout(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST logout without CSRF: code = %d, want 403", rec.Code)
	}
	if sessions.Get(s.Token) == nil {
		t.Fatal("session was deleted on a rejected logout")
	}

	req = httptest.NewRequest(http.MethodPost, "/logout", nil)
	req.AddCookie(&http.Cookie{Name: "tp_session", Value: s.Token})
	req.Header.Set("X-CSRF-Token", s.CSRF)
	rec = httptest.NewRecorder()
	handleLogout(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST logout: code = %d, want 303", rec.Code)
	}
	if sessions.Get(s.Token) != nil {
		t.Fatal("session survived logout")
	}
}

func TestPasswordChangeRequiresCurrentAndClearsOtherSessions(t *testing.T) {
	c := withGlobals(t)
	me := sessions.Create()
	other := sessions.Create()

	rec := postJSON(func(w http.ResponseWriter, r *http.Request) {
		handlePassword(w, r, me)
	}, "/api/password", `{"current_password":"wrong","password":"new-password"}`, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong current password: code = %d, want 400", rec.Code)
	}
	if !VerifyPassword(c.PasswordHashValue(), "old-password") {
		t.Fatal("password changed despite rejection")
	}

	rec = postJSON(func(w http.ResponseWriter, r *http.Request) {
		handlePassword(w, r, me)
	}, "/api/password", `{"current_password":"old-password","password":"new-password"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("valid change: code = %d, body %s", rec.Code, rec.Body.String())
	}
	if !VerifyPassword(c.PasswordHashValue(), "new-password") {
		t.Fatal("new password not stored")
	}
	if sessions.Get(me.Token) == nil {
		t.Fatal("current session was cleared")
	}
	if sessions.Get(other.Token) != nil {
		t.Fatal("other session survived the password change")
	}

	reloaded, err := LoadConfig(*confPath)
	if err != nil {
		t.Fatalf("saved config unreadable: %v", err)
	}
	if !VerifyPassword(reloaded.PasswordHashValue(), "new-password") {
		t.Fatal("saved config does not hold the new password hash")
	}
	fi, err := os.Stat(*confPath)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %o, want 600", fi.Mode().Perm())
	}
}

func TestSecurityHeaders(t *testing.T) {
	rec := httptest.NewRecorder()
	securityMW(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	h := rec.Header()
	for _, k := range []string{"Content-Security-Policy", "X-Frame-Options", "X-Content-Type-Options", "Referrer-Policy"} {
		if h.Get(k) == "" {
			t.Fatalf("%s header missing", k)
		}
	}
	if !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("CSP: %q", h.Get("Content-Security-Policy"))
	}
}

func TestRunScriptTracksProcessesByConfig(t *testing.T) {
	c := testConfig(t)
	tun := Tunnel{
		Name:        "app",
		UUID:        "11111111-1111-1111-1111-111111111111",
		Credentials: "/opt/etc/cloudflared/.cloudflared/11111111-1111-1111-1111-111111111111.json",
	}
	if err := c.SyncTunnel(tun); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(c.tunnelRunScript(tun.Name))
	if err != nil {
		t.Fatal(err)
	}
	script := string(data)
	for _, want := range []string{"/proc/[0-9]*", "running_pids", `grep -qa -F "$CONFIG"`} {
		if !strings.Contains(script, want) {
			t.Fatalf("run.sh does not contain %q", want)
		}
	}
	if strings.Contains(script, `[ -f "$PIDFILE" ] || return 1`) {
		t.Fatal("run.sh still trusts the pidfile for liveness")
	}
}

func TestLoginRateLimitAndCookie(t *testing.T) {
	withGlobals(t)
	limiter = newLoginLimiter()
	login := func(password string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("password="+password))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		handleLogin(rec, req)
		return rec
	}
	for i := 0; i < 6; i++ {
		if loc := login("wrong").Header().Get("Location"); loc != "/login?error=1" {
			t.Fatalf("attempt %d: location = %q", i, loc)
		}
	}
	if loc := login("old-password").Header().Get("Location"); loc != "/login?error=1" {
		t.Fatalf("blocked login went through: %q", loc)
	}

	limiter = newLoginLimiter()
	rec := login("old-password")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("login: code %d loc %q", rec.Code, rec.Header().Get("Location"))
	}
	cookie := rec.Header().Get("Set-Cookie")
	for _, want := range []string{"tp_session=", "HttpOnly", "SameSite=Strict"} {
		if !strings.Contains(cookie, want) {
			t.Fatalf("cookie %q lacks %q", cookie, want)
		}
	}
	if strings.Contains(cookie, "Secure") {
		t.Fatalf("cookie over plain http must not be Secure: %q", cookie)
	}
}

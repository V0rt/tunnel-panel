package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	// createMu serializes "check the manifest, create in Cloudflare, save":
	// two parallel creates with one name would leave the first as an orphan.
	createMu sync.Mutex
	// tunnelLocks serializes start/stop/restart, ingress saves and autostart
	// toggles per tunnel: check-then-act in run.sh otherwise yields two
	// cloudflared processes per tunnel.
	tunnelLocks sync.Map // name -> *sync.Mutex
	// routeDNS is swappable in tests.
	routeDNS = func(name, hostname string) (string, error) {
		return cfg.RouteDNS(name, hostname)
	}
)

// lockTunnel returns an unlock function for the given tunnel name.
func lockTunnel(name string) func() {
	v, _ := tunnelLocks.LoadOrStore(name, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

type tunnelState struct {
	Name      string    `json:"name"`
	UUID      string    `json:"uuid"`
	Running   bool      `json:"running"`
	PID       int       `json:"pid"`
	UptimeSec int64     `json:"uptime_sec"`
	Conns     int       `json:"conns"`
	Autostart bool      `json:"autostart"`
	Ingress   []Ingress `json:"ingress"`
	LastLog   []string  `json:"last_log"`
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func apiErr(w http.ResponseWriter, code int, format string, a ...any) {
	writeJSON(w, code, map[string]string{"error": fmt.Sprintf(format, a...)})
}

func decodeJSON(r *http.Request, dst any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return err
	}
	if len(body) == 0 {
		return fmt.Errorf("пустой запрос")
	}
	return json.Unmarshal(body, dst)
}

func currentSession(r *http.Request) *session {
	c, err := r.Cookie("tp_session")
	if err != nil {
		return nil
	}
	return sessions.Get(c.Value)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// cookieSecure sets the Secure flag when the panel is reached over TLS or the
// config asks for it explicitly.
func cookieSecure(r *http.Request) bool {
	return cfg.CookieSecure || r.TLS != nil
}

func handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if currentSession(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	serveAsset(w, "login.html")
}

func handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	ip := clientIP(r)
	if limiter.Blocked(ip) {
		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
		return
	}
	if !VerifyPassword(cfg.PasswordHashValue(), r.PostFormValue("password")) {
		log.Printf("login failed from %s", ip)
		limiter.Fail(ip)
		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
		return
	}
	limiter.Success(ip)
	s := sessions.Create()
	http.SetCookie(w, &http.Cookie{
		Name:     "tp_session",
		Value:    s.Token,
		Path:     "/",
		HttpOnly: true,
		Secure:   cookieSecure(r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(cfg.SessionTTL.Seconds()),
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "только POST", http.StatusMethodNotAllowed)
		return
	}
	s := currentSession(r)
	if s == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if r.Header.Get("X-CSRF-Token") != s.CSRF {
		http.Error(w, "неверный CSRF-токен, обновите страницу", http.StatusForbidden)
		return
	}
	sessions.Delete(s.Token)
	http.SetCookie(w, &http.Cookie{
		Name:     "tp_session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   cookieSecure(r),
		SameSite: http.SameSiteStrictMode,
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if currentSession(r) == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	serveAsset(w, "index.html")
}

func serveAsset(w http.ResponseWriter, name string) {
	data, err := webAssets.ReadFile("web/" + name)
	if err != nil {
		http.NotFound(w, nil)
		return
	}
	switch {
	case strings.HasSuffix(name, ".html"):
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case strings.HasSuffix(name, ".js"):
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case strings.HasSuffix(name, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	}
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func handleAPI(w http.ResponseWriter, r *http.Request) {
	s := currentSession(r)
	if s == nil {
		apiErr(w, http.StatusUnauthorized, "не авторизован")
		return
	}
	if r.Method == http.MethodPost && r.Header.Get("X-CSRF-Token") != s.CSRF {
		apiErr(w, http.StatusForbidden, "неверный CSRF-токен, обновите страницу")
		return
	}
	switch r.URL.Path {
	case "/api/state":
		handleState(w, r, s)
	case "/api/log":
		handleLog(w, r)
	case "/api/tunnel/start", "/api/tunnel/stop", "/api/tunnel/restart":
		handleTunnelAction(w, r, strings.TrimPrefix(r.URL.Path, "/api/tunnel/"))
	case "/api/tunnel/autostart":
		handleAutostart(w, r)
	case "/api/tunnel/ingress":
		handleIngress(w, r)
	case "/api/tunnel/create":
		handleCreate(w, r)
	case "/api/password":
		handlePassword(w, r, s)
	default:
		apiErr(w, http.StatusNotFound, "неизвестный метод API")
	}
}

func handleState(w http.ResponseWriter, r *http.Request, s *session) {
	if r.Method != http.MethodGet {
		apiErr(w, http.StatusMethodNotAllowed, "только GET")
		return
	}
	list := mf.List()
	out := struct {
		Cloudflared map[string]string `json:"cloudflared"`
		CSRF        string            `json:"csrf"`
		Tunnels     []tunnelState     `json:"tunnels"`
	}{
		Cloudflared: map[string]string{"version": cfg.Version()},
		CSRF:        s.CSRF,
		Tunnels:     make([]tunnelState, 0, len(list)),
	}
	for _, t := range list {
		st := cfg.Status(t.Name)
		ing := t.Ingress
		if ing == nil {
			ing = []Ingress{}
		}
		out.Tunnels = append(out.Tunnels, tunnelState{
			Name:      t.Name,
			UUID:      t.UUID,
			Running:   st.Running,
			PID:       st.PID,
			UptimeSec: st.UptimeSec,
			Conns:     st.Conns,
			Autostart: t.Autostart,
			Ingress:   ing,
			LastLog:   cfg.LogTail(t.Name, 40),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func handleLog(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if _, ok := mf.Get(name); !ok {
		apiErr(w, http.StatusNotFound, "туннель %q не найден", name)
		return
	}
	lines := 300
	fmt.Sscanf(r.URL.Query().Get("lines"), "%d", &lines)
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "log": cfg.LogTail(name, lines)})
}

func handleTunnelAction(w http.ResponseWriter, r *http.Request, action string) {
	if r.Method != http.MethodPost {
		apiErr(w, http.StatusMethodNotAllowed, "только POST")
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		apiErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	t, ok := mf.Get(body.Name)
	if !ok {
		apiErr(w, http.StatusNotFound, "туннель %q не найден", body.Name)
		return
	}
	unlock := lockTunnel(t.Name)
	defer unlock()
	if err := cfg.SyncTunnel(t); err != nil {
		apiErr(w, http.StatusInternalServerError, "не удалось записать конфиг: %v", err)
		return
	}
	out, err := cfg.RunScript(t.Name, action)
	if err != nil {
		apiErr(w, http.StatusInternalServerError, "%s: %v", strings.TrimSpace(out), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": out})
}

func handleAutostart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiErr(w, http.StatusMethodNotAllowed, "только POST")
		return
	}
	var body struct {
		Name      string `json:"name"`
		Autostart bool   `json:"autostart"`
	}
	if err := decodeJSON(r, &body); err != nil {
		apiErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	unlock := lockTunnel(body.Name)
	defer unlock()
	t, ok := mf.Get(body.Name)
	if !ok {
		apiErr(w, http.StatusNotFound, "туннель %q не найден", body.Name)
		return
	}
	t.Autostart = body.Autostart
	if err := mf.Upsert(t); err != nil {
		apiErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	// SyncTunnel создаёт init-скрипт при autostart и удаляет его иначе.
	if err := cfg.SyncTunnel(t); err != nil {
		apiErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func handleIngress(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiErr(w, http.StatusMethodNotAllowed, "только POST")
		return
	}
	var body struct {
		Name    string    `json:"name"`
		Ingress []Ingress `json:"ingress"`
	}
	if err := decodeJSON(r, &body); err != nil {
		apiErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	if err := validateIngress(body.Ingress); err != nil {
		apiErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	unlock := lockTunnel(body.Name)
	defer unlock()
	// Re-read under the lock: another save may have changed the rules meanwhile.
	t, ok := mf.Get(body.Name)
	if !ok {
		apiErr(w, http.StatusNotFound, "туннель %q не найден", body.Name)
		return
	}
	old := t.Ingress
	t.Ingress = body.Ingress
	if err := mf.Upsert(t); err != nil {
		apiErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	if err := cfg.SyncTunnel(t); err != nil {
		apiErr(w, http.StatusInternalServerError, "конфиг не записан: %v", err)
		return
	}
	// Only new hostnames need a DNS record: re-routing existing ones on every
	// save means N slow cloudflared calls and a timeout under poor connectivity.
	warnings := routeHostnames(t.Name, old, body.Ingress)
	if cfg.Status(t.Name).Running {
		if out, err := cfg.RunScript(t.Name, "restart"); err != nil {
			warnings = append(warnings, fmt.Sprintf("конфиг обновлён, рестарт не удался: %s %v", strings.TrimSpace(out), err))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "warnings": warnings})
}

// routeHostnames creates DNS records for hostnames that did not exist before.
// Failures are reported as warnings: the manifest and config.yml are already
// written, so the user can retry by saving the routes again.
func routeHostnames(name string, old, cur []Ingress) []string {
	have := make(map[string]bool, len(old))
	for _, rule := range old {
		have[rule.Hostname] = true
	}
	var warnings []string
	for _, rule := range cur {
		if have[rule.Hostname] {
			continue
		}
		warn, err := routeDNS(name, rule.Hostname)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", rule.Hostname, err))
			continue
		}
		if warn != "" {
			warnings = append(warnings, warn)
		}
	}
	return warnings
}

func handleCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiErr(w, http.StatusMethodNotAllowed, "только POST")
		return
	}
	var body struct {
		Name     string `json:"name"`
		Hostname string `json:"hostname"`
		Service  string `json:"service"`
	}
	if err := decodeJSON(r, &body); err != nil {
		apiErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	if err := validateTunnelName(body.Name); err != nil {
		apiErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	// Validate before creating anything in Cloudflare: a rejected rule used to
	// leave an orphan tunnel that the panel did not know about.
	var ingress []Ingress
	switch {
	case body.Hostname == "" && body.Service == "":
		// tunnel without routes; answers 404 until rules are added
	case body.Hostname == "" || body.Service == "":
		apiErr(w, http.StatusBadRequest, "hostname и service указываются вместе")
		return
	default:
		ingress = []Ingress{{Hostname: body.Hostname, Service: body.Service}}
		if err := validateIngress(ingress); err != nil {
			apiErr(w, http.StatusBadRequest, "%v", err)
			return
		}
	}
	// Serialize the whole check → create → save sequence: creates take up to
	// 90s, and a second request with the same name would leave an orphan.
	createMu.Lock()
	defer createMu.Unlock()
	if _, exists := mf.Get(body.Name); exists {
		apiErr(w, http.StatusConflict, "туннель %q уже есть в панели", body.Name)
		return
	}
	t, err := cfg.CreateTunnel(body.Name)
	if err != nil {
		apiErr(w, http.StatusBadGateway, "%v", err)
		return
	}
	t.Ingress = ingress
	if err := mf.Upsert(t); err != nil {
		note := ""
		if derr := cfg.DeleteTunnel(t.UUID); derr == nil {
			note = "; туннель удалён из Cloudflare"
		} else {
			note = "; удалите вручную: cloudflared tunnel delete " + t.UUID
		}
		apiErr(w, http.StatusInternalServerError, "туннель создан (%s), но не записан в манифест: %v%s", t.UUID, err, note)
		return
	}
	if err := cfg.SyncTunnel(t); err != nil {
		apiErr(w, http.StatusInternalServerError, "туннель создан (%s), конфиг не записан: %v", t.UUID, err)
		return
	}
	var warnings []string
	warnings = append(warnings, routeHostnames(t.Name, nil, ingress)...)
	if out, err := cfg.RunScript(t.Name, "start"); err != nil {
		warnings = append(warnings, "запуск: "+strings.TrimSpace(out)+" "+err.Error())
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "uuid": t.UUID, "warnings": warnings})
}

func handlePassword(w http.ResponseWriter, r *http.Request, s *session) {
	if r.Method != http.MethodPost {
		apiErr(w, http.StatusMethodNotAllowed, "только POST")
		return
	}
	var body struct {
		CurrentPassword string `json:"current_password"`
		Password        string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		apiErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	if !VerifyPassword(cfg.PasswordHashValue(), body.CurrentPassword) {
		apiErr(w, http.StatusBadRequest, "текущий пароль неверен")
		return
	}
	if len(body.Password) < 8 {
		apiErr(w, http.StatusBadRequest, "новый пароль короче 8 символов")
		return
	}
	hash, err := HashPassword(body.Password)
	if err != nil {
		apiErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	old := cfg.PasswordHashValue()
	cfg.SetPasswordHash(hash)
	if err := cfg.Save(*confPath); err != nil {
		cfg.SetPasswordHash(old)
		apiErr(w, http.StatusInternalServerError, "не удалось сохранить конфиг: %v", err)
		return
	}
	sessions.ClearExcept(s.Token)
	appLog.Printf("пароль панели изменён, остальные сессии завершены")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// appLogger writes to stderr and a size-rotated file.
type appLogger struct {
	mu   sync.Mutex
	path string
	f    *os.File
	size int64
}

func newAppLogger(path string) *appLogger {
	l := &appLogger{path: path}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	l.open()
	return l
}

func (l *appLogger) open() {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	if fi, err := f.Stat(); err == nil {
		l.size = fi.Size()
	}
	l.f = f
}

func (l *appLogger) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil && l.size > 1<<20 {
		l.f.Close()
		_ = os.Rename(l.path, l.path+".1")
		l.open()
	}
	if l.f != nil {
		n, _ := l.f.Write(p)
		l.size += int64(n)
	}
	return os.Stderr.Write(p)
}

func (l *appLogger) Printf(format string, a ...any) {
	fmt.Fprintf(l, "%s %s\n", time.Now().Format("2006-01-02T15:04:05"), fmt.Sprintf(format, a...))
}

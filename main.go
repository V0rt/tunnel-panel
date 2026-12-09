package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

//go:embed web
var webAssets embed.FS

var (
	confPath = flag.String("config", "/opt/etc/tunnel-panel/tunnel-panel.conf", "путь к конфигу панели")
	syncOnly = flag.Bool("sync", false, "пересобрать config.yml и init-скрипты из манифеста и выйти")
	initConf = flag.Bool("init-config", false, "создать конфиг со случайным паролем (если его ещё нет)")
)

var (
	cfg      *Config
	mf       *manifestStore
	sessions *sessionStore
	limiter  *loginLimiter
	appLog   *appLogger
)

const panelVersion = "1.1.0"

func ensureDirs(c *Config) error {
	for _, d := range []string{c.StateDir, filepath.Join(c.StateDir, "tunnels"), c.PidDir, c.LogDir, c.InitDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	flag.Parse()

	var err error
	cfg, err = LoadConfig(*confPath)
	if err != nil {
		log.Fatalf("конфиг %s: %v", *confPath, err)
	}
	if err := ensureDirs(cfg); err != nil {
		log.Fatalf("каталоги: %v", err)
	}

	if *initConf {
		if cfg.PasswordHashValue() != "" {
			fmt.Println("config exists, password unchanged")
			return
		}
		pw := randToken(9)
		hash, err := HashPassword(pw)
		if err != nil {
			log.Fatal(err)
		}
		cfg.SetPasswordHash(hash)
		if err := cfg.Save(*confPath); err != nil {
			log.Fatalf("save %s: %v", *confPath, err)
		}
		fmt.Printf("password=%s\n", pw)
		return
	}

	if cfg.PasswordHashValue() == "" {
		pw := randToken(9)
		hash, err := HashPassword(pw)
		if err != nil {
			log.Fatal(err)
		}
		cfg.SetPasswordHash(hash)
		if err := cfg.Save(*confPath); err != nil {
			log.Fatalf("save %s: %v", *confPath, err)
		}
		fmt.Fprintf(os.Stderr, "INITIAL PASSWORD: %s\n", pw)
	}

	appLog = newAppLogger(filepath.Join(cfg.LogDir, "tunnel-panel.log"))
	log.SetOutput(appLog)

	mf, err = loadManifest(filepath.Join(cfg.StateDir, "manifest.json"))
	if err != nil {
		log.Fatalf("манифест: %v", err)
	}
	sessions = newSessionStore(cfg.SessionTTL)
	limiter = newLoginLimiter()

	if *syncOnly {
		for _, t := range mf.List() {
			if err := cfg.SyncTunnel(t); err != nil {
				log.Fatalf("%s: %v", t.Name, err)
			}
			log.Printf("synced %s (uuid %s, %d ingress)", t.Name, t.UUID, len(t.Ingress))
		}
		return
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			handleLogin(w, r)
			return
		}
		handleLoginPage(w, r)
	})
	mux.HandleFunc("/logout", handleLogout)
	mux.HandleFunc("/app.js", func(w http.ResponseWriter, r *http.Request) { serveAsset(w, "app.js") })
	mux.HandleFunc("/login.js", func(w http.ResponseWriter, r *http.Request) { serveAsset(w, "login.js") })
	mux.HandleFunc("/style.css", func(w http.ResponseWriter, r *http.Request) { serveAsset(w, "style.css") })
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("/api/", handleAPI)
	mux.HandleFunc("/", requireAuth(handleIndex))

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           recoverMW(logMW(securityMW(mux))),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
		<-sig
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	log.Printf("tunnel-panel %s: слушаю %s, cloudflared %s", panelVersion, cfg.Addr, cfg.Version())
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("listen: %v", err)
	}
}

func recoverMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic %s %s: %v", r.Method, r.URL.Path, rec)
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				http.Error(w, `{"error":"внутренняя ошибка"}`, http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// securityMW sets headers that are free on a LAN panel and block accidental
// framing, MIME sniffing and third-party loads.
func securityMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' data:; style-src 'self'; "+
				"script-src 'self'; connect-src 'self'; frame-ancestors 'none'; "+
				"base-uri 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

func logMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.Path) >= 4 && r.URL.Path[:4] == "/api" {
			log.Printf("%s %s %s", r.Method, r.URL.Path, clientIP(r))
		}
		next.ServeHTTP(w, r)
	})
}

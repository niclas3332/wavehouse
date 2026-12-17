// Command wavehouse is the server: web UI, REST API and background jobs.
//
//	wavehouse            start the server
//	wavehouse healthcheck  used by the Docker HEALTHCHECK
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/oauth2"

	"github.com/niclas3332/wavehouse/internal/audio"
	"github.com/niclas3332/wavehouse/internal/auth"
	"github.com/niclas3332/wavehouse/internal/bandcamp"
	"github.com/niclas3332/wavehouse/internal/cast"
	"github.com/niclas3332/wavehouse/internal/catalog"
	"github.com/niclas3332/wavehouse/internal/config"
	"github.com/niclas3332/wavehouse/internal/db"
	"github.com/niclas3332/wavehouse/internal/direct"
	"github.com/niclas3332/wavehouse/internal/events"
	"github.com/niclas3332/wavehouse/internal/httpapi"
	"github.com/niclas3332/wavehouse/internal/images"
	"github.com/niclas3332/wavehouse/internal/jobs"
	"github.com/niclas3332/wavehouse/internal/library"
	"github.com/niclas3332/wavehouse/internal/logbuf"
	"github.com/niclas3332/wavehouse/internal/lyrics"
	"github.com/niclas3332/wavehouse/internal/metrics"
	"github.com/niclas3332/wavehouse/internal/secret"
	"github.com/niclas3332/wavehouse/internal/soundcloud"
	"github.com/niclas3332/wavehouse/internal/sources"
	"github.com/niclas3332/wavehouse/internal/telemetry"
	"github.com/niclas3332/wavehouse/internal/ytdlp"
	"github.com/niclas3332/wavehouse/internal/ytmusic"
	"github.com/niclas3332/wavehouse/web"
)

// Version is set at build time (-ldflags "-X main.Version=...").
var Version = "dev"

// logs keeps the last warnings and errors for the admin's error log.
var logs *logbuf.Buffer

func main() {
	logs = logbuf.New(500)
	log := slog.New(logs.Handler(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	cfg := config.Load()
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if err := healthcheck(cfg); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx, cfg, log); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func serve(ctx context.Context, cfg *config.Config, log *slog.Logger) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	for _, d := range []string{cfg.DataDir, cfg.MediaDir, filepath.Join(cfg.DataDir, "tmp")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", d, err)
		}
	}
	// leftovers of interrupted downloads/uploads
	_ = os.RemoveAll(filepath.Join(cfg.DataDir, "tmp"))
	_ = os.MkdirAll(filepath.Join(cfg.DataDir, "tmp"), 0o700)

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	box := secret.New(cfg.AppSecret)
	authSvc := auth.New(pool, box, cfg.SecureCookies(), log)
	if err := authSvc.Bootstrap(ctx, cfg.AdminUsername, cfg.AdminPassword); err != nil {
		return fmt.Errorf("create admin: %w", err)
	}

	ytBin := prepareYtDlp(ctx, cfg, log)
	yt := ytdlp.New(ytBin, filepath.Join(cfg.DataDir, "tmp"))
	lib := &library.Service{Pool: pool, Box: box, DataDir: cfg.DataDir, MediaDir: cfg.MediaDir}
	broker := events.New()
	music := ytmusic.New()
	music.Region = cfg.YouTubeRegion
	tracker := direct.New(log)
	aubio, err := exec.LookPath(cfg.AubiotrackPath)
	if err != nil {
		log.Info("aubiotrack not found: songs get no BPM", "path", cfg.AubiotrackPath)
		aubio = ""
	}
	js := &jobs.Service{Cfg: cfg, Lib: lib, Yt: yt, Music: music, Audio: &audio.Tool{FFmpeg: cfg.FFmpegPath, FFprobe: cfg.FFprobePath, Aubiotrack: aubio},
		Events: broker, Log: log, Direct: tracker, Lyrics: lyrics.New()}
	if cfg.SpotifyEnabled() && cfg.BaseURL != "" {
		js.OAuth = &oauth2.Config{ClientID: cfg.SpotifyClientID, ClientSecret: cfg.SpotifyClientSecret,
			Endpoint: sources.SpotifyEndpoint, RedirectURL: cfg.SpotifyRedirectURI(), Scopes: sources.SpotifyScopes}
	}
	cat := &catalog.Service{Music: music, Bandcamp: bandcamp.New(), SoundCloud: soundcloud.New(), Yt: yt, Direct: tracker}
	js.Catalog = cat
	if err := js.Start(ctx, pool); err != nil {
		return fmt.Errorf("start jobs: %w", err)
	}

	mux := http.NewServeMux()
	api := &httpapi.API{Router: &httpapi.Router{Mux: mux, Auth: authSvc, Log: log}, Cfg: cfg, Auth: authSvc, Lib: lib,
		Jobs: js, Catalog: cat,
		Images: images.New(filepath.Join(cfg.DataDir, "cache", "images")), Direct: tracker,
		Yt: yt, Events: broker, Log: log, Logs: logs, Version: Version}
	if cfg.CastDevices {
		api.Cast = cast.NewManager(lib, broker, log, cfg.FFmpegPath, cfg.CastBaseURL, cfg.HTTPAddr, cfg.AppSecret)
		broker.Speakers = api.Cast.Registry.Devices
		api.Cast.Start(ctx)
	} else {
		log.Info("speakers off (CAST_DEVICES=false)")
	}
	api.Register()
	// no device is connected after a start: the one that still plays reports again
	if err := lib.ReleasePlayers(ctx); err != nil {
		log.Warn("releasing players failed", "err", err)
	}
	mux.Handle("GET /metrics", metrics.Handler(cfg.MetricsToken))
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		c, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := pool.Ping(c); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpapi.WriteJSON(w, http.StatusNotFound, &httpapi.Error{Code: "NOT_FOUND", Message: "unknown API route"})
	}))
	mux.Handle("/", spaHandler(web.Dist()))

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           securityHeaders(blockCrossOriginWrites(mux)),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go authSvc.Cleanup(ctx)
	if cfg.Telemetry {
		go telemetry.New(pool, Version, log).Run(ctx)
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.HTTPAddr, "base_url", cfg.BaseURL, "version", Version)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	if api.Cast != nil {
		api.Cast.Close()
	}
	_ = js.Stop(shutdownCtx)
	return nil
}

// prepareYtDlp returns the yt-dlp binary to use. With YTDLP_PATH inside the
// data directory, the binary shipped in the image (YTDLP_SEED) is copied
// there once, so "yt-dlp -U" can update it and the update survives restarts.
func prepareYtDlp(ctx context.Context, cfg *config.Config, log *slog.Logger) string {
	bin := cfg.YtDlpPath
	if bin == "" {
		return "yt-dlp"
	}
	if _, err := os.Stat(bin); errors.Is(err, os.ErrNotExist) {
		if seed := os.Getenv("YTDLP_SEED"); seed != "" {
			if err := copyFile(seed, bin, 0o755); err != nil {
				log.Warn("copy yt-dlp", "err", err)
				return seed
			}
		}
	}
	if cfg.YtDlpUpdate {
		go func() {
			c, cancel := context.WithTimeout(ctx, 3*time.Minute)
			defer cancel()
			out, err := ytdlp.New(bin, "").Update(c)
			if err != nil {
				log.Warn("yt-dlp update failed", "err", err, "output", out)
				return
			}
			log.Info("yt-dlp update", "output", lastLine(out))
		}()
	}
	return bin
}

func copyFile(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

// securityHeaders sets headers for every answer.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// blockCrossOriginWrites rejects changing API requests that a browser sends
// from another origin (the session cookie is SameSite=Lax).
func blockCrossOriginWrites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if strings.HasPrefix(r.URL.Path, "/api/") && !sameOrigin(r) {
				httpapi.WriteJSON(w, http.StatusForbidden, &httpapi.Error{Code: "CROSS_ORIGIN", Message: "request from another origin blocked"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func sameOrigin(r *http.Request) bool {
	if s := r.Header.Get("Sec-Fetch-Site"); s != "" {
		return s == "same-origin" || s == "none"
	}
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		return err == nil && u.Host != "" && strings.EqualFold(u.Host, r.Host)
	}
	return true
}

// spaHandler serves the web UI; unknown paths get index.html (client-side
// routing). Hashed assets are cached for a year, the rest is revalidated.
func spaHandler(dist fs.FS) http.Handler {
	files := http.FileServer(http.FS(dist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if st, err := fs.Stat(dist, p); err != nil || st.IsDir() {
			index, err := fs.ReadFile(dist, "index.html")
			if err != nil {
				http.Error(w, "web UI not built (cd web && npm run build)", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write(index)
			return
		}
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}

func healthcheck(cfg *config.Config) error {
	addr := cfg.HTTPAddr
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get("http://" + addr + "/api/health")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: %d", resp.StatusCode)
	}
	return nil
}

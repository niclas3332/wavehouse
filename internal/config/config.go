// Package config reads the settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Config holds all settings of the server.
type Config struct {
	HTTPAddr    string // HTTP_ADDR, default :8080
	DatabaseURL string // DATABASE_URL
	// BaseURL is the public address (no trailing slash), used for OAuth
	// redirects and to decide whether cookies are Secure.
	BaseURL string
	// AppSecret keys session hashes and encrypts stored secrets (cookies.txt,
	// API keys of sources, Spotify tokens). At least 32 characters.
	AppSecret string

	AdminUsername string // ADMIN_USERNAME, creates the first admin
	AdminPassword string // ADMIN_PASSWORD

	SpotifyClientID     string // optional: direct Spotify login as playlist source
	SpotifyClientSecret string

	DataDir  string // DATA_DIR: covers, yt-dlp binary, temp files
	MediaDir string // MEDIA_DIR: audio files

	YtDlpPath      string // YTDLP_PATH: yt-dlp binary (default: DATA_DIR/bin/yt-dlp, else PATH)
	FFmpegPath     string // FFMPEG_PATH, default ffmpeg
	FFprobePath    string // FFPROBE_PATH, default ffprobe
	AubiotrackPath string // AUBIOTRACK_PATH, default aubiotrack (beat tracking for BPM; optional)
	YtDlpUpdate    bool   // YTDLP_AUTO_UPDATE: update yt-dlp on start (default true)
	DownloadWorker int    // DOWNLOAD_WORKERS: most parallel downloads per service the admin can set (default 4)
	// YOUTUBE_REGION: country code (e.g. DK) whose YouTube Music results the
	// search gets; empty: the country of the server's IP address
	YouTubeRegion string

	// LOG_LEVEL: debug, info (default), warn or error; debug shows the AirPlay
	// details (each session step, a stream report every 10 s)
	LogLevelName string

	MetricsToken string // METRICS_TOKEN: enables /metrics with bearer token
	MaxUploadMB  int    // MAX_UPLOAD_MB per file (default 500)
	Telemetry    bool   // TELEMETRY: anonymous usage ping once a day (default off)

	// CAST_DEVICES: play on speakers in the home network (AirPlay 2,
	// Chromecast); off for servers outside a home network (default on)
	CastDevices bool
	// CAST_BASE_URL: how Chromecasts reach this server (default
	// http://<LAN IP>:<port of HTTP_ADDR>)
	CastBaseURL string
}

// Load reads the environment.
func Load() *Config {
	c := &Config{
		HTTPAddr:            env("HTTP_ADDR", ":8080"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		BaseURL:             strings.TrimRight(os.Getenv("BASE_URL"), "/"),
		AppSecret:           os.Getenv("APP_SECRET"),
		AdminUsername:       strings.TrimSpace(os.Getenv("ADMIN_USERNAME")),
		AdminPassword:       os.Getenv("ADMIN_PASSWORD"),
		SpotifyClientID:     os.Getenv("SPOTIFY_CLIENT_ID"),
		SpotifyClientSecret: os.Getenv("SPOTIFY_CLIENT_SECRET"),
		DataDir:             env("DATA_DIR", "./data"),
		MediaDir:            env("MEDIA_DIR", ""),
		YtDlpPath:           os.Getenv("YTDLP_PATH"),
		FFmpegPath:          env("FFMPEG_PATH", "ffmpeg"),
		FFprobePath:         env("FFPROBE_PATH", "ffprobe"),
		AubiotrackPath:      env("AUBIOTRACK_PATH", "aubiotrack"),
		YtDlpUpdate:         envBool("YTDLP_AUTO_UPDATE", true),
		DownloadWorker:      envInt("DOWNLOAD_WORKERS", 4),
		YouTubeRegion:       strings.ToUpper(strings.TrimSpace(os.Getenv("YOUTUBE_REGION"))),
		LogLevelName:        strings.TrimSpace(os.Getenv("LOG_LEVEL")),
		MetricsToken:        os.Getenv("METRICS_TOKEN"),
		MaxUploadMB:         envInt("MAX_UPLOAD_MB", 500),
		Telemetry:           envBool("TELEMETRY", false),
		CastDevices:         envBool("CAST_DEVICES", true),
		CastBaseURL:         strings.TrimRight(os.Getenv("CAST_BASE_URL"), "/"),
	}
	if c.MediaDir == "" {
		c.MediaDir = filepath.Join(c.DataDir, "media")
	}
	if c.DownloadWorker < 1 {
		c.DownloadWorker = 1
	}
	return c
}

// Validate checks the settings needed to serve.
func (c *Config) Validate() error {
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if len(c.AppSecret) < 32 {
		errs = append(errs, errors.New("APP_SECRET must have at least 32 characters (openssl rand -hex 32)"))
	}
	if c.BaseURL != "" {
		if u, err := url.Parse(c.BaseURL); err != nil || u.Host == "" {
			errs = append(errs, fmt.Errorf("BASE_URL %q is not a URL", c.BaseURL))
		}
	}
	if c.YouTubeRegion != "" && !regionRe.MatchString(c.YouTubeRegion) {
		errs = append(errs, fmt.Errorf("YOUTUBE_REGION %q is not a two-letter country code like DK", c.YouTubeRegion))
	}
	if _, err := c.parseLogLevel(); err != nil {
		errs = append(errs, fmt.Errorf("LOG_LEVEL %q is not debug, info, warn or error", c.LogLevelName))
	}
	return errors.Join(errs...)
}

// LogLevel is the level of LOG_LEVEL; empty or invalid gives info.
func (c *Config) LogLevel() slog.Level {
	l, _ := c.parseLogLevel()
	return l
}

func (c *Config) parseLogLevel() (slog.Level, error) {
	var l slog.Level
	if c.LogLevelName == "" {
		return slog.LevelInfo, nil
	}
	if err := l.UnmarshalText([]byte(c.LogLevelName)); err != nil {
		return slog.LevelInfo, err
	}
	return l, nil
}

var regionRe = regexp.MustCompile(`^[A-Z]{2}$`)

// SecureCookies is true when the app is served over HTTPS.
func (c *Config) SecureCookies() bool { return strings.HasPrefix(c.BaseURL, "https://") }

// SpotifyEnabled reports whether the direct Spotify source is configured.
func (c *Config) SpotifyEnabled() bool { return c.SpotifyClientID != "" && c.SpotifyClientSecret != "" }

// SpotifyRedirectURI is the OAuth callback of the Spotify source.
func (c *Config) SpotifyRedirectURI() string { return c.BaseURL + "/api/v1/sources/spotify/callback" }

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv(key))); err == nil {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	if v, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(key))); err == nil {
		return v
	}
	return def
}

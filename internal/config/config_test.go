package config

import (
	"log/slog"
	"strings"
	"testing"
)

func valid() *Config {
	return &Config{DatabaseURL: "postgres://x", AppSecret: strings.Repeat("a", 32)}
}

func TestYouTubeRegionIsUppercased(t *testing.T) {
	t.Setenv("YOUTUBE_REGION", " dk ")
	if r := Load().YouTubeRegion; r != "DK" {
		t.Fatalf("region %q", r)
	}
}

func TestYouTubeRegionMustBeACountryCode(t *testing.T) {
	for _, r := range []string{"", "DK", "US"} {
		c := valid()
		c.YouTubeRegion = r
		if err := c.Validate(); err != nil {
			t.Fatalf("%q rejected: %v", r, err)
		}
	}
	for _, r := range []string{"DEN", "D", "D1", "Dänemark"} {
		c := valid()
		c.YouTubeRegion = r
		if err := c.Validate(); err == nil {
			t.Fatalf("%q accepted", r)
		}
	}
}

func TestLogLevel(t *testing.T) {
	for in, want := range map[string]slog.Level{"": slog.LevelInfo, "debug": slog.LevelDebug, " WARN ": slog.LevelWarn, "error": slog.LevelError} {
		t.Setenv("LOG_LEVEL", in)
		c := Load()
		if got := c.LogLevel(); got != want {
			t.Errorf("LOG_LEVEL %q: level %v, want %v", in, got, want)
		}
		v := valid()
		v.LogLevelName = c.LogLevelName
		if err := v.Validate(); err != nil {
			t.Errorf("LOG_LEVEL %q rejected: %v", in, err)
		}
	}
	c := valid()
	c.LogLevelName = "loud"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "LOG_LEVEL") {
		t.Fatalf("LOG_LEVEL loud: %v", err)
	}
}

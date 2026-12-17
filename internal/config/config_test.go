package config

import (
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

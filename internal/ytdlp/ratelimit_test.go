package ytdlp

import (
	"errors"
	"testing"
)

func TestIsRateLimit(t *testing.T) {
	cases := map[string]bool{
		// message from YouTube on 2026-12-14
		"ERROR: [youtube] o0iga1eNgvA: Video unavailable. This content isn't available, try again later. The current session has been rate-limited by YouTube for up to an hour.": true,
		"ERROR: [youtube] abc: Sign in to confirm you’re not a bot. Use --cookies-from-browser":                                                                                   true,
		"ERROR: [soundcloud] 123: HTTP Error 429: Too Many Requests":                                                                                                              true,
		"ERROR: [youtube] abc: Video unavailable. This video is private":                                                                                                          false,
		"ERROR: unable to download video data: HTTP Error 403: Forbidden":                                                                                                         false,
	}
	for out, want := range cases {
		if got := IsRateLimit(&Error{Output: out, Err: errors.New("exit status 1")}); got != want {
			t.Errorf("IsRateLimit(%q) = %v, want %v", out, got, want)
		}
	}
	if IsRateLimit(errors.New("rate-limited")) {
		t.Error("only yt-dlp errors count")
	}
}

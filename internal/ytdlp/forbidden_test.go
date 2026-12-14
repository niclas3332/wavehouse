package ytdlp

import (
	"errors"
	"testing"
)

func TestIsForbidden(t *testing.T) {
	cases := map[string]bool{
		// message from YouTube on 2026-12-15
		"ERROR: unable to download video data: HTTP Error 403: Forbidden": true,
		"ERROR: [youtube] abc: Video unavailable. This video is private":  false,
		"ERROR: [soundcloud] 123: HTTP Error 429: Too Many Requests":      false,
	}
	for out, want := range cases {
		if got := IsForbidden(&Error{Output: out, Err: errors.New("exit status 1")}); got != want {
			t.Errorf("IsForbidden(%q) = %v, want %v", out, got, want)
		}
	}
	if IsForbidden(errors.New("HTTP Error 403")) {
		t.Error("only yt-dlp errors count")
	}
}

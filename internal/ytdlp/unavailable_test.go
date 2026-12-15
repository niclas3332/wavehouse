package ytdlp

import (
	"errors"
	"testing"
)

func TestIsUnavailable(t *testing.T) {
	cases := map[string]bool{
		// message from YouTube on 2026-12-15
		"ERROR: [youtube] 4tJLjiQ0nW0: Sign in to confirm your age. This video may be inappropriate for some users.": true,
		"ERROR: [youtube] abc: Video unavailable. This video is private":                                         true,
		"ERROR: [youtube] abc: Private video. Sign in if you've been granted access to this video":                 true,
		"ERROR: [youtube] abc: Video unavailable. This video has been removed by the uploader":                     true,
		"ERROR: [youtube] abc: The uploader has not made this video available in your country":                     true,
		"ERROR: [youtube] abc: Join this channel to get access to members-only content like this video":            true,
		"ERROR: [soundcloud] 123: HTTP Error 404: Not Found":                                                       true,
		"ERROR: [youtube] abc: Sign in to confirm you're not a bot":                                                false,
		"ERROR: unable to download video data: HTTP Error 403: Forbidden":                                          false,
		"ERROR: [soundcloud] 123: HTTP Error 429: Too Many Requests":                                               false,
	}
	for out, want := range cases {
		if got := IsUnavailable(&Error{Output: out, Err: errors.New("exit status 1")}); got != want {
			t.Errorf("IsUnavailable(%q) = %v, want %v", out, got, want)
		}
	}
	if IsUnavailable(errors.New("Video unavailable")) {
		t.Error("only yt-dlp errors count")
	}
}

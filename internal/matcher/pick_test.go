package matcher

import (
	"testing"

	"github.com/niclas3332/wavehouse/internal/ytdlp"
)

var pickSettings = Settings{TolerancePercent: 5, ToleranceMinSeconds: 3, MinScore: 60}

func TestPickPrefersBetterQualityWhenScoresAreClose(t *testing.T) {
	target := Target{Title: "Midnight City", Artists: []string{"M83"}, DurationMs: 243000}
	list := []ytdlp.Info{
		{ID: "dX3k_QDnzHE", Title: "Midnight City", Artists: []string{"M83"}, Album: "Hurry Up", Duration: 243},
		{ID: "123456", Extractor: "Soundcloud", Title: "Midnight City", Artists: []string{"M83"}, Duration: 243.5, ABR: 160, ACodec: "aac"},
	}
	ranked := Rank(target, list, pickSettings)
	pick := Pick(ranked, pickSettings)
	if pick == nil || pick.Ref != "soundcloud:123456" {
		t.Fatalf("want the AAC 160 SoundCloud song, got %+v (ranked %+v)", pick, ranked)
	}
	if pick.Bitrate != 160 || pick.Codec != "aac" {
		t.Fatalf("quality not kept: %+v", pick)
	}
}

func TestPickKeepsBetterMatchOverQuality(t *testing.T) {
	target := Target{Title: "Midnight City", Artists: []string{"M83"}, DurationMs: 243000}
	list := []ytdlp.Info{
		{ID: "dX3k_QDnzHE", Title: "Midnight City", Artists: []string{"M83"}, Album: "Hurry Up", Duration: 243},
		// other artist: far below the best score, so quality does not count
		{ID: "123456", Extractor: "Soundcloud", Title: "Midnight City", Uploader: "someone", Duration: 243, ABR: 160, ACodec: "aac"},
	}
	pick := Pick(Rank(target, list, pickSettings), pickSettings)
	if pick == nil || pick.Ref != "youtube:dX3k_QDnzHE" {
		t.Fatalf("want the YouTube song, got %+v", pick)
	}
}

func TestPickWeightsMP3BelowAAC(t *testing.T) {
	if weight(128, "mp3") >= weight(128, "aac") {
		t.Fatal("MP3 128 should count less than AAC 128")
	}
	target := Target{Title: "Song", Artists: []string{"Band"}, DurationMs: 200000}
	list := []ytdlp.Info{
		{ID: "abcdefghijk", Title: "Song", Artists: []string{"Band"}, Duration: 200}, // YouTube AAC 128
		{ID: "band.bandcamp.com/track/song", Extractor: "Bandcamp", WebpageURL: "https://band.bandcamp.com/track/song", Title: "Song", // MP3 128
			Artists: []string{"Band"}, Duration: 200, ABR: 128, ACodec: "mp3"},
	}
	pick := Pick(Rank(target, list, pickSettings), pickSettings)
	if pick == nil || pick.Ref != "youtube:abcdefghijk" {
		t.Fatalf("want YouTube AAC over Bandcamp MP3, got %+v", pick)
	}
}

func TestPickNeedsAPassingCandidate(t *testing.T) {
	target := Target{Title: "Song", Artists: []string{"Band"}, DurationMs: 200000}
	list := []ytdlp.Info{{ID: "abcdefghijk", Title: "Song", Artists: []string{"Band"}, Duration: 260}} // too long
	if pick := Pick(Rank(target, list, pickSettings), pickSettings); pick != nil {
		t.Fatalf("want no pick, got %+v", pick)
	}
}

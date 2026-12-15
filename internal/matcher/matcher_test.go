package matcher

import (
	"testing"

	"github.com/niclas3332/wavehouse/internal/ytdlp"
)

var settings = Settings{TolerancePercent: 5, ToleranceMinSeconds: 3, MinScore: 60}

func TestToleranceMs(t *testing.T) {
	if got := settings.ToleranceMs(200_000); got != 10_000 { // 5 % of 200 s
		t.Errorf("long song: got %d, want 10000", got)
	}
	if got := settings.ToleranceMs(40_000); got != 3_000 { // minimum 3 s
		t.Errorf("short song: got %d, want 3000", got)
	}
}

func TestRankPrefersOriginal(t *testing.T) {
	target := Target{Title: "Blinding Lights", Artists: []string{"The Weeknd"}, DurationMs: 200_040}
	results := []ytdlp.Info{
		{ID: "remix", Title: "Blinding Lights (Remix)", Track: "Blinding Lights (Remix)", Artists: []string{"The Weeknd"}, Duration: 201},
		{ID: "long", Title: "Blinding Lights", Track: "Blinding Lights", Artists: []string{"The Weeknd"}, Duration: 262},
		{ID: "orig", Title: "Blinding Lights", Track: "Blinding Lights", Artists: []string{"The Weeknd"}, Album: "After Hours", Duration: 200},
	}
	ranked := Rank(target, results, settings)
	best := Best(ranked, settings)
	if best == nil || best.Ref != "youtube:orig" {
		t.Fatalf("best = %+v, want orig; ranked %+v", best, ranked)
	}
	for _, c := range ranked {
		if c.Ref == "youtube:long" && c.WithinTolerance {
			t.Error("62 s longer video must be outside the tolerance")
		}
		if c.Ref == "youtube:remix" && c.Score >= settings.MinScore {
			t.Errorf("remix score %d must be below the minimum", c.Score)
		}
	}
}

func TestRemixAllowedWhenTargetIsRemix(t *testing.T) {
	target := Target{Title: "Blinding Lights - Chromatics Remix", Artists: []string{"The Weeknd"}, DurationMs: 300_000}
	results := []ytdlp.Info{{ID: "r", Title: "Blinding Lights (Chromatics Remix)", Track: "Blinding Lights (Chromatics Remix)",
		Artists: []string{"The Weeknd"}, Duration: 301}}
	if Best(Rank(target, results, settings), settings) == nil {
		t.Error("a remix must match when the target is that remix")
	}
}

func TestQueryKeepsVersion(t *testing.T) {
	cases := []struct{ title, artist, want string }{
		{"The Perfect Phonk - Sped Up", "Lorean", "Lorean The Perfect Phonk Sped Up"},
		{"Blinding Lights - Chromatics Remix", "The Weeknd", "The Weeknd Blinding Lights Chromatics Remix"},
		{"Yesterday - Remastered 2009", "The Beatles", "The Beatles Yesterday"},
		{"Song - From the Movie X", "Artist", "Artist Song"},
	}
	for _, c := range cases {
		if got := Query(Target{Title: c.title, Artists: []string{c.artist}}); got != c.want {
			t.Errorf("Query(%q) = %q, want %q", c.title, got, c.want)
		}
	}
}

func TestSpedUpMatchesSpedUp(t *testing.T) {
	target := Target{Title: "The Perfect Phonk - Sped Up", Artists: []string{"Lorean"}, DurationMs: 137_552}
	results := []ytdlp.Info{
		{ID: "orig", Title: "The Perfect Phonk", Track: "The Perfect Phonk", Artists: []string{"Lorean"}, Duration: 187},
		{ID: "sped", Title: "The Perfect Phonk (Sped Up)", Track: "The Perfect Phonk (Sped Up)", Artists: []string{"Lorean"}, Duration: 137},
	}
	best := Best(Rank(target, results, settings), settings)
	if best == nil || best.Ref != "youtube:sped" {
		t.Fatalf("best = %+v, want the sped up version", best)
	}
}

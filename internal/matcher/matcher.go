// Package matcher picks the YouTube video that fits a Spotify track: the
// duration must be within the tolerance; title, artists and unwanted
// versions (live, remix, …) decide the score.
package matcher

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/niclas3332/wavehouse/internal/ytdlp"
)

// Target is the track to find.
type Target struct {
	Title      string
	Artists    []string
	DurationMs int
}

// Settings of the matcher (from the admin settings).
type Settings struct {
	TolerancePercent    float64 // e.g. 5
	ToleranceMinSeconds float64 // e.g. 3
	MinScore            int     // e.g. 60
}

// Candidate is a scored search result (stored for the review list).
type Candidate struct {
	Ref             string `json:"ref"` // media ref, e.g. youtube:dQw4w9WgXcQ
	URL             string `json:"url"` // page for a browser
	Title           string `json:"title"`
	Artist          string `json:"artist"`
	Album           string `json:"album"`
	DurationMs      int    `json:"durationMs"`
	Thumbnail       string `json:"thumbnail"`
	Score           int    `json:"score"`
	DiffMs          int    `json:"diffMs"`
	WithinTolerance bool   `json:"withinTolerance"`
}

// ToleranceMs is the allowed duration difference for a track.
func (s Settings) ToleranceMs(durationMs int) int {
	t := float64(durationMs) * s.TolerancePercent / 100
	return int(math.Max(t, s.ToleranceMinSeconds*1000))
}

// Rank scores all candidates, best first.
func Rank(t Target, list []ytdlp.Info, s Settings) []Candidate {
	out := make([]Candidate, 0, len(list))
	seen := map[string]bool{}
	for i := range list {
		info := &list[i]
		ref := info.Ref().String()
		if ref == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		out = append(out, score(t, info, s))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].WithinTolerance != out[j].WithinTolerance {
			return out[i].WithinTolerance
		}
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].DiffMs < out[j].DiffMs
	})
	return out
}

// Best returns the first candidate when it is within the tolerance and
// reaches the minimum score.
func Best(ranked []Candidate, s Settings) *Candidate {
	if len(ranked) == 0 || !ranked[0].WithinTolerance || ranked[0].Score < s.MinScore {
		return nil
	}
	return &ranked[0]
}

// unwanted marks other versions of a song; they count only when the target
// title does not contain the word itself.
var unwanted = []string{"live", "cover", "remix", "karaoke", "instrumental", "sped up", "slowed", "nightcore",
	"reverb", "8d", "acoustic", "acapella", "a cappella", "bass boosted", "lyrics", "lyric video", "mashup", "parody",
	"tutorial", "reaction", "extended", "loop"}

func score(t Target, info *ytdlp.Info, s Settings) Candidate {
	c := Candidate{Ref: info.Ref().String(), URL: info.PageURL(), Title: info.TrackTitle(), Artist: info.ArtistName(), Album: info.Album,
		DurationMs: info.DurationMs(), Thumbnail: info.Thumbnail}
	c.DiffMs = abs(c.DurationMs - t.DurationMs)
	tol := s.ToleranceMs(t.DurationMs)
	c.WithinTolerance = t.DurationMs > 0 && c.DiffMs <= tol

	// duration: 30 points, falling to 0 at the tolerance limit
	durPts := 0.0
	if c.WithinTolerance {
		durPts = 30 * (1 - float64(c.DiffMs)/float64(tol+1))
	}

	// title: 40 points
	tTitle := normalizeTitle(t.Title)
	cTitle := normalizeTitle(c.Title)
	titlePts := 40 * similarity(tTitle, cTitle)

	// artists: 25 points for the share of target artists found
	hay := normalize(strings.Join(append(append([]string{}, info.Artists...), info.Channel, info.Uploader, info.Title), " "))
	found := 0
	for _, a := range t.Artists {
		if n := normalize(a); n != "" && strings.Contains(hay, n) {
			found++
		}
	}
	artistPts := 0.0
	if len(t.Artists) > 0 {
		artistPts = 25 * float64(found) / float64(len(t.Artists))
		if found == 0 {
			artistPts = 0
		}
	}

	// official audio on YouTube Music: 5 points
	bonus := 0.0
	if len(info.Artists) > 0 || strings.HasSuffix(info.Channel, " - Topic") || info.Album != "" {
		bonus = 5
	}

	// other versions: −50 per word, when not in the target title, so that
	// they never pass the default minimum score and go to the review list
	full := " " + normalize(t.Title) + " "
	cand := " " + normalize(c.Title+" "+info.Title) + " "
	penalty := 0.0
	for _, w := range unwanted {
		if strings.Contains(cand, " "+w+" ") && !strings.Contains(full, " "+w+" ") {
			penalty += 50
		}
	}
	total := durPts + titlePts + artistPts + bonus - penalty
	c.Score = int(math.Round(math.Max(0, math.Min(100, total))))
	return c
}

var (
	// "(feat. X)", "[Official Video]", "- Remastered 2011", "(Radio Edit)" etc.
	bracketRe = regexp.MustCompile(`[\(\[\{][^\)\]\}]*[\)\]\}]`)
	suffixRe  = regexp.MustCompile(`\s+-\s+.*$`)
	featRe    = regexp.MustCompile(`\b(feat|ft|featuring)\b.*$`)
	spaceRe   = regexp.MustCompile(`\s+`)
)

// normalizeTitle removes additions that differ between Spotify and YouTube.
func normalizeTitle(s string) string {
	s = strings.ToLower(s)
	s = bracketRe.ReplaceAllString(s, " ")
	s = suffixRe.ReplaceAllString(s, "")
	s = normalize(s)
	s = featRe.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

// normalize lowercases, removes accents and punctuation.
func normalize(s string) string {
	s = norm.NFD.String(strings.ToLower(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Mn, r):
			// accent: drop
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case r == '&':
			b.WriteString(" and ")
		default:
			b.WriteRune(' ')
		}
	}
	return strings.TrimSpace(spaceRe.ReplaceAllString(b.String(), " "))
}

// similarity of two normalized titles in 0..1: exact or containment = 1,
// else the share of shared words.
func similarity(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	if strings.Contains(" "+b+" ", " "+a+" ") || strings.Contains(" "+a+" ", " "+b+" ") {
		return 0.9
	}
	wa, wb := strings.Fields(a), strings.Fields(b)
	set := map[string]bool{}
	for _, w := range wb {
		set[w] = true
	}
	common := 0
	for _, w := range wa {
		if set[w] {
			common++
		}
	}
	return float64(common) / math.Max(float64(len(wa)), float64(len(wb)))
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Query builds the search text for a target.
func Query(t Target) string {
	artist := ""
	if len(t.Artists) > 0 {
		artist = t.Artists[0]
	}
	title := strings.TrimSpace(suffixRe.ReplaceAllString(t.Title, ""))
	if title == "" {
		title = t.Title
	}
	return strings.TrimSpace(artist + " " + title)
}

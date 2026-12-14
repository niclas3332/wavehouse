// Package lyrics finds song lyrics on LRCLIB (lrclib.net, free, no key; most
// lyrics are synced line by line) and converts YouTube subtitles (WebVTT) to
// LRC, the fallback for songs LRCLIB does not know.
package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	baseURL   = "https://lrclib.net/api"
	userAgent = "wavehouse (self-hosted, https://github.com/niclas3332/wavehouse)"
	// toleranceSec is the allowed length difference of a search result.
	toleranceSec = 3
)

// Result is found lyrics.
type Result struct {
	Synced       bool   // Body is LRC
	Instrumental bool   // the song has no lyrics
	Body         string // LRC or plain text ("" for instrumentals)
}

// Client calls LRCLIB, at most once per second.
type Client struct {
	HTTP *http.Client

	mu   sync.Mutex
	last time.Time
}

// New creates a client with a 15 s timeout.
func New() *Client { return &Client{HTTP: &http.Client{Timeout: 15 * time.Second}} }

type track struct {
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	PlainLyrics  string  `json:"plainLyrics"`
	SyncedLyrics string  `json:"syncedLyrics"`
}

func (t *track) result() *Result {
	switch {
	case strings.TrimSpace(t.SyncedLyrics) != "":
		return &Result{Synced: true, Body: strings.TrimSpace(t.SyncedLyrics)}
	case strings.TrimSpace(t.PlainLyrics) != "":
		return &Result{Body: strings.TrimSpace(t.PlainLyrics)}
	case t.Instrumental:
		return &Result{Instrumental: true}
	}
	return nil
}

// Find looks up the lyrics of a song: first the exact entry (artist, title,
// album, length), then a search by title and artist. nil when LRCLIB has none.
func (c *Client) Find(ctx context.Context, artist, title, album string, durationMs int) (*Result, error) {
	artists := []string{artist}
	if first, _, ok := strings.Cut(artist, ", "); ok { // Spotify lists all artists
		artists = append(artists, first)
	}
	sec := int(math.Round(float64(durationMs) / 1000))
	for _, a := range artists {
		var t track
		q := url.Values{"artist_name": {a}, "track_name": {title}, "album_name": {album}, "duration": {fmt.Sprint(sec)}}
		found, err := c.get(ctx, "/get", q, &t)
		if err != nil {
			return nil, err
		}
		if found {
			if r := t.result(); r != nil {
				return r, nil
			}
		}
	}
	var list []track
	if _, err := c.get(ctx, "/search", url.Values{"track_name": {title}, "artist_name": {artists[len(artists)-1]}}, &list); err != nil {
		return nil, err
	}
	var best *Result
	for _, t := range list {
		if durationMs > 0 && math.Abs(t.Duration-float64(durationMs)/1000) > toleranceSec {
			continue
		}
		r := t.result()
		if r == nil {
			continue
		}
		if r.Synced {
			return r, nil
		}
		if best == nil {
			best = r
		}
	}
	return best, nil
}

// get calls LRCLIB; found is false on 404.
func (c *Client) get(ctx context.Context, path string, q url.Values, out any) (bool, error) {
	if err := c.wait(ctx); err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+path+"?"+q.Encode(), nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return false, fmt.Errorf("lrclib: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("lrclib: HTTP %d for %s", resp.StatusCode, path)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return false, fmt.Errorf("lrclib: %w", err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return false, fmt.Errorf("lrclib: parse %s: %w", path, err)
	}
	return true, nil
}

// wait keeps one second between two requests.
func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	next := c.last.Add(time.Second)
	now := time.Now()
	if next.Before(now) {
		next = now
	}
	c.last = next
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(next)):
		return nil
	}
}

var (
	cueRe   = regexp.MustCompile(`^(?:(\d+):)?(\d{1,2}):(\d{2})[.,](\d{3})\s+-->`)
	tagRe   = regexp.MustCompile(`<[^>]*>`)
	lrcRe   = regexp.MustCompile(`(?m)^\[\d{1,3}:\d{2}(?:[.:]\d{1,3})?\]`)
	spaceRe = regexp.MustCompile(`\s+`)
)

// ErrNoText is returned for subtitles without any text.
var ErrNoText = errors.New("lyrics: subtitles have no text")

// FromVTT converts WebVTT subtitles to LRC: one line per cue at its start
// time; tags and repeated lines (rolling captions) are dropped.
func FromVTT(vtt string) (string, error) {
	var b strings.Builder
	lines := strings.Split(strings.ReplaceAll(vtt, "\r\n", "\n"), "\n")
	prev := ""
	for i := 0; i < len(lines); i++ {
		m := cueRe.FindStringSubmatch(strings.TrimSpace(lines[i]))
		if m == nil {
			continue
		}
		h, _ := strconv.Atoi(m[1]) // "" without hours
		min, _ := strconv.Atoi(m[2])
		s, _ := strconv.Atoi(m[3])
		ms, _ := strconv.Atoi(m[4])
		var text []string
		for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
			i++
			if t := strings.TrimSpace(tagRe.ReplaceAllString(lines[i], "")); t != "" {
				text = append(text, t)
			}
		}
		line := spaceRe.ReplaceAllString(strings.Join(text, " "), " ")
		line = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&nbsp;", " ", "♪", "").Replace(line)
		line = strings.TrimSpace(line)
		if line == "" || line == prev {
			continue
		}
		prev = line
		total := (h*60+min)*60 + s
		fmt.Fprintf(&b, "[%02d:%02d.%02d] %s\n", total/60, total%60, ms/10, line)
	}
	if b.Len() == 0 {
		return "", ErrNoText
	}
	return strings.TrimSpace(b.String()), nil
}

// IsLRC reports whether text has LRC time tags.
func IsLRC(text string) bool { return lrcRe.MatchString(text) }

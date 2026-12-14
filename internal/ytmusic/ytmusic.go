// Package ytmusic searches YouTube Music through the web API that
// music.youtube.com uses itself (one HTTP request per search). It is not an
// official API: when YouTube changes the response, parsing returns fewer or
// no results and callers fall back to yt-dlp.
package ytmusic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/niclas3332/wavehouse/internal/ytdlp"
)

const endpoint = "https://music.youtube.com/youtubei/v1/search?prettyPrint=false"

// Search filters (the "params" value music.youtube.com sends for its tabs).
const (
	filterSongs  = "EgWKAQIIAWoQEAMQBBAJEAoQBRAREBAQFQ%3D%3D"
	filterAlbums = "EgWKAQIYAWoQEAMQBBAJEAoQBRAREBAQFQ%3D%3D"
)

// Client searches YouTube Music.
type Client struct {
	HTTP *http.Client
}

// New creates a client with a 20 s timeout.
func New() *Client { return &Client{HTTP: &http.Client{Timeout: 20 * time.Second}} }

// Song is a song result.
type Song struct {
	VideoID    string   `json:"videoId"`
	Title      string   `json:"title"`
	Artists    []string `json:"artists"`
	Album      string   `json:"album"`
	DurationMs int      `json:"durationMs"`
	Thumbnail  string   `json:"thumbnail"`
}

// Info converts the song for the matcher.
func (s Song) Info() ytdlp.Info {
	return ytdlp.Info{ID: s.VideoID, Title: s.Title, Track: s.Title, Duration: float64(s.DurationMs) / 1000,
		Artists: s.Artists, Album: s.Album, Thumbnail: s.Thumbnail}
}

// Album is an album, single or EP result. PlaylistID is the YouTube playlist
// with its songs (OLAK5uy_…).
type Album struct {
	BrowseID   string `json:"browseId"`
	PlaylistID string `json:"playlistId"`
	Title      string `json:"title"`
	Kind       string `json:"kind"` // "Album", "Single", "EP" as YouTube shows it
	Artist     string `json:"artist"`
	Year       string `json:"year"`
	Thumbnail  string `json:"thumbnail"`
}

// Songs searches songs and returns up to n results.
func (c *Client) Songs(ctx context.Context, query string, n int) ([]Song, error) {
	rows, err := c.search(ctx, query, filterSongs)
	if err != nil {
		return nil, err
	}
	out := []Song{}
	for _, r := range rows {
		if s, ok := parseSong(r); ok {
			out = append(out, s)
			if len(out) == n {
				break
			}
		}
	}
	return out, nil
}

// Albums searches albums, singles and EPs and returns up to n results.
func (c *Client) Albums(ctx context.Context, query string, n int) ([]Album, error) {
	rows, err := c.search(ctx, query, filterAlbums)
	if err != nil {
		return nil, err
	}
	out := []Album{}
	for _, r := range rows {
		if a, ok := parseAlbum(r); ok {
			out = append(out, a)
			if len(out) == n {
				break
			}
		}
	}
	return out, nil
}

// search posts the query and returns all result rows
// (musicResponsiveListItemRenderer objects).
func (c *Client) search(ctx context.Context, query, params string) ([]map[string]any, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	body, _ := json.Marshal(map[string]any{
		"context": map[string]any{"client": map[string]any{
			"clientName": "WEB_REMIX",
			// the web client sends its build date; any recent date is accepted
			"clientVersion": "1." + time.Now().UTC().AddDate(0, 0, -1).Format("20060102") + ".01.00",
			"hl":            "en",
		}},
		"query":  query,
		"params": params,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://music.youtube.com")
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("youtube music: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("youtube music: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("youtube music: HTTP %d", resp.StatusCode)
	}
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("youtube music: parse response: %w", err)
	}
	var rows []map[string]any
	collect(root, "musicResponsiveListItemRenderer", &rows)
	if len(rows) == 0 && !strings.Contains(string(data), "musicShelfRenderer") && !strings.Contains(string(data), "itemSectionRenderer") {
		return nil, errors.New("youtube music: unknown response format")
	}
	return rows, nil
}

// collect finds all objects stored under key. Arrays keep their order; map
// keys are visited sorted, so the result is the same for every call.
func collect(v any, key string, out *[]map[string]any) {
	switch t := v.(type) {
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(t)) {
			child := t[k]
			if k == key {
				if m, ok := child.(map[string]any); ok {
					*out = append(*out, m)
					continue
				}
			}
			collect(child, key, out)
		}
	case []any:
		for _, child := range t {
			collect(child, key, out)
		}
	}
}

// path follows keys (string) and array indexes (int).
func path(v any, keys ...any) any {
	for _, k := range keys {
		switch key := k.(type) {
		case string:
			m, ok := v.(map[string]any)
			if !ok {
				return nil
			}
			v = m[key]
		case int:
			a, ok := v.([]any)
			if !ok || key < 0 || key >= len(a) {
				return nil
			}
			v = a[key]
		}
	}
	return v
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// run is one text part of a column.
type run struct {
	text     string
	pageType string // MUSIC_PAGE_TYPE_ARTIST, MUSIC_PAGE_TYPE_ALBUM, …
}

// columnRuns returns the text runs of flex column i.
func columnRuns(row map[string]any, i int) []run {
	list, _ := path(row, "flexColumns", i, "musicResponsiveListItemFlexColumnRenderer", "text", "runs").([]any)
	out := make([]run, 0, len(list))
	for _, r := range list {
		out = append(out, run{
			text: str(path(r, "text")),
			pageType: str(path(r, "navigationEndpoint", "browseEndpoint", "browseEndpointContextSupportedConfigs",
				"browseEndpointContextMusicConfig", "pageType")),
		})
	}
	return out
}

// groups splits runs at the " • " separators.
func groups(runs []run) [][]run {
	out := [][]run{{}}
	for _, r := range runs {
		if strings.TrimSpace(r.text) == "•" {
			out = append(out, []run{})
			continue
		}
		out[len(out)-1] = append(out[len(out)-1], r)
	}
	return out
}

func joinText(runs []run) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.text)
	}
	return strings.TrimSpace(b.String())
}

var (
	durationRe = regexp.MustCompile(`^\d{1,2}(:\d{2}){1,2}$`)
	yearRe     = regexp.MustCompile(`^\d{4}$`)
	sizeRe     = regexp.MustCompile(`=w\d+-h\d+`)
)

// parseDuration turns "3:45" or "1:02:03" into milliseconds.
func parseDuration(s string) int {
	total := 0
	for _, p := range strings.Split(s, ":") {
		v, err := strconv.Atoi(p)
		if err != nil {
			return 0
		}
		total = total*60 + v
	}
	return total * 1000
}

// thumbnail returns the largest thumbnail, resized to size px when the URL allows it.
func thumbnail(row map[string]any, size int) string {
	list, _ := path(row, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails").([]any)
	if len(list) == 0 {
		return ""
	}
	u := str(path(list[len(list)-1], "url"))
	if sizeRe.MatchString(u) {
		u = sizeRe.ReplaceAllString(u, fmt.Sprintf("=w%d-h%d", size, size))
	}
	return u
}

// artistsOf returns the linked artists of a group, or its text split at
// ", " and " & " when YouTube shows them without links.
func artistsOf(g []run) []string {
	var out []string
	for _, r := range g {
		if r.pageType == "MUSIC_PAGE_TYPE_ARTIST" || r.pageType == "MUSIC_PAGE_TYPE_USER_CHANNEL" {
			out = append(out, strings.TrimSpace(r.text))
		}
	}
	if len(out) > 0 {
		return out
	}
	text := joinText(g)
	for _, p := range strings.FieldsFunc(strings.ReplaceAll(text, " & ", ","), func(r rune) bool { return r == ',' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseSong(row map[string]any) (Song, bool) {
	s := Song{VideoID: str(path(row, "playlistItemData", "videoId"))}
	if s.VideoID == "" {
		s.VideoID = str(path(row, "overlay", "musicItemThumbnailOverlayRenderer", "content", "musicPlayButtonRenderer",
			"playNavigationEndpoint", "watchEndpoint", "videoId"))
	}
	s.Title = joinText(columnRuns(row, 0))
	gs := groups(columnRuns(row, 1))
	if s.VideoID == "" || s.Title == "" || len(gs) < 2 {
		return Song{}, false
	}
	// "Song • Artist • Album • 3:45" in mixed results, "Artist • Album • 3:45" with the songs filter
	if len(gs) > 2 && len(gs[0]) == 1 && gs[0][0].pageType == "" && strings.EqualFold(strings.TrimSpace(gs[0][0].text), "Song") {
		gs = gs[1:]
	}
	s.Artists = artistsOf(gs[0])
	for _, g := range gs[1:] {
		for _, r := range g {
			if r.pageType == "MUSIC_PAGE_TYPE_ALBUM" {
				s.Album = strings.TrimSpace(r.text)
			}
		}
	}
	if last := joinText(gs[len(gs)-1]); durationRe.MatchString(last) {
		s.DurationMs = parseDuration(last)
	}
	if s.DurationMs == 0 {
		return Song{}, false
	}
	s.Thumbnail = thumbnail(row, 226)
	return s, true
}

func parseAlbum(row map[string]any) (Album, bool) {
	a := Album{BrowseID: str(path(row, "navigationEndpoint", "browseEndpoint", "browseId"))}
	var ids []map[string]any
	collect(path(row, "overlay"), "watchPlaylistEndpoint", &ids)
	for _, m := range ids {
		if id := str(m["playlistId"]); id != "" {
			a.PlaylistID = id
			break
		}
	}
	a.Title = joinText(columnRuns(row, 0))
	if a.PlaylistID == "" || a.Title == "" {
		return Album{}, false
	}
	gs := groups(columnRuns(row, 1))
	// "Album • Daft Punk • 2001"
	if len(gs) > 0 {
		a.Kind = joinText(gs[0])
	}
	if len(gs) > 1 {
		a.Artist = strings.Join(artistsOf(gs[1]), ", ")
	}
	if last := joinText(gs[len(gs)-1]); len(gs) > 2 && yearRe.MatchString(last) {
		a.Year = last
	}
	a.Thumbnail = thumbnail(row, 544)
	return a, true
}

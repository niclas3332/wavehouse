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

// Search filters (the "params" value music.youtube.com sends for its tabs).
const (
	filterSongs   = "EgWKAQIIAWoQEAMQBBAJEAoQBRAREBAQFQ%3D%3D"
	filterAlbums  = "EgWKAQIYAWoQEAMQBBAJEAoQBRAREBAQFQ%3D%3D"
	filterArtists = "EgWKAQIgAWoQEAMQBBAJEAoQBRAREBAQFQ%3D%3D"
	// uploaded videos (songs that YouTube Music has only as a video)
	filterVideos = "EgWKAQIQAWoQEAMQBBAJEAoQBRAREBAQFQ%3D%3D"
	// channels of people (YouTube calls them profiles), not artists
	filterProfiles = "EgWKAQJYAWoQEAMQBBAJEAoQBRAREBAQFQ%3D%3D"
	// community playlists
	filterPlaylists = "EgeKAQQoAEABMABqChAEEAMQCRAFEAo%3D"
)

// Client searches YouTube Music.
type Client struct {
	HTTP *http.Client
	// Region is the country (ISO code like "DK") whose results YouTube
	// returns; "" lets YouTube pick it from the IP address.
	Region string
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
	ArtistID   string   `json:"artistId,omitempty"` // browse id (UC…) of the first linked artist
	AlbumID    string   `json:"albumId,omitempty"`  // browse id (MPREb_…) of the album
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
	list, _, err := c.SongsPage(ctx, query, "")
	return first(list, n), err
}

// SongsPage returns one page of a song search and the token of the next page
// ("" when there is none). token "" asks for the first page.
func (c *Client) SongsPage(ctx context.Context, query, token string) ([]Song, string, error) {
	return searchPage(c, ctx, query, filterSongs, token, parseSong)
}

// Albums searches albums, singles and EPs and returns up to n results.
func (c *Client) Albums(ctx context.Context, query string, n int) ([]Album, error) {
	list, _, err := c.AlbumsPage(ctx, query, "")
	return first(list, n), err
}

// AlbumsPage returns one page of an album search (see SongsPage).
func (c *Client) AlbumsPage(ctx context.Context, query, token string) ([]Album, string, error) {
	return searchPage(c, ctx, query, filterAlbums, token, parseAlbum)
}

// VideosPage returns one page of a video search (see SongsPage). The videos
// come as songs: the channel is the artist, there is no album.
func (c *Client) VideosPage(ctx context.Context, query, token string) ([]Song, string, error) {
	return searchPage(c, ctx, query, filterVideos, token, parseSong)
}

// PlaylistsPage returns one page of a search for community playlists (see SongsPage).
func (c *Client) PlaylistsPage(ctx context.Context, query, token string) ([]Playlist, string, error) {
	return searchPage(c, ctx, query, filterPlaylists, token, parsePlaylist)
}

func first[T any](list []T, n int) []T {
	if n > 0 && len(list) > n {
		return list[:n]
	}
	return list
}

func searchPage[T any](c *Client, ctx context.Context, query, params, token string, parse func(map[string]any) (T, bool)) ([]T, string, error) {
	rows, next, err := c.search(ctx, query, params, token)
	if err != nil {
		return nil, "", err
	}
	out := []T{}
	for _, r := range rows {
		if v, ok := parse(r); ok {
			out = append(out, v)
		}
	}
	return out, next, nil
}

// search posts the query (or, with a token, asks for the next page) and
// returns all result rows (musicResponsiveListItemRenderer objects) and the
// token of the next page.
func (c *Client) search(ctx context.Context, query, params, token string) ([]map[string]any, string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, "", nil
	}
	payload := map[string]any{"query": query, "params": params}
	if token != "" {
		payload = map[string]any{"continuation": token}
	}
	root, data, err := c.post(ctx, "search", payload)
	if err != nil {
		return nil, "", err
	}
	var rows []map[string]any
	collect(root, "musicResponsiveListItemRenderer", &rows)
	if len(rows) == 0 && !strings.Contains(string(data), "musicShelfRenderer") && !strings.Contains(string(data), "itemSectionRenderer") &&
		!strings.Contains(string(data), "musicShelfContinuation") {
		return nil, "", errors.New("youtube music: unknown response format")
	}
	var conts []map[string]any
	collect(root, "nextContinuationData", &conts)
	next := ""
	if len(conts) > 0 {
		next = str(conts[0]["continuation"])
	}
	return rows, next, nil
}

// post calls an endpoint of the web API (search, browse) and returns the
// parsed and the raw answer.
func (c *Client) post(ctx context.Context, endpoint string, payload map[string]any) (any, []byte, error) {
	return c.call(ctx, musicSite, endpoint, payload)
}

// site is a web client of YouTube: YouTube Music or YouTube itself.
type site struct {
	origin, client, major string
}

var (
	musicSite = site{"https://music.youtube.com", "WEB_REMIX", "1"}
	webSite   = site{"https://www.youtube.com", "WEB", "2"}
)

// call posts to the API of a site as its web client.
func (c *Client) call(ctx context.Context, st site, endpoint string, payload map[string]any) (any, []byte, error) {
	client := map[string]any{
		"clientName": st.client,
		// the web client sends its build date; any recent date is accepted
		"clientVersion": st.major + "." + time.Now().UTC().AddDate(0, 0, -1).Format("20060102") + ".01.00",
		"hl":            "en",
	}
	if c.Region != "" {
		client["gl"] = c.Region
	}
	payload["context"] = map[string]any{"client": client}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, st.origin+"/youtubei/v1/"+endpoint+"?prettyPrint=false", bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", st.origin)
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("youtube music: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, nil, fmt.Errorf("youtube music: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("youtube music: HTTP %d", resp.StatusCode)
	}
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, nil, fmt.Errorf("youtube music: parse response: %w", err)
	}
	return root, data, nil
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
	browseID string
}

// isArtist reports a run that links an artist or channel.
func (r run) isArtist() bool {
	return r.pageType == "MUSIC_PAGE_TYPE_ARTIST" || r.pageType == "MUSIC_PAGE_TYPE_USER_CHANNEL"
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
			browseID: str(path(r, "navigationEndpoint", "browseEndpoint", "browseId")),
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

// thumbnail returns the largest thumbnail, resized to size px when the URL
// allows it (size 0: as delivered).
func thumbnail(row map[string]any, size int) string {
	list, _ := path(row, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails").([]any)
	if len(list) == 0 {
		return ""
	}
	u := str(path(list[len(list)-1], "url"))
	if size > 0 && sizeRe.MatchString(u) {
		u = sizeRe.ReplaceAllString(u, fmt.Sprintf("=w%d-h%d", size, size))
	}
	return u
}

// artistsOf returns the linked artists of a group, or its text split at
// ", " and " & " when YouTube shows them without links.
func artistsOf(g []run) []string {
	var out []string
	for _, r := range g {
		if r.isArtist() {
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
	for _, r := range gs[0] {
		if r.isArtist() && s.ArtistID == "" {
			s.ArtistID = r.browseID
		}
	}
	for _, g := range gs[1:] {
		for _, r := range g {
			if r.pageType == "MUSIC_PAGE_TYPE_ALBUM" {
				s.Album, s.AlbumID = strings.TrimSpace(r.text), r.browseID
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

// Artist is an artist result.
type Artist struct {
	BrowseID  string `json:"browseId"` // UC…
	Name      string `json:"name"`
	Thumbnail string `json:"thumbnail"`
}

// Artists searches artists and returns up to n results.
func (c *Client) Artists(ctx context.Context, query string, n int) ([]Artist, error) {
	list, _, err := c.ArtistsPage(ctx, query, "")
	return first(list, n), err
}

// ArtistsPage returns one page of an artist search (see SongsPage).
func (c *Client) ArtistsPage(ctx context.Context, query, token string) ([]Artist, string, error) {
	return searchPage(c, ctx, query, filterArtists, token, parseArtist)
}

// ProfilesPage returns one page of a search for channels (see SongsPage).
func (c *Client) ProfilesPage(ctx context.Context, query, token string) ([]Artist, string, error) {
	return searchPage(c, ctx, query, filterProfiles, token, parseArtist)
}

func parseArtist(r map[string]any) (Artist, bool) {
	a := Artist{BrowseID: str(path(r, "navigationEndpoint", "browseEndpoint", "browseId")), Name: joinText(columnRuns(r, 0))}
	if !strings.HasPrefix(a.BrowseID, "UC") || a.Name == "" {
		return Artist{}, false
	}
	a.Thumbnail = thumbnail(r, 226)
	return a, true
}

// ArtistPage is an artist with songs, albums and singles. A channel (no
// artist) has its videos as songs and its playlists instead.
type ArtistPage struct {
	Artist
	Songs     []Song     `json:"songs"`
	Albums    []Album    `json:"albums"`
	Channel   bool       `json:"channel,omitempty"`
	Playlists []Playlist `json:"playlists,omitempty"`
}

var browseIDRe = regexp.MustCompile(`^(UC|MPRE|VL)[A-Za-z0-9_-]{6,}$`)

// Artist loads an artist page (browse id UC…). The songs come from the
// artist's song list (up to 100, with durations).
func (c *Client) Artist(ctx context.Context, browseID string) (*ArtistPage, error) {
	if !strings.HasPrefix(browseID, "UC") || !browseIDRe.MatchString(browseID) {
		return nil, errors.New("youtube music: invalid artist id")
	}
	root, _, err := c.post(ctx, "browse", map[string]any{"browseId": browseID})
	if err != nil {
		return nil, err
	}
	p := &ArtistPage{Artist: Artist{BrowseID: browseID}, Songs: []Song{}, Albums: []Album{}}
	var hdr []map[string]any
	collect(root, "musicImmersiveHeaderRenderer", &hdr)
	collect(root, "musicVisualHeaderRenderer", &hdr)
	if len(hdr) > 0 {
		p.Name = str(path(hdr[0], "title", "runs", 0, "text"))
		// a wide banner (e.g. =w2880-h1200): half the size is enough
		p.Thumbnail = sizeRe.ReplaceAllString(thumbnail(hdr[0], 0), "=w1440-h600")
	}
	if p.Name == "" {
		return nil, errors.New("youtube music: unknown artist page format")
	}
	var shelves []map[string]any
	collect(root, "musicShelfRenderer", &shelves)
	songsList := ""
	for _, sh := range shelves {
		if id := str(path(sh, "title", "runs", 0, "navigationEndpoint", "browseEndpoint", "browseId")); strings.HasPrefix(id, "VL") {
			songsList = id
		}
		if len(p.Songs) == 0 { // top songs as fallback (without durations)
			var rows []map[string]any
			collect(sh, "musicResponsiveListItemRenderer", &rows)
			for _, r := range rows {
				if s, ok := parseListSong(r, nil); ok {
					p.Songs = append(p.Songs, s)
				}
			}
		}
	}
	if songsList != "" {
		if r2, _, err := c.post(ctx, "browse", map[string]any{"browseId": songsList}); err == nil {
			var rows []map[string]any
			collect(r2, "musicResponsiveListItemRenderer", &rows)
			var all []Song
			for _, r := range rows {
				if s, ok := parseListSong(r, nil); ok {
					all = append(all, s)
				}
			}
			if len(all) > 0 {
				p.Songs = all
			}
		}
	}
	// a channel has no song list: its videos and playlists are shown instead
	p.Channel = len(p.Songs) == 0
	var carousels []map[string]any
	collect(root, "musicCarouselShelfRenderer", &carousels)
	for _, car := range carousels {
		title := str(path(car, "header", "musicCarouselShelfBasicHeaderRenderer", "title", "runs", 0, "text"))
		var items []map[string]any
		collect(car, "musicTwoRowItemRenderer", &items)
		kind := ""
		switch {
		case strings.EqualFold(title, "Albums"):
			kind = "Album"
		case strings.HasPrefix(strings.ToLower(title), "singles"):
			kind = "Single"
		case p.Channel && strings.EqualFold(title, "Videos"):
			for _, it := range items {
				if s, ok := parseTwoRowVideo(it, p.Name, browseID); ok {
					p.Songs = append(p.Songs, s)
				}
			}
			continue
		case p.Channel && strings.EqualFold(title, "Playlists"):
			for _, it := range items {
				if pl, ok := parseTwoRowPlaylist(it, p.Name); ok {
					p.Playlists = append(p.Playlists, pl)
				}
			}
			continue
		default:
			continue
		}
		for _, it := range items {
			if a, ok := parseTwoRowAlbum(it, kind, p.Name); ok {
				p.Albums = append(p.Albums, a)
			}
		}
	}
	return p, nil
}

// twoRowThumbnail returns the largest picture of a card.
func twoRowThumbnail(it map[string]any) string {
	list, _ := path(it, "thumbnailRenderer", "musicThumbnailRenderer", "thumbnail", "thumbnails").([]any)
	if len(list) == 0 {
		return ""
	}
	return sizeRe.ReplaceAllString(str(path(list[len(list)-1], "url")), "=w544-h544")
}

// parseTwoRowVideo reads a video card of a channel page. The cards show no
// duration.
func parseTwoRowVideo(it map[string]any, channel, channelID string) (Song, bool) {
	s := Song{VideoID: str(path(it, "navigationEndpoint", "watchEndpoint", "videoId")), Title: joinText(columnText(path(it, "title"))),
		Artists: []string{channel}, ArtistID: channelID, Thumbnail: twoRowThumbnail(it)}
	if s.VideoID == "" || s.Title == "" {
		return Song{}, false
	}
	return s, true
}

// parseTwoRowPlaylist reads a playlist card of a channel page.
func parseTwoRowPlaylist(it map[string]any, author string) (Playlist, bool) {
	id := strings.TrimPrefix(str(path(it, "navigationEndpoint", "browseEndpoint", "browseId")), "VL")
	p := Playlist{PlaylistID: id, Title: joinText(columnText(path(it, "title"))), Author: author, Thumbnail: twoRowThumbnail(it)}
	if !playlistIDRe.MatchString(id) || p.Title == "" {
		return Playlist{}, false
	}
	for _, g := range groups(columnText(path(it, "subtitle"))) {
		if t := joinText(g); strings.HasSuffix(t, " views") {
			p.Views = t
		}
	}
	return p, true
}

// AlbumPage is an album with its songs.
type AlbumPage struct {
	Album
	ArtistID string `json:"artistId"`
	Songs    []Song `json:"songs"`
}

// AlbumTracks loads an album page (browse id MPREb_…).
func (c *Client) AlbumTracks(ctx context.Context, browseID string) (*AlbumPage, error) {
	if !strings.HasPrefix(browseID, "MPRE") || !browseIDRe.MatchString(browseID) {
		return nil, errors.New("youtube music: invalid album id")
	}
	root, _, err := c.post(ctx, "browse", map[string]any{"browseId": browseID})
	if err != nil {
		return nil, err
	}
	var hdr []map[string]any
	collect(root, "musicResponsiveHeaderRenderer", &hdr)
	if len(hdr) == 0 {
		return nil, errors.New("youtube music: unknown album page format")
	}
	h := hdr[0]
	p := &AlbumPage{Album: Album{BrowseID: browseID, Title: joinText(columnText(path(h, "title")))}, Songs: []Song{}}
	p.Artist = joinText(columnText(path(h, "straplineTextOne")))
	p.ArtistID = firstBrowseID(path(h, "straplineTextOne"))
	sub := groups(columnText(path(h, "subtitle")))
	if len(sub) > 0 {
		p.Kind = joinText(sub[0])
	}
	if last := joinText(sub[len(sub)-1]); yearRe.MatchString(last) {
		p.Year = last
	}
	p.Thumbnail = thumbnail(h, 544)
	var ids []map[string]any
	collect(root, "watchPlaylistEndpoint", &ids)
	for _, m := range ids {
		if id := str(m["playlistId"]); strings.HasPrefix(id, "OLAK5uy_") {
			p.PlaylistID = id
			break
		}
	}
	var rows []map[string]any
	collect(root, "musicResponsiveListItemRenderer", &rows)
	for _, r := range rows {
		if s, ok := parseListSong(r, strings.Split(p.Artist, " & ")); ok {
			s.Album, s.AlbumID = p.Title, browseID
			if s.Thumbnail == "" {
				s.Thumbnail = p.Thumbnail
			}
			p.Songs = append(p.Songs, s)
		}
	}
	return p, nil
}

// firstBrowseID returns the first link target of a text object.
func firstBrowseID(v any) string {
	list, _ := path(v, "runs").([]any)
	for _, r := range list {
		if id := str(path(r, "navigationEndpoint", "browseEndpoint", "browseId")); id != "" {
			return id
		}
	}
	return ""
}

// parseListSong reads a song row of a list (artist songs, album tracks):
// title in column 0, artists and album as links, duration in a fixed column.
// defArtists is used when the row names no artist (album tracks).
func parseListSong(row map[string]any, defArtists []string) (Song, bool) {
	s := Song{VideoID: str(path(row, "playlistItemData", "videoId")), Title: joinText(columnRuns(row, 0))}
	if s.VideoID == "" || s.Title == "" {
		return Song{}, false
	}
	cols, _ := row["flexColumns"].([]any)
	for i := 1; i < len(cols); i++ {
		for _, r := range columnRuns(row, i) {
			switch {
			case r.isArtist():
				s.Artists = append(s.Artists, strings.TrimSpace(r.text))
				if s.ArtistID == "" {
					s.ArtistID = r.browseID
				}
			case r.pageType == "MUSIC_PAGE_TYPE_ALBUM":
				s.Album, s.AlbumID = strings.TrimSpace(r.text), r.browseID
			}
		}
	}
	if len(s.Artists) == 0 {
		if g := groups(columnRuns(row, 1)); len(g) > 0 && joinText(g[0]) != "" && !strings.HasSuffix(joinText(g[0]), "plays") {
			s.Artists = artistsOf(g[0])
		} else {
			s.Artists = defArtists
		}
	}
	fixed, _ := row["fixedColumns"].([]any)
	for i := range fixed {
		t := strings.TrimSpace(str(path(fixed[i], "musicResponsiveListItemFixedColumnRenderer", "text", "runs", 0, "text")))
		if durationRe.MatchString(t) {
			s.DurationMs = parseDuration(t)
		}
	}
	s.Thumbnail = thumbnail(row, 226)
	return s, true
}

// parseTwoRowAlbum reads an album card of an artist page.
func parseTwoRowAlbum(it map[string]any, kind, artist string) (Album, bool) {
	a := Album{Kind: kind, Artist: artist,
		Title:    joinText(columnText(path(it, "title"))),
		BrowseID: str(path(it, "title", "runs", 0, "navigationEndpoint", "browseEndpoint", "browseId")),
	}
	if a.BrowseID == "" {
		a.BrowseID = str(path(it, "navigationEndpoint", "browseEndpoint", "browseId"))
	}
	var ids []map[string]any
	collect(it, "watchPlaylistEndpoint", &ids)
	for _, m := range ids {
		if id := str(m["playlistId"]); id != "" {
			a.PlaylistID = id
			break
		}
	}
	for _, r := range columnText(path(it, "subtitle")) {
		if t := strings.TrimSpace(r.text); yearRe.MatchString(t) {
			a.Year = t
		} else if t == "EP" || t == "Single" || t == "Album" {
			a.Kind = t
		}
	}
	list, _ := path(it, "thumbnailRenderer", "musicThumbnailRenderer", "thumbnail", "thumbnails").([]any)
	if len(list) > 0 {
		a.Thumbnail = sizeRe.ReplaceAllString(str(path(list[len(list)-1], "url")), "=w544-h544")
	}
	if a.Title == "" || a.BrowseID == "" {
		return Album{}, false
	}
	return a, true
}

func columnText(v any) []run {
	list, _ := path(v, "runs").([]any)
	out := make([]run, 0, len(list))
	for _, r := range list {
		out = append(out, run{text: str(path(r, "text"))})
	}
	return out
}

// Playlist is a community playlist.
type Playlist struct {
	PlaylistID string `json:"playlistId"` // PL…, without the "VL" of its browse id
	Title      string `json:"title"`
	Author     string `json:"author"`
	Views      string `json:"views"`      // as YouTube shows it ("110M views"), may be empty
	TrackCount int    `json:"trackCount"` // 0 when unknown (search results)
	Thumbnail  string `json:"thumbnail"`
}

var (
	playlistIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{10,80}$`)
	tracksRe     = regexp.MustCompile(`^([\d,.]+) (tracks?|songs?)$`)
)

func parsePlaylist(row map[string]any) (Playlist, bool) {
	id := strings.TrimPrefix(str(path(row, "navigationEndpoint", "browseEndpoint", "browseId")), "VL")
	p := Playlist{PlaylistID: id, Title: joinText(columnRuns(row, 0))}
	if !playlistIDRe.MatchString(id) || p.Title == "" {
		return Playlist{}, false
	}
	gs := groups(columnRuns(row, 1))
	// "Author • 110M views", in mixed results "Playlist • Author • …"
	if len(gs) > 1 && strings.EqualFold(joinText(gs[0]), "Playlist") {
		gs = gs[1:]
	}
	if len(gs) > 0 {
		p.Author = joinText(gs[0])
	}
	for _, g := range gs[1:] {
		t := joinText(g)
		switch {
		case strings.HasSuffix(t, " views"):
			p.Views = t
		case tracksRe.MatchString(t):
			p.TrackCount = trackCount(t)
		}
	}
	p.Thumbnail = thumbnail(row, 544)
	return p, true
}

func trackCount(t string) int {
	m := tracksRe.FindStringSubmatch(t)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.NewReplacer(",", "", ".", "").Replace(m[1]))
	return n
}

// PlaylistPage is a playlist with its songs (the first answer: up to 100).
type PlaylistPage struct {
	Playlist
	Songs []Song `json:"songs"`
}

// Playlist loads a community playlist (id PL…, with or without "VL").
func (c *Client) Playlist(ctx context.Context, id string) (*PlaylistPage, error) {
	id = strings.TrimPrefix(id, "VL")
	if !playlistIDRe.MatchString(id) {
		return nil, errors.New("youtube music: invalid playlist id")
	}
	root, _, err := c.post(ctx, "browse", map[string]any{"browseId": "VL" + id})
	if err != nil {
		return nil, err
	}
	var hdr []map[string]any
	collect(root, "musicResponsiveHeaderRenderer", &hdr)
	if len(hdr) == 0 {
		return nil, errors.New("youtube music: unknown playlist page format")
	}
	h := hdr[0]
	p := &PlaylistPage{Playlist: Playlist{PlaylistID: id, Title: joinText(columnText(path(h, "title")))}, Songs: []Song{}}
	p.Author = strings.TrimSpace(str(path(h, "facepile", "avatarStackViewModel", "text", "content")))
	if p.Author == "" {
		p.Author = joinText(columnText(path(h, "straplineTextOne")))
	}
	for _, g := range groups(columnText(path(h, "secondSubtitle"))) {
		t := joinText(g)
		switch {
		case strings.HasSuffix(t, " views"):
			p.Views = t
		case tracksRe.MatchString(t):
			p.TrackCount = trackCount(t)
		}
	}
	p.Thumbnail = thumbnail(h, 544)
	var shelves []map[string]any
	collect(root, "musicPlaylistShelfRenderer", &shelves)
	for _, sh := range shelves {
		var rows []map[string]any
		collect(sh, "musicResponsiveListItemRenderer", &rows)
		for _, r := range rows {
			if s, ok := parseListSong(r, nil); ok {
				p.Songs = append(p.Songs, s)
			}
		}
	}
	return p, nil
}

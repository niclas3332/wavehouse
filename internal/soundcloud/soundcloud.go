// Package soundcloud reads SoundCloud's web API (api-v2.soundcloud.com), the
// one soundcloud.com itself uses: search, users, their tracks and albums. The
// client id is read from the scripts of soundcloud.com (as yt-dlp does) and
// read again when SoundCloud rejects it. Audio is not loaded here (yt-dlp does
// that); callers fall back to yt-dlp when this API fails.
package soundcloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	apiURL    = "https://api-v2.soundcloud.com"
	homeURL   = "https://soundcloud.com/"
	userAgent = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"
)

var (
	scriptRe   = regexp.MustCompile(`https://a-v2\.sndcdn\.com/assets/[^"]+\.js`)
	clientIDRe = regexp.MustCompile(`client_id:"([A-Za-z0-9]{32})"`)
)

// ErrNoClientID is returned when soundcloud.com has no readable client id.
var ErrNoClientID = errors.New("soundcloud: no client id found on soundcloud.com")

// Client calls SoundCloud.
type Client struct {
	HTTP *http.Client

	mu       sync.Mutex
	clientID string
}

// New creates a client with a 15 s timeout.
func New() *Client { return &Client{HTTP: &http.Client{Timeout: 15 * time.Second}} }

// User is a SoundCloud account.
type User struct {
	ID           int64  `json:"id"`
	Permalink    string `json:"permalink"`
	Username     string `json:"username"`
	AvatarURL    string `json:"avatar_url"`
	City         string `json:"city"`
	CountryCode  string `json:"country_code"`
	Followers    int    `json:"followers_count"`
	PermalinkURL string `json:"permalink_url"`
	Visuals      *struct {
		Visuals []struct {
			URL string `json:"visual_url"`
		} `json:"visuals"`
	} `json:"visuals"`
}

// Banner returns the profile banner ("" when none).
func (u *User) Banner() string {
	if u.Visuals == nil || len(u.Visuals.Visuals) == 0 {
		return ""
	}
	return u.Visuals.Visuals[0].URL
}

// Track is a SoundCloud track.
type Track struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	Duration     int    `json:"duration"` // ms
	ArtworkURL   string `json:"artwork_url"`
	PermalinkURL string `json:"permalink_url"`
	Policy       string `json:"policy"` // ALLOW, MONETIZE, SNIP (30 s preview only), BLOCK
	Genre        string `json:"genre"`
	User         User   `json:"user"`
	Publisher    *struct {
		Artist     string `json:"artist"`
		AlbumTitle string `json:"album_title"`
	} `json:"publisher_metadata"`
	Media struct {
		Transcodings []Transcoding `json:"transcodings"`
	} `json:"media"`
}

// Transcoding is one stream of a track.
type Transcoding struct {
	Preset  string `json:"preset"` // aac_160k, mp3_1_0, opus_0_0, …
	Snipped bool   `json:"snipped"`
	Format  struct {
		Protocol string `json:"protocol"`  // progressive, hls, ctr-encrypted-hls, cbc-encrypted-hls
		MimeType string `json:"mime_type"` // audio/mp4; codecs="mp4a.40.2", audio/mpeg, audio/ogg; codecs="opus"
	} `json:"format"`
}

// plain reports a stream without encryption (yt-dlp can load it).
func (tc Transcoding) plain() bool {
	return tc.Format.Protocol == "progressive" || tc.Format.Protocol == "hls"
}

// Restrictions of a track.
const (
	DRM     = "drm"     // only encrypted streams: SoundCloud plays it, nobody can download it
	Preview = "preview" // 30 s preview only (SoundCloud Go+)
	Blocked = "blocked" // not available in this country
)

// Restriction returns why the track cannot be downloaded ("" when it can).
func (t *Track) Restriction() string {
	switch t.Policy {
	case "BLOCK":
		return Blocked
	case "SNIP":
		return Preview
	}
	plain, some := false, false
	for _, tc := range t.Media.Transcodings {
		some = true
		if tc.plain() && !tc.Snipped {
			plain = true
		}
	}
	switch {
	case plain:
		return ""
	case some:
		return DRM
	}
	return Blocked
}

// Quality estimates the best downloadable stream: bitrate in kbit/s and codec
// (aac, mp3, opus). 0 when there is none.
func (t *Track) Quality() (int, string) {
	kbps, codec := 0, ""
	for _, tc := range t.Media.Transcodings {
		if !tc.plain() || tc.Snipped {
			continue
		}
		k, c := 0, ""
		mime := strings.ToLower(tc.Format.MimeType)
		switch {
		case strings.Contains(tc.Preset, "aac_160"):
			k, c = 160, "aac"
		case strings.Contains(mime, "mp4"):
			k, c = 128, "aac"
		case strings.Contains(mime, "mpeg"):
			k, c = 128, "mp3"
		case strings.Contains(mime, "opus"):
			k, c = 64, "opus"
		}
		if k > kbps || (k == kbps && c == "aac") {
			kbps, codec = k, c
		}
	}
	return kbps, codec
}

// Full reports whether the track came with its data (album track lists only
// carry the id for most tracks).
func (t *Track) Full() bool { return t.Title != "" }

// Loadable reports whether yt-dlp can download the full track: not blocked,
// not a 30 s preview, and at least one stream without encryption.
func (t *Track) Loadable() bool { return t.Duration > 0 && t.Restriction() == "" }

// Artist returns the credited artist (publisher data) or the uploader.
func (t *Track) Artist() string {
	if t.Publisher != nil && strings.TrimSpace(t.Publisher.Artist) != "" {
		return strings.TrimSpace(t.Publisher.Artist)
	}
	return t.User.Username
}

// Cover returns the artwork (or the uploader's avatar) in 500 px.
func (t *Track) Cover() string {
	if t.ArtworkURL != "" {
		return Large(t.ArtworkURL)
	}
	return Large(t.User.AvatarURL)
}

// Playlist is an album, EP, single or playlist ("set").
type Playlist struct {
	ID           int64   `json:"id"`
	Title        string  `json:"title"`
	SetType      string  `json:"set_type"` // album, ep, single, compilation, "" (playlist)
	ArtworkURL   string  `json:"artwork_url"`
	PermalinkURL string  `json:"permalink_url"`
	ReleaseDate  string  `json:"release_date"`
	DisplayDate  string  `json:"display_date"`
	TrackCount   int     `json:"track_count"`
	User         User    `json:"user"`
	Tracks       []Track `json:"tracks"`
}

// Year returns the release year ("" when unknown).
func (p *Playlist) Year() string {
	for _, d := range []string{p.ReleaseDate, p.DisplayDate} {
		if t, err := time.Parse(time.RFC3339, d); err == nil {
			return strconv.Itoa(t.Year())
		}
	}
	return ""
}

// Cover returns the artwork of the set, else of its first track.
func (p *Playlist) Cover() string {
	if p.ArtworkURL != "" {
		return Large(p.ArtworkURL)
	}
	for _, t := range p.Tracks {
		if t.ArtworkURL != "" {
			return Large(t.ArtworkURL)
		}
	}
	return Large(p.User.AvatarURL)
}

// Large turns an image URL ("…-large.jpg", 100 px) into the 500 px variant.
func Large(u string) string { return strings.Replace(u, "-large.", "-t500x500.", 1) }

// SearchTracks searches tracks: n results from offset on; more reports a next page.
func (c *Client) SearchTracks(ctx context.Context, q string, n, offset int) (list []Track, more bool, err error) {
	return search[Track](c, ctx, "/search/tracks", q, n, offset)
}

// SearchUsers searches accounts (see SearchTracks).
func (c *Client) SearchUsers(ctx context.Context, q string, n, offset int) (list []User, more bool, err error) {
	return search[User](c, ctx, "/search/users", q, n, offset)
}

// SearchAlbums searches albums, EPs and singles (see SearchTracks).
func (c *Client) SearchAlbums(ctx context.Context, q string, n, offset int) (list []Playlist, more bool, err error) {
	return search[Playlist](c, ctx, "/search/albums", q, n, offset)
}

// SearchPlaylists searches playlists, not albums (see SearchTracks).
func (c *Client) SearchPlaylists(ctx context.Context, q string, n, offset int) (list []Playlist, more bool, err error) {
	return search[Playlist](c, ctx, "/search/playlists", q, n, offset)
}

func search[T any](c *Client, ctx context.Context, path, q string, n, offset int) ([]T, bool, error) {
	var out struct {
		Collection []T    `json:"collection"`
		NextHref   string `json:"next_href"`
	}
	v := url.Values{"q": {q}, "limit": {strconv.Itoa(n)}}
	if offset > 0 {
		v.Set("offset", strconv.Itoa(offset))
	}
	err := c.get(ctx, path, v, &out)
	return out.Collection, out.NextHref != "" && len(out.Collection) > 0, err
}

// User loads an account by its permalink (soundcloud.com/<permalink>).
func (c *Client) User(ctx context.Context, permalink string) (*User, error) {
	var u struct {
		User
		Kind string `json:"kind"`
	}
	if err := c.get(ctx, "/resolve", url.Values{"url": {homeURL + permalink}}, &u); err != nil {
		return nil, err
	}
	if u.Kind != "user" || u.ID == 0 {
		return nil, fmt.Errorf("soundcloud: %q is no user (kind %q)", permalink, u.Kind)
	}
	return &u.User, nil
}

// UserTracks lists the newest tracks of an account.
func (c *Client) UserTracks(ctx context.Context, userID int64, n int) ([]Track, error) {
	var out struct {
		Collection []Track `json:"collection"`
	}
	err := c.get(ctx, fmt.Sprintf("/users/%d/tracks", userID), url.Values{"limit": {strconv.Itoa(n)}}, &out)
	return out.Collection, err
}

// UserAlbums lists the albums, EPs and singles of an account.
func (c *Client) UserAlbums(ctx context.Context, userID int64, n int) ([]Playlist, error) {
	var out struct {
		Collection []Playlist `json:"collection"`
	}
	err := c.get(ctx, fmt.Sprintf("/users/%d/albums", userID), url.Values{"limit": {strconv.Itoa(n)}}, &out)
	return out.Collection, err
}

// Playlist loads an album or playlist with the data of all its tracks.
func (c *Client) Playlist(ctx context.Context, id int64) (*Playlist, error) {
	var p Playlist
	if err := c.get(ctx, fmt.Sprintf("/playlists/%d", id), nil, &p); err != nil {
		return nil, err
	}
	// only the first tracks come with their data: load the others by id
	var missing []string
	for _, t := range p.Tracks {
		if !t.Full() {
			missing = append(missing, strconv.FormatInt(t.ID, 10))
		}
	}
	full := map[int64]Track{}
	for len(missing) > 0 {
		n := min(len(missing), 50)
		var list []Track
		if err := c.get(ctx, "/tracks", url.Values{"ids": {strings.Join(missing[:n], ",")}}, &list); err != nil {
			return nil, err
		}
		for _, t := range list {
			full[t.ID] = t
		}
		missing = missing[n:]
	}
	for i, t := range p.Tracks {
		if f, ok := full[t.ID]; ok && !t.Full() {
			p.Tracks[i] = f
		}
	}
	return &p, nil
}

// Track loads one track by id.
func (c *Client) Track(ctx context.Context, id int64) (*Track, error) {
	var list []Track
	if err := c.get(ctx, "/tracks", url.Values{"ids": {strconv.FormatInt(id, 10)}}, &list); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("soundcloud: track %d not found", id)
	}
	return &list[0], nil
}

// Playable reports for each set whether at least one of its tracks can be
// downloaded (false for empty sets). Sets list most tracks only by id: those
// are loaded (50 per request) only for sets not decided by their full tracks.
func (c *Client) Playable(ctx context.Context, sets []Playlist) (map[int64]bool, error) {
	out := map[int64]bool{}
	var missing []string
	need := map[int64][]int64{} // set → stub track ids
	for _, p := range sets {
		out[p.ID] = false
		for _, t := range p.Tracks {
			if t.Full() && t.Loadable() {
				out[p.ID] = true
				break
			}
		}
		if out[p.ID] {
			continue
		}
		for _, t := range p.Tracks {
			if !t.Full() {
				need[p.ID] = append(need[p.ID], t.ID)
				missing = append(missing, strconv.FormatInt(t.ID, 10))
			}
		}
	}
	loadable := map[int64]bool{}
	for len(missing) > 0 {
		n := min(len(missing), 50)
		var list []Track
		if err := c.get(ctx, "/tracks", url.Values{"ids": {strings.Join(missing[:n], ",")}}, &list); err != nil {
			return nil, err
		}
		for _, t := range list {
			loadable[t.ID] = t.Loadable()
		}
		missing = missing[n:]
	}
	for set, ids := range need {
		for _, id := range ids {
			if loadable[id] {
				out[set] = true
				break
			}
		}
	}
	return out, nil
}

// errRejected marks an answer that may mean an outdated client id.
var errRejected = errors.New("soundcloud: client id rejected")

// get calls the API; a rejected client id is read again once.
func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	for attempt := 0; ; attempt++ {
		id, err := c.id(ctx, attempt > 0)
		if err != nil {
			return err
		}
		err = c.call(ctx, path, q, id, out)
		if errors.Is(err, errRejected) && attempt == 0 {
			continue
		}
		return err
	}
}

func (c *Client) call(ctx context.Context, path string, q url.Values, clientID string, out any) error {
	v := url.Values{}
	for k, vs := range q {
		v[k] = vs
	}
	v.Set("client_id", clientID)
	data, status, err := c.fetch(ctx, apiURL+path+"?"+v.Encode(), 8<<20)
	if err != nil {
		return err
	}
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fmt.Errorf("%w (HTTP %d)", errRejected, status)
	case status != http.StatusOK:
		return fmt.Errorf("soundcloud: HTTP %d for %s", status, path)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("soundcloud: parse %s: %w", path, err)
	}
	return nil
}

// id returns the cached client id or reads it from soundcloud.com.
func (c *Client) id(ctx context.Context, refresh bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.clientID != "" && !refresh {
		return c.clientID, nil
	}
	home, status, err := c.fetch(ctx, homeURL, 4<<20)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("soundcloud: HTTP %d for the start page", status)
	}
	scripts := scriptRe.FindAllString(string(home), -1)
	// the id sits in one of the last scripts
	for i := len(scripts) - 1; i >= 0 && i >= len(scripts)-8; i-- {
		js, status, err := c.fetch(ctx, scripts[i], 16<<20)
		if err != nil || status != http.StatusOK {
			continue
		}
		if m := clientIDRe.FindSubmatch(js); m != nil {
			c.clientID = string(m[1])
			return c.clientID, nil
		}
	}
	return "", ErrNoClientID
}

func (c *Client) fetch(ctx context.Context, u string, limit int64) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json, text/javascript, */*")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("soundcloud: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, 0, fmt.Errorf("soundcloud: %w", err)
	}
	return data, resp.StatusCode, nil
}

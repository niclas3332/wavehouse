// Package bandcamp reads Bandcamp's public web APIs: the search of
// bandcamp.com and the mobile API (artist discography, album and track
// details with exact durations and stream addresses). Downloads go through
// yt-dlp.
package bandcamp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	searchURL = "https://bandcamp.com/api/bcsearch_public_api/1/autocomplete_elastic"
	mobileURL = "https://bandcamp.com/api/mobile/25/"
	userAgent = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"
)

// Client calls Bandcamp.
type Client struct {
	HTTP *http.Client
}

// New creates a client with a 20 s timeout.
func New() *Client { return &Client{HTTP: &http.Client{Timeout: 20 * time.Second}} }

// Filters of the search.
const (
	Tracks  = "t"
	Albums  = "a"
	Artists = "b"
)

// Result is a search result (track, album or artist).
type Result struct {
	Type     string `json:"type"` // t, a, b
	ID       int64  `json:"id"`
	BandID   int64  `json:"band_id"`
	AlbumID  int64  `json:"album_id"`
	Name     string `json:"name"`
	BandName string `json:"band_name"`
	Album    string `json:"album_name"`
	ArtID    int64  `json:"art_id"`        // cover of tracks and albums
	Image    string `json:"img"`           // artist image (the track/album img URLs lack the "a" prefix and fail)
	URL      string `json:"item_url_path"` // track or album page
	RootURL  string `json:"item_url_root"` // artist page
	Location string `json:"location"`
	Genre    string `json:"genre_name"`
}

// Search searches tracks, albums or artists (filter Tracks, Albums, Artists).
func (c *Client) Search(ctx context.Context, query, filter string) ([]Result, error) {
	var out struct {
		Auto struct {
			Results []Result `json:"results"`
		} `json:"auto"`
	}
	body := map[string]any{"search_text": strings.TrimSpace(query), "search_filter": filter, "full_page": false, "fan_id": nil}
	if err := c.do(ctx, http.MethodPost, searchURL, body, &out); err != nil {
		return nil, err
	}
	list := out.Auto.Results[:0]
	for _, r := range out.Auto.Results {
		if r.Type == filter {
			list = append(list, r)
		}
	}
	return list, nil
}

// Track is a track of an album or a single track.
type Track struct {
	ID       int64   `json:"track_id"`
	Title    string  `json:"title"`
	Number   int     `json:"track_num"`
	Duration float64 `json:"duration"` // seconds
	Artist   string  `json:"band_name"`
	URL      string  `json:"track_url"`
	Playable bool    `json:"is_streamable"`
	// Streams holds the audio addresses ("mp3-128"); they expire after a day.
	Streams map[string]string `json:"streaming_url"`
}

// Tralbum is an album or a single track with its tracks.
type Tralbum struct {
	ID       int64   `json:"id"`
	Type     string  `json:"type"` // a (album), t (track)
	Title    string  `json:"title"`
	Artist   string  `json:"tralbum_artist"`
	ArtID    int64   `json:"art_id"`
	URL      string  `json:"bandcamp_url"`
	Released int64   `json:"release_date"` // unix time
	Tracks   []Track `json:"tracks"`
	Band     struct {
		ID   int64  `json:"band_id"`
		Name string `json:"name"`
	} `json:"band"`
	Tags []struct {
		Name string `json:"name"`
	} `json:"tags"`
}

// Tralbum loads an album (kind "a") or a track (kind "t").
func (c *Client) Tralbum(ctx context.Context, kind string, bandID, id int64) (*Tralbum, error) {
	q := url.Values{"band_id": {strconv.FormatInt(bandID, 10)}, "tralbum_type": {kind}, "tralbum_id": {strconv.FormatInt(id, 10)}}
	var t Tralbum
	if err := c.do(ctx, http.MethodGet, mobileURL+"tralbum_details?"+q.Encode(), nil, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// Release is an album or track of an artist's discography.
type Release struct {
	ID       int64  `json:"item_id"`
	Type     string `json:"item_type"` // album, track
	Title    string `json:"title"`
	Artist   string `json:"artist_name"`
	BandName string `json:"band_name"`
	BandID   int64  `json:"band_id"`
	ArtID    int64  `json:"art_id"`
	Released string `json:"release_date"` // "16 Dec 2016 00:00:00 GMT"
}

// Band is an artist (or label) with its discography.
type Band struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	URL         string    `json:"bandcamp_url"`
	Location    string    `json:"location"`
	BioImageID  int64     `json:"bio_image_id"`
	Discography []Release `json:"discography"`
}

// Band loads an artist and its discography.
func (c *Client) Band(ctx context.Context, id int64) (*Band, error) {
	var b Band
	if err := c.do(ctx, http.MethodPost, mobileURL+"band_details", map[string]any{"band_id": id}, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// ArtURL returns the cover of an art id (size 2: 350 px, 10: 1200 px).
func ArtURL(artID int64) string {
	if artID == 0 {
		return ""
	}
	return fmt.Sprintf("https://f4.bcbits.com/img/a%010d_2.jpg", artID)
}

// ImageURL returns an artist image (image id, not art id).
func ImageURL(imageID int64) string {
	if imageID == 0 {
		return ""
	}
	return fmt.Sprintf("https://f4.bcbits.com/img/%010d_23.jpg", imageID)
}

// Year returns the year of a release date like "16 Dec 2016 00:00:00 GMT".
func (r Release) Year() string {
	if t, err := time.Parse("02 Jan 2006 15:04:05 MST", r.Released); err == nil {
		return strconv.Itoa(t.Year())
	}
	return ""
}

func (c *Client) do(ctx context.Context, method, u string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("bandcamp: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("bandcamp: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("bandcamp: HTTP %d", resp.StatusCode)
	}
	var e struct {
		Error        bool   `json:"error"`
		ErrorMessage string `json:"error_message"`
	}
	if json.Unmarshal(data, &e) == nil && e.Error {
		return fmt.Errorf("bandcamp: %s", e.ErrorMessage)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("bandcamp: parse response: %w", err)
	}
	return nil
}

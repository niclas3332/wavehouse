package sources

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// YourSpotify reads the playlist backups of a yourspotify-mcp installation
// (https://github.com/niclas3332/yourspotify-mcp) with an API key.
type YourSpotify struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// NewYourSpotify creates a client.
func NewYourSpotify(baseURL, apiKey string) *YourSpotify {
	return &YourSpotify{BaseURL: strings.TrimRight(baseURL, "/"), APIKey: apiKey, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

func (y *YourSpotify) get(ctx context.Context, method, path string, out any) error {
	h := http.Header{}
	h.Set("Authorization", "Bearer "+y.APIKey)
	return doJSON(ctx, y.HTTP, method, y.BaseURL+"/api/ext/v1"+path, h, out)
}

type ysPlaylist struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Image      *string `json:"image"`
	IsLiked    bool    `json:"isLiked"`
	TrackCount int     `json:"trackCount"`
	Readable   bool    `json:"readable"`
	Deleted    bool    `json:"deleted"`
	Owner      *struct {
		Name string `json:"name"`
	} `json:"owner"`
	LatestVersionID *int64 `json:"latestVersionId"`
}

func (p ysPlaylist) convert() Playlist {
	out := Playlist{ID: p.ID, Name: p.Name, IsLiked: p.IsLiked, TrackCount: p.TrackCount,
		Readable: p.Readable && p.LatestVersionID != nil}
	if p.Image != nil {
		out.Image = *p.Image
	}
	if p.Owner != nil {
		out.Owner = p.Owner.Name
	}
	if p.LatestVersionID != nil {
		out.Version = strconv.FormatInt(*p.LatestVersionID, 10)
	}
	return out
}

// Playlists lists the backed up playlists (deleted ones are left out).
func (y *YourSpotify) Playlists(ctx context.Context) ([]Playlist, error) {
	var list []ysPlaylist
	if err := y.get(ctx, http.MethodGet, "/playlists", &list); err != nil {
		return nil, err
	}
	out := make([]Playlist, 0, len(list))
	for _, p := range list {
		if !p.Deleted {
			out = append(out, p.convert())
		}
	}
	return out, nil
}

// Content returns the tracks of the newest version of a playlist.
func (y *YourSpotify) Content(ctx context.Context, id string) (*Content, error) {
	var res struct {
		Playlist ysPlaylist `json:"playlist"`
		Tracks   []struct {
			AddedAt *time.Time `json:"addedAt"`
			ID      string     `json:"id"`
			Name    string     `json:"name"`
			Artists []struct {
				Name string `json:"name"`
			} `json:"artists"`
			Album struct {
				Name  string  `json:"name"`
				Image *string `json:"image"`
			} `json:"album"`
			DurationMs int    `json:"duration_ms"`
			ISRC       string `json:"isrc"`
		} `json:"tracks"`
	}
	if err := y.get(ctx, http.MethodGet, "/playlists/"+url.PathEscape(id), &res); err != nil {
		return nil, err
	}
	c := &Content{Playlist: res.Playlist.convert(), Tracks: make([]Track, 0, len(res.Tracks))}
	for _, t := range res.Tracks {
		tr := Track{ExternalID: t.ID, Title: t.Name, Album: t.Album.Name, DurationMs: t.DurationMs, ISRC: t.ISRC,
			AddedAt: t.AddedAt}
		for _, a := range t.Artists {
			tr.Artists = append(tr.Artists, a.Name)
		}
		if t.Album.Image != nil {
			tr.CoverURL = *t.Album.Image
		}
		c.Tracks = append(c.Tracks, tr)
	}
	return c, nil
}

// Refresh starts a backup in YourSpotify and waits up to 2 minutes until it
// has run (lastCheckedAt of the liked songs changes).
func (y *YourSpotify) Refresh(ctx context.Context) error {
	before, err := y.lastChecked(ctx)
	if err != nil {
		return err
	}
	if err := y.get(ctx, http.MethodPost, "/backups/run", nil); err != nil {
		return err
	}
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
		now, err := y.lastChecked(ctx)
		if err != nil {
			return err
		}
		if now.After(before) {
			return nil
		}
	}
	return nil // backup still running: go on with the current state
}

func (y *YourSpotify) lastChecked(ctx context.Context) (time.Time, error) {
	var list []struct {
		LastCheckedAt *time.Time `json:"lastCheckedAt"`
	}
	if err := y.get(ctx, http.MethodGet, "/playlists", &list); err != nil {
		return time.Time{}, err
	}
	var last time.Time
	for _, p := range list {
		if p.LastCheckedAt != nil && p.LastCheckedAt.After(last) {
			last = *p.LastCheckedAt
		}
	}
	return last, nil
}

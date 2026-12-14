// Package sources reads playlists from the playlist sources: a YourSpotify
// installation (API key) or Spotify directly (OAuth). YouTube playlists are
// read with yt-dlp in package jobs.
package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Playlist describes a playlist of a source.
type Playlist struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Image      string `json:"image"`
	Owner      string `json:"owner"`
	TrackCount int    `json:"trackCount"`
	IsLiked    bool   `json:"isLiked"`
	// Readable is false when the source cannot return the tracks (e.g.
	// followed Spotify playlists).
	Readable bool `json:"readable"`
	// Version changes when the content changes ("" = unknown, always reload).
	Version string `json:"version"`
}

// Track is a song of a playlist (Spotify metadata).
type Track struct {
	ExternalID string     // Spotify track id
	Title      string     //
	Artists    []string   //
	Album      string     //
	DurationMs int        //
	ISRC       string     //
	CoverURL   string     //
	AddedAt    *time.Time //
}

// Content is a playlist with its tracks.
type Content struct {
	Playlist Playlist
	Tracks   []Track
}

// Source reads playlists of one connected account.
type Source interface {
	Playlists(ctx context.Context) ([]Playlist, error)
	Content(ctx context.Context, id string) (*Content, error)
	// Refresh asks the source to load the newest state (may be a no-op).
	Refresh(ctx context.Context) error
}

// HTTPError is a non-2xx answer of a source.
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.Status, strings.TrimSpace(e.Body))
}

// IsStatus reports whether err is an HTTPError with the status.
func IsStatus(err error, status int) bool {
	var he *HTTPError
	return errors.As(err, &he) && he.Status == status
}

func doJSON(ctx context.Context, c *http.Client, method, url string, header http.Header, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return &HTTPError{Status: resp.StatusCode, Body: string(b)}
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

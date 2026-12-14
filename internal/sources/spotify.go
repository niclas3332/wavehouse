package sources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

// SpotifyScopes are the permissions the Spotify source asks for.
var SpotifyScopes = []string{"playlist-read-private", "playlist-read-collaborative", "user-library-read"}

// SpotifyEndpoint is Spotify's OAuth endpoint.
var SpotifyEndpoint = oauth2.Endpoint{
	AuthURL:  "https://accounts.spotify.com/authorize",
	TokenURL: "https://accounts.spotify.com/api/token",
}

const spotifyAPI = "https://api.spotify.com/v1"

// LikedID is the playlist id of the liked songs (same as YourSpotify).
const LikedID = "liked"

// Spotify reads playlists directly from the Spotify Web API (needs a Spotify
// app; in the "Personal" tier the app owner must have Premium).
type Spotify struct {
	client *http.Client
	ts     *notifyTokenSource
}

// notifyTokenSource calls onChange when the token was refreshed.
type notifyTokenSource struct {
	mu       sync.Mutex
	src      oauth2.TokenSource
	last     string
	onChange func(*oauth2.Token)
}

func (n *notifyTokenSource) Token() (*oauth2.Token, error) {
	t, err := n.src.Token()
	if err != nil {
		return nil, err
	}
	n.mu.Lock()
	changed := t.AccessToken != n.last
	n.last = t.AccessToken
	n.mu.Unlock()
	if changed && n.onChange != nil {
		n.onChange(t)
	}
	return t, nil
}

// NewSpotify creates a client for a stored token. onToken gets refreshed
// tokens so they can be stored again.
func NewSpotify(ctx context.Context, cfg *oauth2.Config, tok *oauth2.Token, onToken func(*oauth2.Token)) *Spotify {
	nts := &notifyTokenSource{src: cfg.TokenSource(ctx, tok), last: tok.AccessToken, onChange: onToken}
	c := oauth2.NewClient(ctx, oauth2.ReuseTokenSource(tok, nts))
	c.Timeout = 60 * time.Second
	return &Spotify{client: c, ts: nts}
}

func (s *Spotify) get(ctx context.Context, u string, out any) error {
	for attempt := 0; ; attempt++ {
		err := doJSON(ctx, s.client, http.MethodGet, u, nil, out)
		if !IsStatus(err, http.StatusTooManyRequests) || attempt >= 3 {
			return err
		}
		select { // rate limit: wait and retry
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(5*(attempt+1)) * time.Second):
		}
	}
}

type spImage struct {
	URL string `json:"url"`
}

type spTrack struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	IsLocal  bool   `json:"is_local"`
	Duration int    `json:"duration_ms"`
	Artists  []struct {
		Name string `json:"name"`
	} `json:"artists"`
	Album struct {
		Name   string    `json:"name"`
		Images []spImage `json:"images"`
	} `json:"album"`
	ExternalIDs map[string]string `json:"external_ids"`
}

func (t *spTrack) convert(added *time.Time) (Track, bool) {
	if t == nil || t.ID == "" || t.IsLocal || (t.Type != "" && t.Type != "track") {
		return Track{}, false
	}
	tr := Track{ExternalID: t.ID, Title: t.Name, Album: t.Album.Name, DurationMs: t.Duration,
		ISRC: t.ExternalIDs["isrc"], AddedAt: added}
	for _, a := range t.Artists {
		tr.Artists = append(tr.Artists, a.Name)
	}
	if len(t.Album.Images) > 0 {
		tr.CoverURL = t.Album.Images[0].URL
	}
	return tr, true
}

// Me returns the display name of the account.
func (s *Spotify) Me(ctx context.Context) (string, error) {
	var me struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	}
	if err := s.get(ctx, spotifyAPI+"/me", &me); err != nil {
		return "", err
	}
	if me.DisplayName != "" {
		return me.DisplayName, nil
	}
	return me.ID, nil
}

// Playlists lists the liked songs and the playlists of the account.
func (s *Spotify) Playlists(ctx context.Context) ([]Playlist, error) {
	var liked struct {
		Total int `json:"total"`
		Items []struct {
			AddedAt string   `json:"added_at"`
			Track   *spTrack `json:"track"`
		} `json:"items"`
	}
	if err := s.get(ctx, spotifyAPI+"/me/tracks?limit=1", &liked); err != nil {
		return nil, err
	}
	likedVersion := strconv.Itoa(liked.Total)
	if len(liked.Items) > 0 && liked.Items[0].Track != nil {
		likedVersion += ":" + liked.Items[0].Track.ID + ":" + liked.Items[0].AddedAt
	}
	out := []Playlist{{ID: LikedID, Name: "Liked Songs", IsLiked: true, TrackCount: liked.Total, Readable: true, Version: likedVersion}}
	next := spotifyAPI + "/me/playlists?limit=50"
	for next != "" {
		var page struct {
			Next  string `json:"next"`
			Items []struct {
				ID         string    `json:"id"`
				Name       string    `json:"name"`
				Images     []spImage `json:"images"`
				SnapshotID string    `json:"snapshot_id"`
				Owner      struct {
					DisplayName string `json:"display_name"`
				} `json:"owner"`
				Items  *struct{ Total int } `json:"items"`
				Tracks *struct{ Total int } `json:"tracks"` // name before 02/2026
			} `json:"items"`
		}
		if err := s.get(ctx, next, &page); err != nil {
			return nil, err
		}
		for _, p := range page.Items {
			pl := Playlist{ID: p.ID, Name: p.Name, Owner: p.Owner.DisplayName, Readable: true, Version: p.SnapshotID}
			if len(p.Images) > 0 {
				pl.Image = p.Images[0].URL
			}
			if p.Items != nil {
				pl.TrackCount = p.Items.Total
			} else if p.Tracks != nil {
				pl.TrackCount = p.Tracks.Total
			}
			out = append(out, pl)
		}
		next = page.Next
	}
	return out, nil
}

// Content returns all tracks of a playlist or of the liked songs.
func (s *Spotify) Content(ctx context.Context, id string) (*Content, error) {
	var c Content
	if id == LikedID {
		c.Playlist = Playlist{ID: LikedID, Name: "Liked Songs", IsLiked: true, Readable: true}
		next := spotifyAPI + "/me/tracks?limit=50"
		for next != "" {
			var page struct {
				Next  string `json:"next"`
				Items []struct {
					AddedAt *time.Time `json:"added_at"`
					Track   *spTrack   `json:"track"`
				} `json:"items"`
			}
			if err := s.get(ctx, next, &page); err != nil {
				return nil, err
			}
			for _, it := range page.Items {
				if t, ok := it.Track.convert(it.AddedAt); ok {
					c.Tracks = append(c.Tracks, t)
				}
			}
			next = page.Next
		}
		c.Playlist.TrackCount = len(c.Tracks)
		return &c, nil
	}
	var meta struct {
		ID         string    `json:"id"`
		Name       string    `json:"name"`
		Images     []spImage `json:"images"`
		SnapshotID string    `json:"snapshot_id"`
	}
	if err := s.get(ctx, spotifyAPI+"/playlists/"+url.PathEscape(id)+"?fields=id,name,images,snapshot_id", &meta); err != nil {
		return nil, err
	}
	c.Playlist = Playlist{ID: meta.ID, Name: meta.Name, Readable: true, Version: meta.SnapshotID}
	if len(meta.Images) > 0 {
		c.Playlist.Image = meta.Images[0].URL
	}
	next := spotifyAPI + "/playlists/" + url.PathEscape(id) + "/items?limit=50"
	for next != "" {
		var page struct {
			Next  string `json:"next"`
			Items []struct {
				AddedAt *time.Time      `json:"added_at"`
				Item    json.RawMessage `json:"item"`
				Track   json.RawMessage `json:"track"` // name before 02/2026
			} `json:"items"`
		}
		if err := s.get(ctx, next, &page); err != nil {
			return nil, err
		}
		for _, it := range page.Items {
			raw := it.Item
			if len(raw) == 0 || string(raw) == "null" {
				raw = it.Track
			}
			var t spTrack
			if len(raw) == 0 || json.Unmarshal(raw, &t) != nil {
				continue
			}
			if tr, ok := t.convert(it.AddedAt); ok {
				c.Tracks = append(c.Tracks, tr)
			}
		}
		next = page.Next
	}
	c.Playlist.TrackCount = len(c.Tracks)
	return &c, nil
}

// Refresh is a no-op: the Spotify API is always current.
func (s *Spotify) Refresh(context.Context) error { return nil }

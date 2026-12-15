package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/niclas3332/wavehouse/internal/soundcloud"
	"github.com/niclas3332/wavehouse/internal/ytmusic"
)

type transport func(r *http.Request) (int, []byte)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f(r)
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body))}, nil
}

// fakeSoundCloud answers the client id lookup and /search/playlists.
func fakeSoundCloud(queries *[]url.Values) *soundcloud.Client {
	return &soundcloud.Client{HTTP: &http.Client{Transport: transport(func(r *http.Request) (int, []byte) {
		switch {
		case r.URL.Host == "soundcloud.com":
			return 200, []byte(`<script src="https://a-v2.sndcdn.com/assets/app.js"></script>`)
		case r.URL.Host == "a-v2.sndcdn.com":
			return 200, []byte(`x={client_id:"` + strings.Repeat("a", 32) + `"}`)
		case r.URL.Path == "/search/playlists":
			*queries = append(*queries, r.URL.Query())
			if r.URL.Query().Get("offset") == "20" {
				return 200, []byte(`{"collection":[{"id":13,"title":"Last","track_count":3,"user":{"permalink":"z","username":"Z"}}]}`)
			}
			return 200, []byte(`{"collection":[{"id":11,"title":"Phonk Drive","track_count":42,"permalink_url":"https://soundcloud.com/x/sets/a",
				"user":{"id":5,"permalink":"x","username":"X"}}],"next_href":"https://api-v2.soundcloud.com/search/playlists?offset=20"}`)
		}
		return 404, []byte(`{}`)
	})}}
}

func TestSoundCloudPlaylistSearchPages(t *testing.T) {
	var queries []url.Values
	s := &Service{SoundCloud: fakeSoundCloud(&queries)}
	r, err := s.Search(context.Background(), "soundcloud", KindPlaylists, "phonk", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Playlists) != 1 || r.Next != "20" {
		t.Fatalf("first page %+v", r)
	}
	p := r.Playlists[0]
	if p.ID != "11" || p.Kind != "Playlist" || p.Artist != "X" || p.TrackCount != 42 {
		t.Fatalf("playlist %+v", p)
	}
	r, err = s.Search(context.Background(), "soundcloud", KindPlaylists, "phonk", r.Next)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Playlists) != 1 || r.Next != "" || queries[1].Get("offset") != "20" {
		t.Fatalf("second page %+v, query %v", r, queries[1])
	}
	if _, err := s.Search(context.Background(), "soundcloud", KindPlaylists, "phonk", "-5"); !errors.Is(err, ErrInvalidID) {
		t.Fatalf("bad page: %v", err)
	}
}

func TestBandcampHasNoNextPage(t *testing.T) {
	s := &Service{} // no Bandcamp client: a request would panic
	r, err := s.Search(context.Background(), "bandcamp", KindSongs, "phonk", "2")
	if err != nil || len(r.Songs) != 0 || r.Next != "" {
		t.Fatalf("got %+v, %v", r, err)
	}
	if _, err := s.Search(context.Background(), "bandcamp", KindPlaylists, "phonk", ""); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("bandcamp playlists: %v", err)
	}
}

func TestYouTubePlaylistPage(t *testing.T) {
	data, err := os.ReadFile("../ytmusic/testdata/browse_playlist.json")
	if err != nil {
		t.Fatal(err)
	}
	var asked string
	music := &ytmusic.Client{HTTP: &http.Client{Transport: transport(func(r *http.Request) (int, []byte) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		asked, _ = body["browseId"].(string)
		return 200, data
	})}}
	s := &Service{Music: music}
	p, err := s.PlaylistPage(context.Background(), "youtube", "PLT7-N9uBlU2k2ewy7OFqFSWsStFJmVCgm")
	if err != nil {
		t.Fatal(err)
	}
	a := p.Album
	if asked != "VLPLT7-N9uBlU2k2ewy7OFqFSWsStFJmVCgm" || a.Kind != "Playlist" || a.Artist != "Phonk Time" || a.TrackCount != 69 ||
		a.PlaylistID != "PLT7-N9uBlU2k2ewy7OFqFSWsStFJmVCgm" || a.URL != "https://music.youtube.com/playlist?list=PLT7-N9uBlU2k2ewy7OFqFSWsStFJmVCgm" {
		t.Fatalf("playlist %+v", a)
	}
	if len(p.Songs) != 3 || p.Songs[0].Ref != "youtube:zeKCzmAKKP4" {
		t.Fatalf("songs %+v", p.Songs)
	}
}

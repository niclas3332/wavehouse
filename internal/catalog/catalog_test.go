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

func TestYouTubeVideoSearch(t *testing.T) {
	data, err := os.ReadFile("../ytmusic/testdata/search_videos.json")
	if err != nil {
		t.Fatal(err)
	}
	music := &ytmusic.Client{HTTP: &http.Client{Transport: transport(func(r *http.Request) (int, []byte) { return 200, data })}}
	s := &Service{Music: music}
	r, err := s.Search(context.Background(), "youtube", KindVideos, "Radetzky March", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Songs) != 3 || r.Next != "TOKEN2" || r.Songs[0].Ref != "youtube:ldE1bNY4A5A" || r.Songs[0].Service != "youtube" {
		t.Fatalf("videos %+v", r)
	}
	for _, service := range []string{"soundcloud", "bandcamp"} {
		if _, err := s.Search(context.Background(), service, KindVideos, "x", ""); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("%s videos: %v", service, err)
		}
	}
}

func TestYouTubeArtistSearchShowsChannels(t *testing.T) {
	profiles, err := os.ReadFile("../ytmusic/testdata/search_profiles.json")
	if err != nil {
		t.Fatal(err)
	}
	const filterProfiles = "EgWKAQJYAWoQEAMQBBAJEAoQBRAREBAQFQ%3D%3D"
	var asked []string
	music := &ytmusic.Client{HTTP: &http.Client{Transport: transport(func(r *http.Request) (int, []byte) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		params, _ := body["params"].(string)
		asked = append(asked, params)
		if params == filterProfiles {
			return 200, profiles
		}
		return 200, []byte(`{"contents":{"musicShelfRenderer":{"contents":[]}}}`) // no artists
	})}}
	s := &Service{Music: music}
	r, err := s.Search(context.Background(), "youtube", KindArtists, "Winds of Time", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Artists) != 0 || len(r.Channels) != 3 {
		t.Fatalf("artists %d, channels %d", len(r.Artists), len(r.Channels))
	}
	ch := r.Channels[0]
	if ch.ID != "UCPLcRlu9bRSCo0MTf2K7hYQ" || ch.Service != "youtube" || ch.URL != "https://music.youtube.com/channel/UCPLcRlu9bRSCo0MTf2K7hYQ" {
		t.Fatalf("channel %+v", ch)
	}
	asked = nil
	if _, err := s.Search(context.Background(), "youtube", KindArtists, "Winds of Time", "TOKEN"); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 {
		t.Fatalf("a next page asks only for artists, asked %v", asked)
	}
}

func TestYouTubeChannelPage(t *testing.T) {
	data, err := os.ReadFile("../ytmusic/testdata/browse_channel.json")
	if err != nil {
		t.Fatal(err)
	}
	music := &ytmusic.Client{HTTP: &http.Client{Transport: transport(func(r *http.Request) (int, []byte) { return 200, data })}}
	s := &Service{Music: music}
	p, err := s.ArtistPage(context.Background(), "youtube", "UCPLcRlu9bRSCo0MTf2K7hYQ")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Channel || len(p.Songs) != 3 || p.Songs[0].Ref != "youtube:kO3EKuPKFT0" || len(p.Playlists) != 3 {
		t.Fatalf("channel page %+v", p)
	}
	pl := p.Playlists[0]
	if pl.ID != "PLRwQJdZ3aExGu5s6S_R8hbyql_KSC3agd" || pl.Kind != "Playlist" || pl.Artist != "Winds of Time" {
		t.Fatalf("playlist %+v", pl)
	}
}

// channelFixtures answers the YouTube Music channel page, the video list of
// the YouTube web API (www, false: it fails) and its next page.
func channelFixtures(t *testing.T, www bool) *ytmusic.Client {
	read := func(name string) []byte {
		data, err := os.ReadFile("../ytmusic/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	page, videos, next := read("browse_channel.json"), read("browse_channel_videos.json"), read("browse_channel_videos_next.json")
	playlists, playlistsNext := read("browse_channel_playlists.json"), read("browse_channel_playlists_next.json")
	return &ytmusic.Client{HTTP: &http.Client{Transport: transport(func(r *http.Request) (int, []byte) {
		if r.URL.Host != "www.youtube.com" {
			return 200, page
		}
		if !www {
			return 500, nil
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch {
		case body["continuation"] == "TOKEN2":
			return 200, next
		case body["continuation"] == "PLTOKEN2":
			return 200, playlistsNext
		case body["params"] == "EglwbGF5bGlzdHPyBgQKAjoA" || body["params"] == "EglwbGF5bGlzdHPyBgQKAkIA":
			return 200, playlists
		}
		return 200, videos
	})}}
}

func TestYouTubeChannelVideosLoadMore(t *testing.T) {
	s := &Service{Music: channelFixtures(t, true)}
	p, err := s.ArtistPage(context.Background(), "youtube", "UCPLcRlu9bRSCo0MTf2K7hYQ")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Channel || len(p.Songs) != 3 || p.Next != "TOKEN2" {
		t.Fatalf("channel page %+v", p)
	}
	// all playlists of the channel from YouTube, by the channel
	if len(p.Playlists) != 4 || p.Playlists[0].ID != "PLRwQJdZ3aExGaIFMP8jSO8q-qvD-sGpRR" || p.Playlists[0].Artist != "Winds of Time" ||
		p.Playlists[0].TrackCount != 1 {
		t.Fatalf("playlists %+v", p.Playlists)
	}
	v := p.Songs[0]
	if v.Ref != "youtube:h_eoe--f5Jk" || v.Artist != "Winds of Time" || v.ArtistID != "UCPLcRlu9bRSCo0MTf2K7hYQ" || v.DurationMs != 959000 {
		t.Fatalf("first video %+v", v)
	}
	r, err := s.ChannelVideos(context.Background(), "youtube", "UCPLcRlu9bRSCo0MTf2K7hYQ", "TOKEN2")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Songs) != 2 || r.Next != "" || r.Songs[0].Artist != "Winds of Time" {
		t.Fatalf("next page %+v", r)
	}
	if _, err := s.ChannelVideos(context.Background(), "soundcloud", "x", "TOKEN2"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("soundcloud: %v", err)
	}
}

func TestYouTubeChannelVideosFallBack(t *testing.T) {
	s := &Service{Music: channelFixtures(t, false)}
	p, err := s.ArtistPage(context.Background(), "youtube", "UCPLcRlu9bRSCo0MTf2K7hYQ")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Songs) != 3 || p.Songs[0].Ref != "youtube:kO3EKuPKFT0" || p.Next != "" {
		t.Fatalf("without the web API the page keeps the videos of YouTube Music: %+v", p)
	}
	if len(p.Playlists) != 3 || p.Playlists[0].ID != "PLRwQJdZ3aExGu5s6S_R8hbyql_KSC3agd" {
		t.Fatalf("without the web API the page keeps the playlists of YouTube Music: %+v", p.Playlists)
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

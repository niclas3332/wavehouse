package ytmusic

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

// fixture answers every request with a file of testdata and records the
// request bodies.
type fixture struct {
	files  map[string]string // endpoint + "|" + continuation ("" for the first page) → file
	bodies []map[string]any
}

func (f *fixture) RoundTrip(r *http.Request) (*http.Response, error) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.bodies = append(f.bodies, body)
	endpoint := strings.TrimPrefix(r.URL.Path, "/youtubei/v1/")
	token, _ := body["continuation"].(string)
	name, ok := f.files[endpoint+"|"+token]
	if !ok {
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	}
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(data))}, nil
}

func newFixtureClient(files map[string]string) (*Client, *fixture) {
	f := &fixture{files: files}
	return &Client{HTTP: &http.Client{Transport: f}}, f
}

func TestPlaylistsSearchWithNextPage(t *testing.T) {
	c, f := newFixtureClient(map[string]string{
		"search|":       "search_playlists.json",
		"search|TOKEN2": "search_playlists_next.json",
	})
	list, next, err := c.PlaylistsPage(context.Background(), "phonk", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || next != "TOKEN2" {
		t.Fatalf("got %d playlists, next %q", len(list), next)
	}
	p := list[0]
	if p.PlaylistID != "PLT7-N9uBlU2k2ewy7OFqFSWsStFJmVCgm" || p.Title != "BEST PHONK MIX PLAYLIST - Phonk Music 2026" ||
		p.Author != "Phonk Time" || !strings.HasPrefix(p.Thumbnail, "https://") {
		t.Fatalf("first playlist %+v", p)
	}
	if f.bodies[0]["params"] != filterPlaylists || f.bodies[0]["query"] != "phonk" {
		t.Fatalf("first request %v", f.bodies[0])
	}
	list2, next2, err := c.PlaylistsPage(context.Background(), "phonk", "TOKEN2")
	if err != nil {
		t.Fatal(err)
	}
	if len(list2) != 2 || next2 != "" {
		t.Fatalf("second page: %d playlists, next %q", len(list2), next2)
	}
	if _, ok := f.bodies[1]["query"]; ok {
		t.Fatalf("a next page sends only the continuation: %v", f.bodies[1])
	}
}

func TestPlaylistPage(t *testing.T) {
	c, f := newFixtureClient(map[string]string{"browse|": "browse_playlist.json"})
	p, err := c.Playlist(context.Background(), "PLT7-N9uBlU2k2ewy7OFqFSWsStFJmVCgm")
	if err != nil {
		t.Fatal(err)
	}
	if f.bodies[0]["browseId"] != "VLPLT7-N9uBlU2k2ewy7OFqFSWsStFJmVCgm" {
		t.Fatalf("browse id %v", f.bodies[0]["browseId"])
	}
	if p.Title != "BEST PHONK MIX PLAYLIST - Phonk Music 2026" || p.Author != "Phonk Time" || p.TrackCount != 69 || p.Thumbnail == "" {
		t.Fatalf("header %+v", p.Playlist)
	}
	if len(p.Songs) != 3 {
		t.Fatalf("songs %d", len(p.Songs))
	}
	s := p.Songs[0]
	if s.VideoID != "zeKCzmAKKP4" || s.Title != "NO BATIDÃO (Slowed)" || strings.Join(s.Artists, ", ") != "ZXKAI, slxughter" ||
		s.Album != "NO BATIDÃO" || s.DurationMs != 108000 {
		t.Fatalf("first song %+v", s)
	}
}

func TestPlaylistRejectsBadID(t *testing.T) {
	c, _ := newFixtureClient(nil)
	for _, id := range []string{"", "x", "PL../../a", "VL" + strings.Repeat("a", 100)} {
		if _, err := c.Playlist(context.Background(), id); err == nil {
			t.Fatalf("id %q accepted", id)
		}
	}
}

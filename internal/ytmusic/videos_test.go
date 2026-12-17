package ytmusic

import (
	"context"
	"strings"
	"testing"
)

func TestVideosSearch(t *testing.T) {
	c, f := newFixtureClient(map[string]string{"search|": "search_videos.json"})
	list, next, err := c.VideosPage(context.Background(), "Radetzky March", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || next != "TOKEN2" {
		t.Fatalf("got %d videos, next %q", len(list), next)
	}
	v := list[0]
	if v.VideoID != "ldE1bNY4A5A" || v.Title != `"Radetzky March" - Austrian Military March` ||
		strings.Join(v.Artists, ", ") != "Get off my Channel Productions" || v.DurationMs != 142000 ||
		v.ArtistID != "UCh7lxxjEWTjyQPAq3W3e_sA" || !strings.HasPrefix(v.Thumbnail, "https://") {
		t.Fatalf("first video %+v", v)
	}
	if f.bodies[0]["params"] != filterVideos || f.bodies[0]["query"] != "Radetzky March" {
		t.Fatalf("request %v", f.bodies[0])
	}
}

// client returns the "client" object of the context a request sent.
func client(body map[string]any) map[string]any {
	ctx, _ := body["context"].(map[string]any)
	c, _ := ctx["client"].(map[string]any)
	return c
}

func TestRegionIsSent(t *testing.T) {
	c, f := newFixtureClient(map[string]string{"search|": "search_videos.json"})
	c.Region = "DK"
	if _, err := c.Songs(context.Background(), "x", 5); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Playlist(context.Background(), "PLT7-N9uBlU2k2ewy7OFqFSWsStFJmVCgm"); err == nil {
		t.Fatal("browse without fixture should fail")
	}
	for i, b := range f.bodies {
		if client(b)["gl"] != "DK" {
			t.Fatalf("request %d without region: %v", i, b["context"])
		}
	}
}

func TestNoRegionByDefault(t *testing.T) {
	c, f := newFixtureClient(map[string]string{"search|": "search_videos.json"})
	if _, err := c.Songs(context.Background(), "x", 5); err != nil {
		t.Fatal(err)
	}
	if _, ok := client(f.bodies[0])["gl"]; ok {
		t.Fatalf("region sent: %v", f.bodies[0]["context"])
	}
}

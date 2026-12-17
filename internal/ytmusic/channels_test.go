package ytmusic

import (
	"context"
	"strings"
	"testing"
)

func TestProfilesSearch(t *testing.T) {
	c, f := newFixtureClient(map[string]string{"search|": "search_profiles.json"})
	list, next, err := c.ProfilesPage(context.Background(), "Winds of Time", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || next != "TOKEN2" {
		t.Fatalf("got %d channels, next %q", len(list), next)
	}
	if a := list[0]; a.BrowseID != "UCPLcRlu9bRSCo0MTf2K7hYQ" || a.Name != "Winds of Time" || !strings.HasPrefix(a.Thumbnail, "https://") {
		t.Fatalf("first channel %+v", a)
	}
	if f.bodies[0]["params"] != filterProfiles {
		t.Fatalf("request %v", f.bodies[0])
	}
}

func TestChannelPage(t *testing.T) {
	c, _ := newFixtureClient(map[string]string{"browse|": "browse_channel.json"})
	p, err := c.Artist(context.Background(), "UCPLcRlu9bRSCo0MTf2K7hYQ")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Winds of Time" || !p.Channel || len(p.Albums) != 0 {
		t.Fatalf("channel %+v", p.Artist)
	}
	if len(p.Songs) != 3 {
		t.Fatalf("videos %d", len(p.Songs))
	}
	v := p.Songs[0]
	if v.VideoID != "kO3EKuPKFT0" || v.Title != "Preußens Gloria - Prussian March" || strings.Join(v.Artists, ", ") != "Winds of Time" ||
		v.ArtistID != "UCPLcRlu9bRSCo0MTf2K7hYQ" || !strings.HasPrefix(v.Thumbnail, "https://") {
		t.Fatalf("first video %+v", v)
	}
	if len(p.Playlists) != 3 {
		t.Fatalf("playlists %d", len(p.Playlists))
	}
	pl := p.Playlists[0]
	if pl.PlaylistID != "PLRwQJdZ3aExGu5s6S_R8hbyql_KSC3agd" || pl.Title != "Austria-Hungary" || pl.Author != "Winds of Time" ||
		!strings.HasPrefix(pl.Thumbnail, "https://") {
		t.Fatalf("first playlist %+v", pl)
	}
}

func TestChannelVideosPages(t *testing.T) {
	c, f := newFixtureClient(map[string]string{
		"browse|":       "browse_channel_videos.json",
		"browse|TOKEN2": "browse_channel_videos_next.json",
	})
	c.Region = "DK"
	list, next, err := c.ChannelVideos(context.Background(), "UCsXVk37bltHxD1rDPwtNM8Q", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || next != "TOKEN2" {
		t.Fatalf("got %d videos, next %q", len(list), next)
	}
	v := list[0]
	if v.VideoID != "h_eoe--f5Jk" || v.Title != "The Most Terrifying Virus on Earth" || v.DurationMs != 959000 ||
		!strings.HasPrefix(v.Thumbnail, "https://i.ytimg.com/") {
		t.Fatalf("first video %+v", v)
	}
	b := f.bodies[0]
	if b["browseId"] != "UCsXVk37bltHxD1rDPwtNM8Q" || b["params"] != channelVideosParams || client(b)["clientName"] != "WEB" || client(b)["gl"] != "DK" {
		t.Fatalf("first request %v", b)
	}
	list2, next2, err := c.ChannelVideos(context.Background(), "UCsXVk37bltHxD1rDPwtNM8Q", "TOKEN2")
	if err != nil {
		t.Fatal(err)
	}
	if len(list2) != 2 || next2 != "" || list2[0].VideoID != "dKm7T13X7n4" {
		t.Fatalf("second page %d videos, next %q", len(list2), next2)
	}
	if _, ok := f.bodies[1]["browseId"]; ok || f.bodies[1]["continuation"] != "TOKEN2" {
		t.Fatalf("a next page sends only the continuation: %v", f.bodies[1])
	}
}

func TestChannelVideosRejectsBadID(t *testing.T) {
	c, _ := newFixtureClient(nil)
	for _, id := range []string{"", "PLRwQJdZ3aExGu5s6S_R8hbyql_KSC3agd", "UC../../x"} {
		if _, _, err := c.ChannelVideos(context.Background(), id, ""); err == nil {
			t.Fatalf("id %q accepted", id)
		}
	}
}

func TestChannelPlaylistsAllPages(t *testing.T) {
	c, f := newFixtureClient(map[string]string{
		"browse|":         "browse_channel_playlists.json",
		"browse|PLTOKEN2": "browse_channel_playlists_next.json",
	})
	list, err := c.ChannelPlaylists(context.Background(), "UCPLcRlu9bRSCo0MTf2K7hYQ")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 4 || len(f.bodies) != 2 {
		t.Fatalf("got %d playlists in %d requests", len(list), len(f.bodies))
	}
	p := list[0]
	if p.PlaylistID != "PLRwQJdZ3aExGaIFMP8jSO8q-qvD-sGpRR" || p.Title != "Preußen/Prussia" || p.TrackCount != 1 ||
		!strings.HasPrefix(p.Thumbnail, "https://i.ytimg.com/") {
		t.Fatalf("first playlist %+v", p)
	}
	if list[3].PlaylistID != "PLRwQJdZ3aExGu5s6S_R8hbyql_KSC3agd" || list[3].TrackCount != 4 {
		t.Fatalf("playlist of the second page %+v", list[3])
	}
	if f.bodies[0]["params"] != channelPlaylistsParams || f.bodies[1]["continuation"] != "PLTOKEN2" {
		t.Fatalf("requests %v / %v", f.bodies[0], f.bodies[1])
	}
}

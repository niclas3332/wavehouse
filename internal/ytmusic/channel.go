package ytmusic

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Tabs of a channel at YouTube.
const (
	channelVideosParams    = "EgZ2aWRlb3PyBgQKAjoA"
	channelPlaylistsParams = "EglwbGF5bGlzdHPyBgQKAkIA"
)

// maxPlaylistPages limits how many pages of a channel's playlists are loaded.
const maxPlaylistPages = 5

var channelIDRe = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)

// ChannelVideos returns one page of the videos of a channel, newest first,
// and the token of the next page ("" when there is none). YouTube Music shows
// at most 10 videos of a channel, so the list comes from the web API of
// YouTube itself. The videos have no artist: the caller knows the channel.
func (c *Client) ChannelVideos(ctx context.Context, channelID, token string) ([]Song, string, error) {
	if !channelIDRe.MatchString(channelID) {
		return nil, "", errors.New("youtube: invalid channel id")
	}
	items, next, err := c.channelTab(ctx, channelID, channelVideosParams, token)
	if err != nil {
		return nil, "", err
	}
	out := []Song{}
	for _, it := range items {
		if s, ok := parseLockupVideo(it); ok {
			out = append(out, s)
		}
	}
	return out, next, nil
}

// ChannelPlaylists returns all playlists of a channel (at most
// maxPlaylistPages pages). The playlists have no author: the caller knows the
// channel.
func (c *Client) ChannelPlaylists(ctx context.Context, channelID string) ([]Playlist, error) {
	if !channelIDRe.MatchString(channelID) {
		return nil, errors.New("youtube: invalid channel id")
	}
	out, token := []Playlist{}, ""
	for range maxPlaylistPages {
		items, next, err := c.channelTab(ctx, channelID, channelPlaylistsParams, token)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			if p, ok := parseLockupPlaylist(it); ok {
				out = append(out, p)
			}
		}
		if next == "" {
			break
		}
		token = next
	}
	return out, nil
}

// channelTab loads one page of a channel tab (params) or, with a token, its
// next page. It returns the lockupViewModel objects of the list and the token
// of the next page ("" when there is none).
func (c *Client) channelTab(ctx context.Context, channelID, params, token string) ([]any, string, error) {
	payload := map[string]any{"browseId": channelID, "params": params}
	if token != "" {
		payload = map[string]any{"continuation": token}
	}
	root, _, err := c.call(ctx, webSite, "browse", payload)
	if err != nil {
		return nil, "", err
	}
	// the grid of the first page (videos: richGridRenderer, playlists:
	// gridRenderer), or the items appended by a next page
	var lists [][]any
	var rich, grids, appended []map[string]any
	collect(root, "richGridRenderer", &rich)
	collect(root, "gridRenderer", &grids)
	collect(root, "appendContinuationItemsAction", &appended)
	for _, g := range rich {
		l, _ := g["contents"].([]any)
		lists = append(lists, l)
	}
	for _, g := range grids {
		l, _ := g["items"].([]any)
		lists = append(lists, l)
	}
	for _, a := range appended {
		l, _ := a["continuationItems"].([]any)
		lists = append(lists, l)
	}
	var out []any
	next := ""
	for _, l := range lists {
		for _, item := range l {
			if v := path(item, "richItemRenderer", "content", "lockupViewModel"); v != nil {
				out = append(out, v)
			} else if v := path(item, "lockupViewModel"); v != nil {
				out = append(out, v)
			}
		}
		if len(l) > 0 {
			if t := str(path(l[len(l)-1], "continuationItemRenderer", "continuationEndpoint", "continuationCommand", "token")); t != "" {
				next = t
			}
		}
	}
	return out, next, nil
}

var videoCountRe = regexp.MustCompile(`^([\d,.]+) videos?$`)

// parseLockupPlaylist reads a playlist of a channel's playlist list.
func parseLockupPlaylist(v any) (Playlist, bool) {
	if str(path(v, "contentType")) != "LOCKUP_CONTENT_TYPE_PLAYLIST" {
		return Playlist{}, false
	}
	p := Playlist{PlaylistID: str(path(v, "contentId")), Title: strings.TrimSpace(str(path(v, "metadata", "lockupMetadataViewModel", "title", "content")))}
	if !playlistIDRe.MatchString(p.PlaylistID) || p.Title == "" {
		return Playlist{}, false
	}
	var badges []map[string]any
	collect(path(v, "contentImage"), "thumbnailBadgeViewModel", &badges)
	for _, b := range badges {
		if m := videoCountRe.FindStringSubmatch(strings.TrimSpace(str(b["text"]))); m != nil {
			p.TrackCount, _ = strconv.Atoi(strings.NewReplacer(",", "", ".", "").Replace(m[1]))
		}
	}
	var sources []map[string]any
	collect(path(v, "contentImage"), "image", &sources)
	if len(sources) > 0 {
		if list, _ := sources[0]["sources"].([]any); len(list) > 0 {
			p.Thumbnail = str(path(list[len(list)-1], "url"))
		}
	}
	return p, true
}

// parseLockupVideo reads a video of a channel's video list. Videos without a
// duration (live streams, premieres) are skipped: they cannot be downloaded.
func parseLockupVideo(v any) (Song, bool) {
	if str(path(v, "contentType")) != "LOCKUP_CONTENT_TYPE_VIDEO" {
		return Song{}, false
	}
	s := Song{VideoID: str(path(v, "contentId")), Title: strings.TrimSpace(str(path(v, "metadata", "lockupMetadataViewModel", "title", "content")))}
	var badges []map[string]any
	collect(path(v, "contentImage"), "thumbnailBadgeViewModel", &badges)
	for _, b := range badges {
		if t := strings.TrimSpace(str(b["text"])); durationRe.MatchString(t) {
			s.DurationMs = parseDuration(t)
		}
	}
	if sources, _ := path(v, "contentImage", "thumbnailViewModel", "image", "sources").([]any); len(sources) > 0 {
		s.Thumbnail = str(path(sources[len(sources)-1], "url"))
	}
	if s.VideoID == "" || s.Title == "" || s.DurationMs == 0 {
		return Song{}, false
	}
	return s, true
}

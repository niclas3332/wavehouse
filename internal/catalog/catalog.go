// Package catalog searches the music services (YouTube Music, SoundCloud,
// Bandcamp) and loads their artist and album pages in one format. Songs carry
// their media ref (to add them) and the address of the service's embedded
// player (to preview them in the browser without a download).
//
// The services' own web APIs are used first (fast, more data). They are not
// official: when one fails, the failure is recorded (package direct) and
// yt-dlp does the job where it can.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/niclas3332/wavehouse/internal/bandcamp"
	"github.com/niclas3332/wavehouse/internal/direct"
	"github.com/niclas3332/wavehouse/internal/media"
	"github.com/niclas3332/wavehouse/internal/soundcloud"
	"github.com/niclas3332/wavehouse/internal/ytdlp"
	"github.com/niclas3332/wavehouse/internal/ytmusic"
)

// Song is a song at a service.
type Song struct {
	Ref        string `json:"ref"`
	Service    string `json:"service"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	ArtistID   string `json:"artistId,omitempty"`
	Album      string `json:"album,omitempty"`
	AlbumID    string `json:"albumId,omitempty"` // for the album page of the service
	DurationMs int    `json:"durationMs"`
	Cover      string `json:"cover"`
	URL        string `json:"url"`              // page at the service
	Preview    string `json:"preview"`          // embedded player of the service
	Stream     string `json:"stream,omitempty"` // direct audio for the own preview player (Bandcamp)
	// Unavailable says why the song cannot be added: drm, preview (30 s
	// only), blocked (not in this country). It can still be previewed.
	Unavailable string `json:"unavailable,omitempty"`
}

// Album is an album, single or EP at a service.
type Album struct {
	Service    string `json:"service"`
	ID         string `json:"id"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	ArtistID   string `json:"artistId,omitempty"`
	Kind       string `json:"kind"` // Album, Single, EP, Playlist
	Year       string `json:"year"`
	Cover      string `json:"cover"`
	URL        string `json:"url"`
	PlaylistID string `json:"playlistId,omitempty"` // YouTube: playlist with the songs (import)
	TrackCount int    `json:"trackCount,omitempty"` // 0 when unknown
	// Locked: no song of the album can be added (empty, or all protected by
	// DRM, preview only or blocked). Only known for SoundCloud.
	Locked bool `json:"locked,omitempty"`
}

// Artist is an artist at a service.
type Artist struct {
	Service string `json:"service"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Cover   string `json:"cover"`
	URL     string `json:"url"`
	Detail  string `json:"detail,omitempty"` // location or genre
}

// Results of a search; only the asked kind is filled. Playlists use the album
// format with Kind "Playlist" and the author as Artist.
type Results struct {
	Songs     []Song   `json:"songs,omitempty"`
	Albums    []Album  `json:"albums,omitempty"`
	Artists   []Artist `json:"artists,omitempty"`
	Playlists []Album  `json:"playlists,omitempty"`
	// Channels: YouTube channels of people, shown below the artists (first
	// page of an artist search only).
	Channels []Artist `json:"channels,omitempty"`
	// Next is the page to ask for to get more results ("" when there are no more).
	Next string `json:"next,omitempty"`
}

// ArtistPage is an artist with songs and releases.
type ArtistPage struct {
	Artist Artist  `json:"artist"`
	Songs  []Song  `json:"songs"`
	Albums []Album `json:"albums"`
	// Channel: a YouTube channel; Songs are its videos, Playlists its playlists.
	Channel   bool    `json:"channel,omitempty"`
	Playlists []Album `json:"playlists,omitempty"`
	// Next: page of ChannelVideos with more videos ("" when there are no more).
	Next string `json:"next,omitempty"`
}

// AlbumPage is an album with its songs.
type AlbumPage struct {
	Album Album  `json:"album"`
	Songs []Song `json:"songs"`
}

// Kinds of a search.
const (
	KindSongs   = "songs"
	KindAlbums  = "albums"
	KindArtists   = "artists"
	KindPlaylists = "playlists"
	KindVideos    = "videos" // YouTube only; the videos come as songs
)

// ErrUnsupported is returned for a kind a service does not offer.
var ErrUnsupported = errors.New("not offered by this service")

// ErrInvalidID is returned for a malformed artist or album id.
var ErrInvalidID = errors.New("invalid id")

// Service searches the services.
type Service struct {
	Music      *ytmusic.Client
	Bandcamp   *bandcamp.Client
	SoundCloud *soundcloud.Client
	Yt         *ytdlp.Runner
	Direct     *direct.Tracker // failures of the web APIs (may be nil)

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	v   any
	exp time.Time
}

const cacheTTL = 15 * time.Minute

// remember returns the cached value of key or loads and caches it.
func remember[T any](s *Service, key string, load func() (T, error)) (T, error) {
	s.mu.Lock()
	if c, ok := s.cache[key]; ok && time.Now().Before(c.exp) {
		s.mu.Unlock()
		return c.v.(T), nil
	}
	s.mu.Unlock()
	v, err := load()
	if err != nil {
		return v, err
	}
	s.mu.Lock()
	if s.cache == nil || len(s.cache) > 500 {
		s.cache = map[string]cached{}
	}
	s.cache[key] = cached{v: v, exp: time.Now().Add(cacheTTL)}
	s.mu.Unlock()
	return v, nil
}

// Search searches one service for songs, albums, artists or playlists. page
// is "" for the first page, else the Next of the page before.
func (s *Service) Search(ctx context.Context, service, kind, query, page string) (*Results, error) {
	query = strings.TrimSpace(query)
	key := "search|" + service + "|" + kind + "|" + strings.ToLower(query) + "|" + page
	return remember(s, key, func() (*Results, error) {
		switch service {
		case media.YouTube:
			return s.searchYouTube(ctx, kind, query, page)
		case media.SoundCloud:
			offset := 0
			if page != "" {
				n, err := strconv.Atoi(page)
				if err != nil || n <= 0 || n > 10000 {
					return nil, ErrInvalidID
				}
				offset = n
			}
			return s.searchSoundCloud(ctx, kind, query, offset)
		case media.Bandcamp:
			if kind == KindPlaylists || kind == KindVideos {
				return nil, ErrUnsupported
			}
			if page != "" { // Bandcamp's search has one page only
				return &Results{}, nil
			}
			return s.searchBandcamp(ctx, kind, query)
		}
		return nil, ErrUnsupported
	})
}

// PlaylistPage loads a playlist of a service (YouTube Music, SoundCloud).
func (s *Service) PlaylistPage(ctx context.Context, service, id string) (*AlbumPage, error) {
	return remember(s, "playlist|"+service+"|"+id, func() (*AlbumPage, error) {
		switch service {
		case media.YouTube:
			return s.youtubePlaylist(ctx, id)
		case media.SoundCloud:
			p, err := s.soundcloudAlbum(ctx, id)
			if err != nil {
				return nil, err
			}
			p.Album.Kind = "Playlist"
			return p, nil
		}
		return nil, ErrUnsupported
	})
}

// ArtistPage loads an artist of a service.
func (s *Service) ArtistPage(ctx context.Context, service, id string) (*ArtistPage, error) {
	return remember(s, "artist|"+service+"|"+id, func() (*ArtistPage, error) {
		switch service {
		case media.YouTube:
			return s.youtubeArtist(ctx, id)
		case media.SoundCloud:
			return s.soundcloudArtist(ctx, id)
		case media.Bandcamp:
			return s.bandcampArtist(ctx, id)
		}
		return nil, ErrUnsupported
	})
}

// AlbumPage loads an album of a service.
func (s *Service) AlbumPage(ctx context.Context, service, id string) (*AlbumPage, error) {
	return remember(s, "album|"+service+"|"+id, func() (*AlbumPage, error) {
		switch service {
		case media.YouTube:
			return s.youtubeAlbum(ctx, id)
		case media.SoundCloud:
			return s.soundcloudAlbum(ctx, id)
		case media.Bandcamp:
			return s.bandcampAlbum(ctx, id)
		}
		return nil, ErrUnsupported
	})
}

// ---------- YouTube Music ----------

func youtubeSong(x ytmusic.Song) Song {
	ref := media.NewRef(media.YouTube, x.VideoID)
	return Song{Ref: ref.String(), Service: media.YouTube, Title: x.Title, Artist: strings.Join(x.Artists, ", "), ArtistID: x.ArtistID,
		Album: x.Album, AlbumID: x.AlbumID, DurationMs: x.DurationMs, Cover: x.Thumbnail, URL: ref.PageURL(), Preview: youtubePreview(x.VideoID)}
}

func youtubeAlbum(a ytmusic.Album, artistID string) Album {
	return Album{Service: media.YouTube, ID: a.BrowseID, Title: a.Title, Artist: a.Artist, ArtistID: artistID,
		Kind: a.Kind, Year: a.Year, Cover: a.Thumbnail, PlaylistID: a.PlaylistID,
		URL: "https://music.youtube.com/browse/" + url.PathEscape(a.BrowseID)}
}

// page is a list of results and the token of the next page.
type page[T any] struct {
	list []T
	next string
}

func ytPage[T any](load func() ([]T, string, error)) func() (page[T], error) {
	return func() (page[T], error) {
		list, next, err := load()
		return page[T]{list, next}, err
	}
}

func (s *Service) searchYouTube(ctx context.Context, kind, q, token string) (*Results, error) {
	r := &Results{}
	switch kind {
	case KindSongs:
		p, err := direct.Call(s.Direct, ctx, media.YouTube, "search songs", "yt-dlp", ytPage(func() ([]ytmusic.Song, string, error) {
			return s.Music.SongsPage(ctx, q, token)
		}))
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if token != "" {
				return nil, err
			}
			return s.searchYouTubeYtDlp(ctx, q)
		}
		r.Songs, r.Next = make([]Song, 0, len(p.list)), p.next
		for _, x := range p.list {
			r.Songs = append(r.Songs, youtubeSong(x))
		}
	case KindVideos:
		p, err := direct.Call(s.Direct, ctx, media.YouTube, "search videos", "", ytPage(func() ([]ytmusic.Song, string, error) {
			return s.Music.VideosPage(ctx, q, token)
		}))
		if err != nil {
			return nil, err
		}
		r.Songs, r.Next = make([]Song, 0, len(p.list)), p.next
		for _, x := range p.list {
			r.Songs = append(r.Songs, youtubeSong(x))
		}
	case KindAlbums:
		p, err := direct.Call(s.Direct, ctx, media.YouTube, "search albums", "", ytPage(func() ([]ytmusic.Album, string, error) {
			return s.Music.AlbumsPage(ctx, q, token)
		}))
		if err != nil {
			return nil, err
		}
		r.Albums, r.Next = make([]Album, 0, len(p.list)), p.next
		for _, a := range p.list {
			r.Albums = append(r.Albums, youtubeAlbum(a, ""))
		}
	case KindArtists:
		p, err := direct.Call(s.Direct, ctx, media.YouTube, "search artists", "", ytPage(func() ([]ytmusic.Artist, string, error) {
			return s.Music.ArtistsPage(ctx, q, token)
		}))
		if err != nil {
			return nil, err
		}
		r.Artists, r.Next = make([]Artist, 0, len(p.list)), p.next
		seen := map[string]bool{}
		for _, a := range p.list {
			r.Artists = append(r.Artists, youtubeArtistResult(a))
			seen[a.BrowseID] = true
		}
		if token == "" {
			// channels are a second list without further pages; without them the artists still show
			ch, err := direct.Call(s.Direct, ctx, media.YouTube, "search channels", "", ytPage(func() ([]ytmusic.Artist, string, error) {
				return s.Music.ProfilesPage(ctx, q, "")
			}))
			if err == nil {
				for _, a := range ch.list {
					if !seen[a.BrowseID] {
						r.Channels = append(r.Channels, youtubeArtistResult(a))
					}
				}
			}
		}
	case KindPlaylists:
		p, err := direct.Call(s.Direct, ctx, media.YouTube, "search playlists", "", ytPage(func() ([]ytmusic.Playlist, string, error) {
			return s.Music.PlaylistsPage(ctx, q, token)
		}))
		if err != nil {
			return nil, err
		}
		r.Playlists, r.Next = make([]Album, 0, len(p.list)), p.next
		for _, x := range p.list {
			r.Playlists = append(r.Playlists, youtubePlaylist(x))
		}
	default:
		return nil, ErrUnsupported
	}
	return r, nil
}

func youtubeArtistResult(a ytmusic.Artist) Artist {
	return Artist{Service: media.YouTube, ID: a.BrowseID, Name: a.Name, Cover: a.Thumbnail,
		URL: "https://music.youtube.com/channel/" + url.PathEscape(a.BrowseID)}
}

func youtubePlaylist(p ytmusic.Playlist) Album {
	return Album{Service: media.YouTube, ID: p.PlaylistID, Title: p.Title, Artist: p.Author, Kind: "Playlist", Cover: p.Thumbnail,
		URL: "https://music.youtube.com/playlist?list=" + url.QueryEscape(p.PlaylistID), PlaylistID: p.PlaylistID, TrackCount: p.TrackCount}
}

func (s *Service) youtubePlaylist(ctx context.Context, id string) (*AlbumPage, error) {
	p, err := direct.Call(s.Direct, ctx, media.YouTube, "playlist page", "", func() (*ytmusic.PlaylistPage, error) {
		return s.Music.Playlist(ctx, id)
	})
	if err != nil {
		return nil, err
	}
	out := &AlbumPage{Album: youtubePlaylist(p.Playlist), Songs: []Song{}}
	for _, x := range p.Songs {
		out.Songs = append(out.Songs, youtubeSong(x))
	}
	return out, nil
}

// searchYouTubeYtDlp searches songs with yt-dlp (when the web API fails).
func (s *Service) searchYouTubeYtDlp(ctx context.Context, q string) (*Results, error) {
	list, err := s.Yt.Search(ctx, q, 15, nil)
	if err != nil {
		return nil, err
	}
	r := &Results{Songs: []Song{}}
	for _, i := range list {
		ref := i.Ref()
		if ref.Service() != media.YouTube || !ref.Valid() {
			continue
		}
		r.Songs = append(r.Songs, Song{Ref: ref.String(), Service: media.YouTube, Title: i.TrackTitle(), Artist: i.ArtistName(),
			Album: i.Album, DurationMs: i.DurationMs(), Cover: i.Cover(300), URL: ref.PageURL(), Preview: youtubePreview(ref.ID())})
	}
	return r, nil
}

func youtubePreview(id string) string {
	return "https://www.youtube-nocookie.com/embed/" + url.PathEscape(id) + "?autoplay=1&playsinline=1"
}

func (s *Service) youtubeArtist(ctx context.Context, id string) (*ArtistPage, error) {
	p, err := direct.Call(s.Direct, ctx, media.YouTube, "artist page", "", func() (*ytmusic.ArtistPage, error) {
		return s.Music.Artist(ctx, id)
	})
	if err != nil {
		return nil, err
	}
	out := &ArtistPage{Artist: Artist{Service: media.YouTube, ID: id, Name: p.Name, Cover: p.Thumbnail,
		URL: "https://music.youtube.com/channel/" + url.PathEscape(id)}, Songs: []Song{}, Albums: []Album{}}
	for _, x := range p.Songs {
		song := youtubeSong(x)
		if song.ArtistID == "" {
			song.ArtistID = id
		}
		out.Songs = append(out.Songs, song)
	}
	for _, a := range p.Albums {
		out.Albums = append(out.Albums, youtubeAlbum(a, id))
	}
	out.Channel = p.Channel
	for _, pl := range p.Playlists {
		out.Playlists = append(out.Playlists, youtubePlaylist(pl))
	}
	if p.Channel {
		// YouTube Music shows at most 10 videos; the full list comes page by
		// page from YouTube. Without it the 10 stay.
		v, err := s.channelVideos(ctx, id, "")
		if err == nil && len(v.list) > 0 {
			out.Songs, out.Next = channelSongs(v.list, p.Name, id), v.next
		}
		// the same for the playlists: YouTube Music shows only some
		pls, err := direct.Call(s.Direct, ctx, media.YouTube, "channel playlists", "", func() ([]ytmusic.Playlist, error) {
			return s.Music.ChannelPlaylists(ctx, id)
		})
		if err == nil && len(pls) > 0 {
			out.Playlists = make([]Album, 0, len(pls))
			for _, pl := range pls {
				pl.Author = p.Name
				out.Playlists = append(out.Playlists, youtubePlaylist(pl))
			}
		}
	}
	return out, nil
}

func (s *Service) channelVideos(ctx context.Context, id, token string) (page[ytmusic.Song], error) {
	return direct.Call(s.Direct, ctx, media.YouTube, "channel videos", "", ytPage(func() ([]ytmusic.Song, string, error) {
		return s.Music.ChannelVideos(ctx, id, token)
	}))
}

// channelSongs turns videos of a channel into songs by the channel.
func channelSongs(list []ytmusic.Song, name, id string) []Song {
	out := make([]Song, 0, len(list))
	for _, x := range list {
		x.Artists, x.ArtistID = []string{name}, id
		out = append(out, youtubeSong(x))
	}
	return out
}

// ChannelVideos returns a further page of a YouTube channel's videos (page:
// the Next of the artist page or of the page before).
func (s *Service) ChannelVideos(ctx context.Context, service, id, page string) (*Results, error) {
	if service != media.YouTube {
		return nil, ErrUnsupported
	}
	return remember(s, "channelvideos|"+id+"|"+page, func() (*Results, error) {
		a, err := s.ArtistPage(ctx, service, id) // cached: gives the channel's name
		if err != nil {
			return nil, err
		}
		v, err := s.channelVideos(ctx, id, page)
		if err != nil {
			return nil, err
		}
		return &Results{Songs: channelSongs(v.list, a.Artist.Name, id), Next: v.next}, nil
	})
}

func (s *Service) youtubeAlbum(ctx context.Context, id string) (*AlbumPage, error) {
	p, err := direct.Call(s.Direct, ctx, media.YouTube, "album page", "", func() (*ytmusic.AlbumPage, error) {
		return s.Music.AlbumTracks(ctx, id)
	})
	if err != nil {
		return nil, err
	}
	out := &AlbumPage{Album: youtubeAlbum(p.Album, p.ArtistID), Songs: []Song{}}
	for _, x := range p.Songs {
		song := youtubeSong(x)
		if song.ArtistID == "" {
			song.ArtistID = p.ArtistID
		}
		song.AlbumID = id
		out.Songs = append(out.Songs, song)
	}
	return out, nil
}

// ---------- SoundCloud (web API, yt-dlp as fallback) ----------

var soundcloudUserRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)

// soundcloudUser returns the permalink of a SoundCloud user URL.
func soundcloudUser(u string) string {
	p, err := url.Parse(u)
	if err != nil || !strings.HasSuffix(p.Hostname(), "soundcloud.com") {
		return ""
	}
	name := strings.Trim(p.Path, "/")
	if !soundcloudUserRe.MatchString(name) {
		return ""
	}
	return name
}

func soundcloudPreview(id string) string {
	return "https://w.soundcloud.com/player/?url=" + url.QueryEscape("https://api.soundcloud.com/tracks/"+id) +
		"&auto_play=true&visual=false&hide_related=true&show_comments=false&show_reposts=false&show_teaser=false&color=%237f97ff"
}

// soundcloudTrack converts a track of the web API; tracks that cannot be
// downloaded are kept and marked (ok=false only without duration).
func soundcloudTrack(t soundcloud.Track) (Song, bool) {
	if t.ID <= 0 || t.Duration <= 0 {
		return Song{}, false
	}
	id := strconv.FormatInt(t.ID, 10)
	artistID := ""
	if soundcloudUserRe.MatchString(t.User.Permalink) {
		artistID = t.User.Permalink
	}
	album := ""
	if t.Publisher != nil {
		album = t.Publisher.AlbumTitle
	}
	return Song{Ref: media.NewRef(media.SoundCloud, id).String(), Service: media.SoundCloud, Title: t.Title, Artist: t.Artist(),
		ArtistID: artistID, Album: album, DurationMs: t.Duration, Cover: t.Cover(), URL: t.PermalinkURL, Preview: soundcloudPreview(id),
		Unavailable: t.Restriction()}, true
}

func soundcloudArtist(u soundcloud.User) Artist {
	detail := u.City
	if u.CountryCode != "" && detail != "" {
		detail += ", " + u.CountryCode
	}
	return Artist{Service: media.SoundCloud, ID: u.Permalink, Name: u.Username, Cover: soundcloud.Large(u.AvatarURL),
		URL: "https://soundcloud.com/" + u.Permalink, Detail: detail}
}

var soundcloudKinds = map[string]string{"album": "Album", "ep": "EP", "single": "Single", "compilation": "Album"}

func soundcloudAlbum(p soundcloud.Playlist) Album {
	kind := soundcloudKinds[p.SetType]
	if kind == "" {
		kind = "Album"
	}
	artistID := ""
	if soundcloudUserRe.MatchString(p.User.Permalink) {
		artistID = p.User.Permalink
	}
	return Album{Service: media.SoundCloud, ID: strconv.FormatInt(p.ID, 10), Title: p.Title, Artist: p.User.Username,
		ArtistID: artistID, Kind: kind, Year: p.Year(), Cover: p.Cover(), URL: p.PermalinkURL, TrackCount: p.TrackCount}
}

// soundcloudAlbums converts sets and marks those without a song that can be
// added. When that check fails, no set is marked.
func (s *Service) soundcloudAlbums(ctx context.Context, sets []soundcloud.Playlist) []Album {
	playable, err := direct.Call(s.Direct, ctx, media.SoundCloud, "album songs", "", func() (map[int64]bool, error) {
		return s.SoundCloud.Playable(ctx, sets)
	})
	out := make([]Album, 0, len(sets))
	for _, p := range sets {
		a := soundcloudAlbum(p)
		a.Locked = err == nil && !playable[p.ID]
		out = append(out, a)
	}
	return out
}

// soundcloudSong converts a yt-dlp result (fallback).
func soundcloudSong(i ytdlp.Info) (Song, bool) {
	ref := i.Ref()
	if ref.Service() != media.SoundCloud || !ref.Valid() || i.Duration <= 0 {
		return Song{}, false
	}
	return Song{Ref: ref.String(), Service: media.SoundCloud, Title: i.TrackTitle(), Artist: i.ArtistName(),
		ArtistID: soundcloudUser(i.UploaderURL), DurationMs: i.DurationMs(), Cover: i.Cover(300), URL: i.WebpageURL,
		Preview: soundcloudPreview(ref.ID())}, true
}

// scPage is a page of a SoundCloud search.
type scPage[T any] struct {
	list []T
	more bool
}

func scSearch[T any](load func() ([]T, bool, error)) func() (scPage[T], error) {
	return func() (scPage[T], error) {
		list, more, err := load()
		return scPage[T]{list, more}, err
	}
}

// scNext is the page after offset when there are more results.
func scNext(offset, n int, more bool) string {
	if !more {
		return ""
	}
	return strconv.Itoa(offset + n)
}

func (s *Service) searchSoundCloud(ctx context.Context, kind, q string, offset int) (*Results, error) {
	r := &Results{}
	switch kind {
	case KindSongs:
		const n = 30
		p, err := direct.Call(s.Direct, ctx, media.SoundCloud, "search songs", "yt-dlp", scSearch(func() ([]soundcloud.Track, bool, error) {
			return s.SoundCloud.SearchTracks(ctx, q, n, offset)
		}))
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if offset > 0 {
				return nil, err
			}
			return s.searchSoundCloudYtDlp(ctx, kind, q)
		}
		r.Songs, r.Next = []Song{}, scNext(offset, n, p.more)
		for _, t := range p.list {
			if song, ok := soundcloudTrack(t); ok {
				r.Songs = append(r.Songs, song)
			}
		}
	case KindArtists:
		const n = 20
		p, err := direct.Call(s.Direct, ctx, media.SoundCloud, "search artists", "yt-dlp", scSearch(func() ([]soundcloud.User, bool, error) {
			return s.SoundCloud.SearchUsers(ctx, q, n, offset)
		}))
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if offset > 0 {
				return nil, err
			}
			return s.searchSoundCloudYtDlp(ctx, kind, q)
		}
		r.Artists, r.Next = []Artist{}, scNext(offset, n, p.more)
		for _, u := range p.list {
			if soundcloudUserRe.MatchString(u.Permalink) {
				r.Artists = append(r.Artists, soundcloudArtist(u))
			}
		}
	case KindAlbums: // yt-dlp has no album search
		const n = 20
		p, err := direct.Call(s.Direct, ctx, media.SoundCloud, "search albums", "", scSearch(func() ([]soundcloud.Playlist, bool, error) {
			return s.SoundCloud.SearchAlbums(ctx, q, n, offset)
		}))
		if err != nil {
			return nil, err
		}
		r.Albums, r.Next = s.soundcloudAlbums(ctx, p.list), scNext(offset, n, p.more)
	case KindPlaylists:
		// no check for songs that cannot be added: playlists mix many uploaders (one request per 50 songs)
		const n = 20
		p, err := direct.Call(s.Direct, ctx, media.SoundCloud, "search playlists", "", scSearch(func() ([]soundcloud.Playlist, bool, error) {
			return s.SoundCloud.SearchPlaylists(ctx, q, n, offset)
		}))
		if err != nil {
			return nil, err
		}
		r.Playlists, r.Next = make([]Album, 0, len(p.list)), scNext(offset, n, p.more)
		for _, x := range p.list {
			a := soundcloudAlbum(x)
			a.Kind = "Playlist"
			r.Playlists = append(r.Playlists, a)
		}
	default:
		return nil, ErrUnsupported
	}
	return r, nil
}

// searchSoundCloudYtDlp searches songs or artists (uploaders) with yt-dlp.
func (s *Service) searchSoundCloudYtDlp(ctx context.Context, kind, q string) (*Results, error) {
	n := 20
	if kind == KindArtists {
		n = 40 // artists come from the uploaders of the songs
	}
	// flat: SoundCloud's search answer already has all track data
	list, err := s.Yt.List(ctx, fmt.Sprintf("scsearch%d:%s", n, q), n, true, nil)
	if err != nil {
		return nil, err
	}
	r := &Results{}
	if kind == KindSongs {
		r.Songs = []Song{}
	} else {
		r.Artists = []Artist{}
	}
	seen := map[string]bool{}
	for _, i := range list {
		i.Extractor = "Soundcloud" // flat entries name their extractor in ie_key only
		song, ok := soundcloudSong(i)
		if !ok {
			continue
		}
		if kind == KindSongs {
			r.Songs = append(r.Songs, song)
			continue
		}
		if song.ArtistID == "" || seen[song.ArtistID] {
			continue
		}
		seen[song.ArtistID] = true
		r.Artists = append(r.Artists, Artist{Service: media.SoundCloud, ID: song.ArtistID, Name: strings.TrimSpace(i.Uploader),
			URL: "https://soundcloud.com/" + song.ArtistID})
		if len(r.Artists) == 12 {
			break
		}
	}
	return r, nil
}

func (s *Service) soundcloudArtist(ctx context.Context, id string) (*ArtistPage, error) {
	if !soundcloudUserRe.MatchString(id) {
		return nil, ErrInvalidID
	}
	type page struct {
		user   *soundcloud.User
		tracks []soundcloud.Track
		albums []soundcloud.Playlist
	}
	p, err := direct.Call(s.Direct, ctx, media.SoundCloud, "artist page", "yt-dlp", func() (*page, error) {
		u, err := s.SoundCloud.User(ctx, id)
		if err != nil {
			return nil, err
		}
		tracks, err := s.SoundCloud.UserTracks(ctx, u.ID, 50)
		if err != nil {
			return nil, err
		}
		albums, err := s.SoundCloud.UserAlbums(ctx, u.ID, 30)
		if err != nil {
			return nil, err
		}
		return &page{u, tracks, albums}, nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return s.soundcloudArtistYtDlp(ctx, id)
	}
	out := &ArtistPage{Artist: soundcloudArtist(*p.user), Songs: []Song{}, Albums: []Album{}}
	for _, t := range p.tracks {
		if song, ok := soundcloudTrack(t); ok {
			out.Songs = append(out.Songs, song)
		}
	}
	out.Albums = s.soundcloudAlbums(ctx, p.albums)
	return out, nil
}

// soundcloudArtistYtDlp loads the newest tracks of a user with yt-dlp.
func (s *Service) soundcloudArtistYtDlp(ctx context.Context, id string) (*ArtistPage, error) {
	page := "https://soundcloud.com/" + id
	// not flat: a user's track list has no durations otherwise (about 5 s for 15 tracks)
	list, err := s.Yt.List(ctx, page+"/tracks", 15, false, nil)
	if err != nil {
		return nil, err
	}
	out := &ArtistPage{Artist: Artist{Service: media.SoundCloud, ID: id, Name: id, URL: page}, Songs: []Song{}, Albums: []Album{}}
	for _, i := range list {
		song, ok := soundcloudSong(i)
		if !ok {
			continue
		}
		song.ArtistID = id
		if out.Artist.Name == id && strings.TrimSpace(i.Uploader) != "" {
			out.Artist.Name = strings.TrimSpace(i.Uploader) // the account; songs may credit other artists
		}
		out.Songs = append(out.Songs, song)
	}
	return out, nil
}

func (s *Service) soundcloudAlbum(ctx context.Context, id string) (*AlbumPage, error) {
	setID, err := strconv.ParseInt(id, 10, 64)
	if err != nil || setID <= 0 {
		return nil, ErrInvalidID
	}
	p, err := direct.Call(s.Direct, ctx, media.SoundCloud, "album page", "yt-dlp", func() (*soundcloud.Playlist, error) {
		return s.SoundCloud.Playlist(ctx, setID)
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return s.soundcloudAlbumYtDlp(ctx, id)
	}
	out := &AlbumPage{Album: soundcloudAlbum(*p), Songs: []Song{}}
	for _, t := range p.Tracks {
		if song, ok := soundcloudTrack(t); ok {
			if song.Album == "" || song.Album == p.Title {
				song.Album, song.AlbumID = p.Title, id
			}
			out.Songs = append(out.Songs, song)
		}
	}
	return out, nil
}

// soundcloudAlbumYtDlp loads the tracks of a set with yt-dlp (slow: one
// request per track for the durations).
func (s *Service) soundcloudAlbumYtDlp(ctx context.Context, id string) (*AlbumPage, error) {
	list, err := s.Yt.List(ctx, "https://api.soundcloud.com/playlists/"+id, 50, false, nil)
	if err != nil {
		return nil, err
	}
	out := &AlbumPage{Album: Album{Service: media.SoundCloud, ID: id, Kind: "Album"}, Songs: []Song{}}
	for _, i := range list {
		song, ok := soundcloudSong(i)
		if !ok {
			continue
		}
		if out.Album.Title == "" {
			out.Album.Title, out.Album.Artist, out.Album.ArtistID, out.Album.Cover = i.Album, song.Artist, song.ArtistID, song.Cover
		}
		out.Songs = append(out.Songs, song)
	}
	if out.Album.Title == "" {
		out.Album.Title = "SoundCloud"
	}
	return out, nil
}

// SongPage returns the page of a song at its service (for a browser).
// SoundCloud refs carry only the track id: its page is read from the API, or
// the embedded player is used when that fails.
func (s *Service) SongPage(ctx context.Context, ref media.Ref) (string, error) {
	if ref.Service() != media.SoundCloud {
		return ref.PageURL(), nil
	}
	return remember(s, "scpage|"+ref.ID(), func() (string, error) {
		id, err := strconv.ParseInt(ref.ID(), 10, 64)
		if err != nil {
			return "", ErrInvalidID
		}
		t, err := direct.Call(s.Direct, ctx, media.SoundCloud, "song page", "embedded player", func() (*soundcloud.Track, error) {
			return s.SoundCloud.Track(ctx, id)
		})
		if err != nil || t.PermalinkURL == "" {
			return "https://w.soundcloud.com/player/?url=" + url.QueryEscape(ref.URL()), nil
		}
		return t.PermalinkURL, nil
	})
}

// SoundCloudGenre returns the genre the uploader set for a SoundCloud track
// ("" if none).
func (s *Service) SoundCloudGenre(ctx context.Context, ref media.Ref) (string, error) {
	id, err := strconv.ParseInt(ref.ID(), 10, 64)
	if ref.Service() != media.SoundCloud || err != nil {
		return "", ErrInvalidID
	}
	t, err := direct.Call(s.Direct, ctx, media.SoundCloud, "genre", "none", func() (*soundcloud.Track, error) {
		return s.SoundCloud.Track(ctx, id)
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(t.Genre), nil
}

// ---------- matching ----------

// MatchCandidates searches songs of SoundCloud or Bandcamp for the matcher:
// only songs that can be downloaded, with duration and estimated quality
// (ABR in kbit/s, ACodec). The web API is used first, for SoundCloud yt-dlp
// when it fails.
func (s *Service) MatchCandidates(ctx context.Context, service, q string, n int) ([]ytdlp.Info, error) {
	switch service {
	case media.SoundCloud:
		list, err := direct.Call(s.Direct, ctx, media.SoundCloud, "search songs (matching)", "yt-dlp", func() ([]soundcloud.Track, error) {
			list, _, err := s.SoundCloud.SearchTracks(ctx, q, n, 0)
			return list, err
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			list, err := s.Yt.List(ctx, fmt.Sprintf("scsearch%d:%s", n, q), n, true, nil)
			for i := range list {
				list[i].Extractor = "Soundcloud"
			}
			return list, err
		}
		out := []ytdlp.Info{}
		for _, t := range list {
			if !t.Loadable() {
				continue
			}
			kbps, codec := t.Quality()
			info := ytdlp.Info{ID: strconv.FormatInt(t.ID, 10), Extractor: "Soundcloud", Title: t.Title, Uploader: t.User.Username,
				Duration: float64(t.Duration) / 1000, Thumbnail: t.Cover(), WebpageURL: t.PermalinkURL, ABR: float64(kbps), ACodec: codec,
				UploaderURL: "https://soundcloud.com/" + t.User.Permalink}
			if t.Publisher != nil && strings.TrimSpace(t.Publisher.Artist) != "" {
				info.Artists = []string{strings.TrimSpace(t.Publisher.Artist)}
				info.Album = t.Publisher.AlbumTitle
			}
			out = append(out, info)
		}
		return out, nil
	case media.Bandcamp:
		list, err := direct.Call(s.Direct, ctx, media.Bandcamp, "search songs (matching)", "", func() ([]bandcamp.Result, error) {
			return s.Bandcamp.Search(ctx, q, bandcamp.Tracks)
		})
		if err != nil {
			return nil, err
		}
		out := []ytdlp.Info{}
		for _, x := range list {
			if len(out) == n {
				break
			}
			ref, ok := media.ParseRef(x.URL)
			if !ok {
				continue
			}
			// the search has no durations: one request per result (cached)
			t, err := s.bandcampTrack(ctx, x.BandID, x.ID)
			if err != nil || len(t.Tracks) == 0 || t.Tracks[0].Duration <= 0 || !t.Tracks[0].Playable {
				continue
			}
			// yt-dlp loads Bandcamp's free stream: MP3, 128 kbit/s
			out = append(out, ytdlp.Info{ID: ref.ID(), Extractor: "Bandcamp", Title: x.Name, Artists: []string{x.BandName},
				Album: x.Album, Duration: t.Tracks[0].Duration, Thumbnail: bandcamp.ArtURL(x.ArtID), WebpageURL: x.URL,
				ABR: 128, ACodec: "mp3"})
		}
		return out, nil
	}
	return nil, ErrUnsupported
}

// ---------- Bandcamp ----------

func bandcampPreview(trackID int64) string {
	return fmt.Sprintf("https://bandcamp.com/EmbeddedPlayer/track=%d/size=large/bgcol=111111/linkcol=7f97ff/tracklist=false/artwork=small/transparent=true/", trackID)
}

// bandcampStream is the API address that redirects to the current audio
// file of a track (Bandcamp's stream addresses expire).
func bandcampStream(bandID, trackID int64) string {
	return fmt.Sprintf("/api/v1/catalog/bandcamp/stream?band=%d&track=%d", bandID, trackID)
}

// bandcampTrack loads (cached) the details of a single track.
func (s *Service) bandcampTrack(ctx context.Context, bandID, trackID int64) (*bandcamp.Tralbum, error) {
	return remember(s, fmt.Sprintf("bctrack|%d|%d", bandID, trackID), func() (*bandcamp.Tralbum, error) {
		return direct.Call(s.Direct, ctx, media.Bandcamp, "track details", "", func() (*bandcamp.Tralbum, error) {
			return s.Bandcamp.Tralbum(ctx, "t", bandID, trackID)
		})
	})
}

// BandcampStream returns the current MP3 address (128 kbit/s) of a track.
func (s *Service) BandcampStream(ctx context.Context, bandID, trackID int64) (string, error) {
	t, err := s.bandcampTrack(ctx, bandID, trackID)
	if err != nil {
		return "", err
	}
	if len(t.Tracks) == 0 || t.Tracks[0].Streams["mp3-128"] == "" {
		return "", errors.New("bandcamp: track has no stream")
	}
	return t.Tracks[0].Streams["mp3-128"], nil
}

func (s *Service) searchBandcamp(ctx context.Context, kind, q string) (*Results, error) {
	r := &Results{}
	switch kind {
	case KindSongs:
		list, err := direct.Call(s.Direct, ctx, media.Bandcamp, "search songs", "", func() ([]bandcamp.Result, error) {
			return s.Bandcamp.Search(ctx, q, bandcamp.Tracks)
		})
		if err != nil {
			return nil, err
		}
		if len(list) > 15 {
			list = list[:15]
		}
		r.Songs = make([]Song, len(list))
		// the search has no durations: load the track details in parallel
		var wg sync.WaitGroup
		sem := make(chan struct{}, 8)
		for i, x := range list {
			ref, ok := media.ParseRef(x.URL)
			r.Songs[i] = Song{Ref: string(ref), Service: media.Bandcamp, Title: x.Name, Artist: x.BandName,
				ArtistID: strconv.FormatInt(x.BandID, 10), Album: x.Album, Cover: bandcamp.ArtURL(x.ArtID), URL: x.URL, Preview: bandcampPreview(x.ID),
				Stream: bandcampStream(x.BandID, x.ID)}
			if x.AlbumID > 0 {
				r.Songs[i].AlbumID = fmt.Sprintf("%d-%d", x.BandID, x.AlbumID)
			}
			if !ok {
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				t, err := s.bandcampTrack(ctx, x.BandID, x.ID)
				if err == nil && len(t.Tracks) > 0 {
					r.Songs[i].DurationMs = int(t.Tracks[0].Duration * 1000)
				}
			}()
		}
		wg.Wait()
		songs := r.Songs[:0]
		for _, x := range r.Songs {
			if media.Ref(x.Ref).Valid() {
				songs = append(songs, x)
			}
		}
		r.Songs = songs
	case KindAlbums:
		list, err := direct.Call(s.Direct, ctx, media.Bandcamp, "search albums", "", func() ([]bandcamp.Result, error) {
			return s.Bandcamp.Search(ctx, q, bandcamp.Albums)
		})
		if err != nil {
			return nil, err
		}
		r.Albums = []Album{}
		for _, x := range list {
			r.Albums = append(r.Albums, Album{Service: media.Bandcamp, ID: fmt.Sprintf("%d-%d", x.BandID, x.ID), Title: x.Name,
				Artist: x.BandName, ArtistID: strconv.FormatInt(x.BandID, 10), Kind: "Album", Cover: bandcamp.ArtURL(x.ArtID), URL: x.URL})
			if len(r.Albums) == 20 {
				break
			}
		}
	case KindArtists:
		list, err := direct.Call(s.Direct, ctx, media.Bandcamp, "search artists", "", func() ([]bandcamp.Result, error) {
			return s.Bandcamp.Search(ctx, q, bandcamp.Artists)
		})
		if err != nil {
			return nil, err
		}
		r.Artists = []Artist{}
		for _, x := range list {
			detail := x.Location
			if detail == "" {
				detail = x.Genre
			}
			r.Artists = append(r.Artists, Artist{Service: media.Bandcamp, ID: strconv.FormatInt(x.ID, 10), Name: x.Name,
				Cover: x.Image, URL: x.RootURL, Detail: detail})
			if len(r.Artists) == 12 {
				break
			}
		}
	default:
		return nil, ErrUnsupported
	}
	return r, nil
}

func (s *Service) bandcampArtist(ctx context.Context, id string) (*ArtistPage, error) {
	bandID, err := strconv.ParseInt(id, 10, 64)
	if err != nil || bandID <= 0 {
		return nil, ErrInvalidID
	}
	b, err := direct.Call(s.Direct, ctx, media.Bandcamp, "artist page", "", func() (*bandcamp.Band, error) {
		return s.Bandcamp.Band(ctx, bandID)
	})
	if err != nil {
		return nil, err
	}
	out := &ArtistPage{Artist: Artist{Service: media.Bandcamp, ID: id, Name: b.Name, Cover: bandcamp.ImageURL(b.BioImageID),
		URL: b.URL, Detail: b.Location}, Songs: []Song{}, Albums: []Album{}}
	for _, r := range b.Discography {
		artist := r.Artist
		if artist == "" {
			artist = r.BandName
		}
		switch r.Type {
		case "album":
			out.Albums = append(out.Albums, Album{Service: media.Bandcamp, ID: fmt.Sprintf("%d-%d", r.BandID, r.ID), Title: r.Title,
				Artist: artist, ArtistID: id, Kind: "Album", Year: r.Year(), Cover: bandcamp.ArtURL(r.ArtID)})
		case "track": // single tracks: load their page for the URL and duration
			t, err := s.bandcampTrack(ctx, r.BandID, r.ID)
			if err != nil || len(t.Tracks) == 0 {
				continue
			}
			ref, ok := media.ParseRef(t.URL)
			if !ok {
				continue
			}
			out.Songs = append(out.Songs, Song{Ref: ref.String(), Service: media.Bandcamp, Title: r.Title, Artist: artist, ArtistID: id,
				DurationMs: int(t.Tracks[0].Duration * 1000), Cover: bandcamp.ArtURL(r.ArtID), URL: t.URL, Preview: bandcampPreview(r.ID),
				Stream: bandcampStream(r.BandID, r.ID)})
		}
	}
	return out, nil
}

func (s *Service) bandcampAlbum(ctx context.Context, id string) (*AlbumPage, error) {
	parts := strings.Split(id, "-")
	if len(parts) != 2 {
		return nil, ErrInvalidID
	}
	bandID, err1 := strconv.ParseInt(parts[0], 10, 64)
	albumID, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err1 != nil || err2 != nil || bandID <= 0 || albumID <= 0 {
		return nil, ErrInvalidID
	}
	t, err := direct.Call(s.Direct, ctx, media.Bandcamp, "album page", "", func() (*bandcamp.Tralbum, error) {
		return s.Bandcamp.Tralbum(ctx, "a", bandID, albumID)
	})
	if err != nil {
		return nil, err
	}
	artist := t.Artist
	if artist == "" {
		artist = t.Band.Name
	}
	year := ""
	if t.Released > 0 {
		year = strconv.Itoa(time.Unix(t.Released, 0).UTC().Year())
	}
	cover := bandcamp.ArtURL(t.ArtID)
	out := &AlbumPage{Album: Album{Service: media.Bandcamp, ID: id, Title: t.Title, Artist: artist, ArtistID: parts[0],
		Kind: "Album", Year: year, Cover: cover, URL: t.URL}, Songs: []Song{}}
	for _, x := range t.Tracks {
		ref, ok := media.ParseRef(x.URL)
		if !ok || !x.Playable {
			continue
		}
		a := x.Artist
		if a == "" {
			a = artist
		}
		out.Songs = append(out.Songs, Song{Ref: ref.String(), Service: media.Bandcamp, Title: x.Title, Artist: a, ArtistID: parts[0],
			Album: t.Title, AlbumID: id, DurationMs: int(x.Duration * 1000), Cover: cover, URL: x.URL, Preview: bandcampPreview(x.ID),
			Stream: bandcampStream(bandID, x.ID)})
	}
	return out, nil
}

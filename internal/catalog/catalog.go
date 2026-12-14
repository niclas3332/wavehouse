// Package catalog searches the music services (YouTube Music, SoundCloud,
// Bandcamp) and loads their artist and album pages in one format. Songs carry
// their media ref (to add them) and the address of the service's embedded
// player (to preview them in the browser without a download).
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
	"github.com/niclas3332/wavehouse/internal/media"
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
	DurationMs int    `json:"durationMs"`
	Cover      string `json:"cover"`
	URL        string `json:"url"`     // page at the service
	Preview    string `json:"preview"` // embedded player of the service
}

// Album is an album, single or EP at a service.
type Album struct {
	Service    string `json:"service"`
	ID         string `json:"id"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	ArtistID   string `json:"artistId,omitempty"`
	Kind       string `json:"kind"` // Album, Single, EP
	Year       string `json:"year"`
	Cover      string `json:"cover"`
	URL        string `json:"url"`
	PlaylistID string `json:"playlistId,omitempty"` // YouTube: playlist with the songs (import)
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

// Results of a search; only the asked kind is filled.
type Results struct {
	Songs   []Song   `json:"songs,omitempty"`
	Albums  []Album  `json:"albums,omitempty"`
	Artists []Artist `json:"artists,omitempty"`
}

// ArtistPage is an artist with songs and releases.
type ArtistPage struct {
	Artist Artist  `json:"artist"`
	Songs  []Song  `json:"songs"`
	Albums []Album `json:"albums"`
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
	KindArtists = "artists"
)

// ErrUnsupported is returned for a kind a service does not offer.
var ErrUnsupported = errors.New("not offered by this service")

// ErrInvalidID is returned for a malformed artist or album id.
var ErrInvalidID = errors.New("invalid id")

// Service searches the services.
type Service struct {
	Music    *ytmusic.Client
	Bandcamp *bandcamp.Client
	Yt       *ytdlp.Runner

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

// Search searches one service for songs, albums or artists.
func (s *Service) Search(ctx context.Context, service, kind, query string) (*Results, error) {
	query = strings.TrimSpace(query)
	key := "search|" + service + "|" + kind + "|" + strings.ToLower(query)
	return remember(s, key, func() (*Results, error) {
		switch service {
		case media.YouTube:
			return s.searchYouTube(ctx, kind, query)
		case media.SoundCloud:
			return s.searchSoundCloud(ctx, kind, query)
		case media.Bandcamp:
			return s.searchBandcamp(ctx, kind, query)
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

// AlbumPage loads an album of a service (YouTube Music, Bandcamp).
func (s *Service) AlbumPage(ctx context.Context, service, id string) (*AlbumPage, error) {
	return remember(s, "album|"+service+"|"+id, func() (*AlbumPage, error) {
		switch service {
		case media.YouTube:
			return s.youtubeAlbum(ctx, id)
		case media.Bandcamp:
			return s.bandcampAlbum(ctx, id)
		}
		return nil, ErrUnsupported
	})
}

// ---------- YouTube Music ----------

func youtubeSong(x ytmusic.Song) Song {
	ref := media.NewRef(media.YouTube, x.VideoID)
	return Song{Ref: ref.String(), Service: media.YouTube, Title: x.Title, Artist: strings.Join(x.Artists, ", "),
		Album: x.Album, DurationMs: x.DurationMs, Cover: x.Thumbnail, URL: ref.PageURL(),
		Preview: "https://www.youtube-nocookie.com/embed/" + url.PathEscape(x.VideoID) + "?autoplay=1&playsinline=1"}
}

func youtubeAlbum(a ytmusic.Album, artistID string) Album {
	return Album{Service: media.YouTube, ID: a.BrowseID, Title: a.Title, Artist: a.Artist, ArtistID: artistID,
		Kind: a.Kind, Year: a.Year, Cover: a.Thumbnail, PlaylistID: a.PlaylistID,
		URL: "https://music.youtube.com/browse/" + url.PathEscape(a.BrowseID)}
}

func (s *Service) searchYouTube(ctx context.Context, kind, q string) (*Results, error) {
	r := &Results{}
	switch kind {
	case KindSongs:
		list, err := s.Music.Songs(ctx, q, 20)
		if err != nil {
			return nil, err
		}
		r.Songs = make([]Song, 0, len(list))
		for _, x := range list {
			r.Songs = append(r.Songs, youtubeSong(x))
		}
	case KindAlbums:
		list, err := s.Music.Albums(ctx, q, 20)
		if err != nil {
			return nil, err
		}
		r.Albums = make([]Album, 0, len(list))
		for _, a := range list {
			r.Albums = append(r.Albums, youtubeAlbum(a, ""))
		}
	case KindArtists:
		list, err := s.Music.Artists(ctx, q, 12)
		if err != nil {
			return nil, err
		}
		r.Artists = make([]Artist, 0, len(list))
		for _, a := range list {
			r.Artists = append(r.Artists, Artist{Service: media.YouTube, ID: a.BrowseID, Name: a.Name, Cover: a.Thumbnail,
				URL: "https://music.youtube.com/channel/" + url.PathEscape(a.BrowseID)})
		}
	default:
		return nil, ErrUnsupported
	}
	return r, nil
}

func (s *Service) youtubeArtist(ctx context.Context, id string) (*ArtistPage, error) {
	p, err := s.Music.Artist(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &ArtistPage{Artist: Artist{Service: media.YouTube, ID: id, Name: p.Name, Cover: p.Thumbnail,
		URL: "https://music.youtube.com/channel/" + url.PathEscape(id)}, Songs: []Song{}, Albums: []Album{}}
	for _, x := range p.Songs {
		song := youtubeSong(x)
		song.ArtistID = id
		out.Songs = append(out.Songs, song)
	}
	for _, a := range p.Albums {
		out.Albums = append(out.Albums, youtubeAlbum(a, id))
	}
	return out, nil
}

func (s *Service) youtubeAlbum(ctx context.Context, id string) (*AlbumPage, error) {
	p, err := s.Music.AlbumTracks(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &AlbumPage{Album: youtubeAlbum(p.Album, p.ArtistID), Songs: []Song{}}
	for _, x := range p.Songs {
		song := youtubeSong(x)
		song.ArtistID = p.ArtistID
		out.Songs = append(out.Songs, song)
	}
	return out, nil
}

// ---------- SoundCloud (through yt-dlp) ----------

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

func soundcloudSong(i ytdlp.Info) (Song, bool) {
	ref := i.Ref()
	if ref.Service() != media.SoundCloud || !ref.Valid() || i.Duration <= 0 {
		return Song{}, false
	}
	return Song{Ref: ref.String(), Service: media.SoundCloud, Title: i.TrackTitle(), Artist: i.ArtistName(),
		ArtistID: soundcloudUser(i.UploaderURL), DurationMs: i.DurationMs(), Cover: i.Cover(300), URL: i.WebpageURL,
		Preview: "https://w.soundcloud.com/player/?url=" + url.QueryEscape("https://api.soundcloud.com/tracks/"+ref.ID()) +
			"&auto_play=true&visual=false&hide_related=true&show_comments=false&show_reposts=false&show_teaser=false&color=%237f97ff"}, true
}

func (s *Service) searchSoundCloud(ctx context.Context, kind, q string) (*Results, error) {
	switch kind {
	case KindSongs, KindArtists:
	default:
		return nil, ErrUnsupported
	}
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
		r.Artists = append(r.Artists, Artist{Service: media.SoundCloud, ID: song.ArtistID, Name: song.Artist,
			URL: "https://soundcloud.com/" + song.ArtistID})
		if len(r.Artists) == 12 {
			break
		}
	}
	if r.Songs == nil && kind == KindSongs {
		r.Songs = []Song{}
	}
	if r.Artists == nil && kind == KindArtists {
		r.Artists = []Artist{}
	}
	return r, nil
}

func (s *Service) soundcloudArtist(ctx context.Context, id string) (*ArtistPage, error) {
	if !soundcloudUserRe.MatchString(id) {
		return nil, ErrInvalidID
	}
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

// ---------- Bandcamp ----------

func bandcampPreview(trackID int64) string {
	return fmt.Sprintf("https://bandcamp.com/EmbeddedPlayer/track=%d/size=large/bgcol=111111/linkcol=7f97ff/tracklist=false/artwork=small/transparent=true/", trackID)
}

func (s *Service) searchBandcamp(ctx context.Context, kind, q string) (*Results, error) {
	r := &Results{}
	switch kind {
	case KindSongs:
		list, err := s.Bandcamp.Search(ctx, q, bandcamp.Tracks)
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
				ArtistID: strconv.FormatInt(x.BandID, 10), Album: x.Album, Cover: bandcamp.ArtURL(x.ArtID), URL: x.URL, Preview: bandcampPreview(x.ID)}
			if !ok {
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				t, err := remember(s, fmt.Sprintf("bctrack|%d|%d", x.BandID, x.ID), func() (*bandcamp.Tralbum, error) {
					return s.Bandcamp.Tralbum(ctx, "t", x.BandID, x.ID)
				})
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
		list, err := s.Bandcamp.Search(ctx, q, bandcamp.Albums)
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
		list, err := s.Bandcamp.Search(ctx, q, bandcamp.Artists)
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
	b, err := s.Bandcamp.Band(ctx, bandID)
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
			t, err := remember(s, fmt.Sprintf("bctrack|%d|%d", r.BandID, r.ID), func() (*bandcamp.Tralbum, error) {
				return s.Bandcamp.Tralbum(ctx, "t", r.BandID, r.ID)
			})
			if err != nil || len(t.Tracks) == 0 {
				continue
			}
			ref, ok := media.ParseRef(t.URL)
			if !ok {
				continue
			}
			out.Songs = append(out.Songs, Song{Ref: ref.String(), Service: media.Bandcamp, Title: r.Title, Artist: artist, ArtistID: id,
				DurationMs: int(t.Tracks[0].Duration * 1000), Cover: bandcamp.ArtURL(r.ArtID), URL: t.URL, Preview: bandcampPreview(r.ID)})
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
	t, err := s.Bandcamp.Tralbum(ctx, "a", bandID, albumID)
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
			Album: t.Title, DurationMs: int(x.Duration * 1000), Cover: cover, URL: x.URL, Preview: bandcampPreview(x.ID)})
	}
	return out, nil
}

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/niclas3332/wavehouse/internal/catalog"
	"github.com/niclas3332/wavehouse/internal/events"
	"github.com/niclas3332/wavehouse/internal/images"
	"github.com/niclas3332/wavehouse/internal/library"
	"github.com/niclas3332/wavehouse/internal/media"
)

func (a *API) registerCatalog() {
	rt := a.Router
	rt.Handle("GET /api/v1/catalog/search", Logged, a.catalogSearch)
	rt.Handle("GET /api/v1/catalog/artist", Logged, a.catalogArtist)
	rt.Handle("GET /api/v1/catalog/channel/videos", Logged, a.catalogChannelVideos)
	rt.Handle("GET /api/v1/catalog/album", Logged, a.catalogAlbum)
	rt.Handle("GET /api/v1/catalog/playlist", Logged, a.catalogPlaylist)
	rt.Handle("POST /api/v1/import/songs", Logged, a.importSongs)
	rt.Handle("GET /api/v1/catalog/bandcamp/stream", Logged, a.bandcampStream)
	rt.Handle("GET /api/v1/img", Logged, a.image)
	rt.Handle("GET /api/v1/admin/direct-apis", Admin, func(w http.ResponseWriter, r *http.Request) error {
		return OK(w, a.Direct.Failures())
	})
}

// bandcampStream redirects to the current MP3 of a Bandcamp track (for the
// preview player; Bandcamp's addresses expire).
func (a *API) bandcampStream(w http.ResponseWriter, r *http.Request) error {
	band, err1 := strconv.ParseInt(r.URL.Query().Get("band"), 10, 64)
	track, err2 := strconv.ParseInt(r.URL.Query().Get("track"), 10, 64)
	if err1 != nil || err2 != nil || band <= 0 || track <= 0 {
		return BadRequest("band and track ids needed")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	u, err := a.Catalog.BandcampStream(ctx, band, track)
	if err != nil {
		return catalogError(err)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	http.Redirect(w, r, u, http.StatusFound)
	return nil
}

// image serves a picture of a service from the disk cache: ?u=https://…
func (a *API) image(w http.ResponseWriter, r *http.Request) error {
	u := r.URL.Query().Get("u")
	if !images.Valid(u) {
		return BadRequest("u: https address of a picture")
	}
	path, err := a.Images.Get(r.Context(), u)
	if err != nil {
		if errors.Is(err, images.ErrBlockedAddress) {
			return BadRequest("%v", err)
		}
		return Errorf(http.StatusBadGateway, "IMAGE_FAILED", "%v", err)
	}
	return serveImage(w, r, path, "private, max-age=604800")
}

// serveImage sends a picture file with its detected type.
func serveImage(w http.ResponseWriter, r *http.Request, path, cacheControl string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return NotFound("image")
	}
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	images.Touch(path)
	w.Header().Set("Content-Type", images.ContentType(f))
	w.Header().Set("Cache-Control", cacheControl)
	http.ServeContent(w, r, "", st.ModTime(), f)
	return nil
}

func validService(s string) bool {
	for _, x := range media.Services {
		if s == x {
			return true
		}
	}
	return false
}

func catalogError(err error) error {
	switch {
	case errors.Is(err, catalog.ErrUnsupported):
		return Errorf(http.StatusBadRequest, "CATALOG_UNSUPPORTED", "%v", err)
	case errors.Is(err, catalog.ErrInvalidID):
		return BadRequest("%v", err)
	case errors.Is(err, context.DeadlineExceeded):
		return Errorf(http.StatusGatewayTimeout, "CATALOG_FAILED", "the service did not answer in time")
	}
	return Errorf(http.StatusBadGateway, "CATALOG_FAILED", "%v", err)
}

// catalogSearch searches one service:
// ?service=youtube|soundcloud|bandcamp&type=songs|albums|artists|playlists&q=&page= (page: "next" of the page before)
func (a *API) catalogSearch(w http.ResponseWriter, r *http.Request) error {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	service := r.URL.Query().Get("service")
	kind := r.URL.Query().Get("type")
	page := r.URL.Query().Get("page")
	if q == "" || len(q) > 200 {
		return BadRequest("q: 1-200 characters")
	}
	if !validService(service) {
		return BadRequest("service: youtube, soundcloud or bandcamp")
	}
	if kind != catalog.KindSongs && kind != catalog.KindAlbums && kind != catalog.KindArtists && kind != catalog.KindPlaylists &&
		kind != catalog.KindVideos {
		return BadRequest("type: songs, albums, artists, playlists or videos")
	}
	if len(page) > 4000 {
		return BadRequest("page: at most 4000 characters")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	res, err := a.Catalog.Search(ctx, service, kind, q, page)
	if err != nil {
		return catalogError(err)
	}
	return OK(w, res)
}

func (a *API) catalogArtist(w http.ResponseWriter, r *http.Request) error {
	service, id := r.URL.Query().Get("service"), strings.TrimSpace(r.URL.Query().Get("id"))
	if !validService(service) || id == "" || len(id) > 200 {
		return BadRequest("service and id needed")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	p, err := a.Catalog.ArtistPage(ctx, service, id)
	if err != nil {
		return catalogError(err)
	}
	return OK(w, p)
}

// catalogChannelVideos returns a further page of a YouTube channel's videos.
func (a *API) catalogChannelVideos(w http.ResponseWriter, r *http.Request) error {
	service, id, page := r.URL.Query().Get("service"), strings.TrimSpace(r.URL.Query().Get("id")), r.URL.Query().Get("page")
	// YouTube's tokens from the second page on are about 5000 characters; the
	// request line must stay below nginx's 8 KB
	if !validService(service) || id == "" || len(id) > 200 || page == "" || len(page) > 7000 {
		return BadRequest("service, id and page (at most 7000 characters) needed")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	res, err := a.Catalog.ChannelVideos(ctx, service, id, page)
	if err != nil {
		return catalogError(err)
	}
	return OK(w, res)
}

func (a *API) catalogAlbum(w http.ResponseWriter, r *http.Request) error {
	service, id := r.URL.Query().Get("service"), strings.TrimSpace(r.URL.Query().Get("id"))
	if !validService(service) || id == "" || len(id) > 200 {
		return BadRequest("service and id needed")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	p, err := a.Catalog.AlbumPage(ctx, service, id)
	if err != nil {
		return catalogError(err)
	}
	return OK(w, p)
}

func (a *API) catalogPlaylist(w http.ResponseWriter, r *http.Request) error {
	service, id := r.URL.Query().Get("service"), strings.TrimSpace(r.URL.Query().Get("id"))
	if !validService(service) || id == "" || len(id) > 200 {
		return BadRequest("service and id needed")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	p, err := a.Catalog.PlaylistPage(ctx, service, id)
	if err != nil {
		return catalogError(err)
	}
	return OK(w, p)
}

// importSongs adds several songs at once (an album of a service). With
// playlist, a manual playlist with these songs is created as well (a
// SoundCloud playlist, imported once).
func (a *API) importSongs(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Songs []struct {
			Ref        string `json:"ref"`
			Title      string `json:"title"`
			Artist     string `json:"artist"`
			DurationMs int    `json:"durationMs"`
			Cover      string `json:"cover"`
		} `json:"songs"`
		Playlist *struct {
			Name  string `json:"name"`
			Image string `json:"image"`
		} `json:"playlist"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if len(body.Songs) == 0 || len(body.Songs) > 1000 {
		return BadRequest("songs: 1-1000 entries")
	}
	for _, s := range body.Songs {
		if !media.Ref(s.Ref).Valid() {
			return Errorf(http.StatusBadRequest, "INVALID_MEDIA_URL", "invalid media ref %q", s.Ref)
		}
	}
	var playlist *library.Playlist
	if body.Playlist != nil {
		name := strings.TrimSpace(body.Playlist.Name)
		if name == "" || len([]rune(name)) > 200 {
			return BadRequest("playlist name: 1-200 characters")
		}
		p, err := a.Lib.CreatePlaylist(r.Context(), Me(r).ID, name, "")
		if err != nil {
			return err
		}
		if err := a.Lib.SetPlaylistImageURL(r.Context(), p.ID, httpsURL(body.Playlist.Image)); err != nil {
			return err
		}
		playlist = p
	}
	ids := make([]int64, 0, len(body.Songs))
	for _, s := range body.Songs {
		meta := library.SongMeta{Title: limit(s.Title, 300), Artist: limit(s.Artist, 300),
			DurationMs: max(s.DurationMs, 0), CoverURL: httpsURL(s.Cover)}
		id, err := a.Jobs.AddSong(r.Context(), Me(r).ID, media.Ref(s.Ref), meta)
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}
	out := map[string]any{"added": len(body.Songs)}
	if playlist != nil {
		if err := a.Lib.AddItems(r.Context(), Me(r).ID, playlist.ID, ids); err != nil {
			return err
		}
		a.Events.Publish(events.Event{Topic: "playlists", UserID: Me(r).ID})
		out["playlistId"] = playlist.ID
	}
	return OK(w, out)
}

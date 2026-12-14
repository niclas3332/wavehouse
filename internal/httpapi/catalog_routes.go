package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/niclas3332/wavehouse/internal/catalog"
	"github.com/niclas3332/wavehouse/internal/library"
	"github.com/niclas3332/wavehouse/internal/media"
)

func (a *API) registerCatalog() {
	rt := a.Router
	rt.Handle("GET /api/v1/catalog/search", Logged, a.catalogSearch)
	rt.Handle("GET /api/v1/catalog/artist", Logged, a.catalogArtist)
	rt.Handle("GET /api/v1/catalog/album", Logged, a.catalogAlbum)
	rt.Handle("POST /api/v1/import/songs", Logged, a.importSongs)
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

// catalogSearch searches one service: ?service=youtube|soundcloud|bandcamp&type=songs|albums|artists&q=
func (a *API) catalogSearch(w http.ResponseWriter, r *http.Request) error {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	service := r.URL.Query().Get("service")
	kind := r.URL.Query().Get("type")
	if q == "" || len(q) > 200 {
		return BadRequest("q: 1-200 characters")
	}
	if !validService(service) {
		return BadRequest("service: youtube, soundcloud or bandcamp")
	}
	if kind != catalog.KindSongs && kind != catalog.KindAlbums && kind != catalog.KindArtists {
		return BadRequest("type: songs, albums or artists")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	res, err := a.Catalog.Search(ctx, service, kind, q)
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

// importSongs adds several songs at once (an album of a service).
func (a *API) importSongs(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Songs []struct {
			Ref        string `json:"ref"`
			Title      string `json:"title"`
			Artist     string `json:"artist"`
			DurationMs int    `json:"durationMs"`
			Cover      string `json:"cover"`
		} `json:"songs"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if len(body.Songs) == 0 || len(body.Songs) > 200 {
		return BadRequest("songs: 1-200 entries")
	}
	for _, s := range body.Songs {
		if !media.Ref(s.Ref).Valid() {
			return Errorf(http.StatusBadRequest, "INVALID_MEDIA_URL", "invalid media ref %q", s.Ref)
		}
	}
	for _, s := range body.Songs {
		meta := library.SongMeta{Title: limit(s.Title, 300), Artist: limit(s.Artist, 300),
			DurationMs: max(s.DurationMs, 0), CoverURL: httpsURL(s.Cover)}
		if err := a.Jobs.AddSong(r.Context(), Me(r).ID, media.Ref(s.Ref), meta); err != nil {
			return err
		}
	}
	return OK(w, map[string]any{"added": len(body.Songs)})
}

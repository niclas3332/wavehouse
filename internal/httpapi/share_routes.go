package httpapi

import (
	"errors"
	"mime"
	"net/http"
	"os"
	"strings"

	"github.com/niclas3332/wavehouse/internal/library"
)

// Download of the audio file and share links: /s/<token> plays a song
// without a login (web/src/pages/Share.tsx).

func (a *API) registerShares() {
	rt := a.Router
	rt.Handle("GET /api/v1/tracks/{id}/download", Logged, func(w http.ResponseWriter, r *http.Request) error {
		t, err := a.Lib.Track(r.Context(), Me(r).ID, r.PathValue("id"))
		if err != nil {
			return err
		}
		w.Header().Set("Content-Disposition", downloadDisposition(t.Title, t.Artist))
		return serveFile(w, r, a.Lib.FilePath(t), "audio/mp4", "private, no-cache", "audio file")
	})
	rt.Handle("POST /api/v1/tracks/{id}/share", Logged, func(w http.ResponseWriter, r *http.Request) error {
		token, err := a.Lib.ShareTrack(r.Context(), Me(r).ID, r.PathValue("id"))
		if err != nil {
			return err
		}
		return OK(w, map[string]string{"token": token, "path": "/s/" + token, "url": shareURL(a.Cfg.BaseURL, token)})
	})
	rt.Handle("GET /api/v1/me/shares", Logged, func(w http.ResponseWriter, r *http.Request) error {
		list, err := a.Lib.Shares(r.Context(), Me(r).ID)
		if err != nil {
			return err
		}
		out := make([]shareItem, len(list))
		for i, sh := range list {
			out[i] = shareItem{Share: sh, Path: "/s/" + sh.Token, URL: shareURL(a.Cfg.BaseURL, sh.Token)}
		}
		return OK(w, out)
	})
	rt.Handle("DELETE /api/v1/me/shares/{token}", Logged, func(w http.ResponseWriter, r *http.Request) error {
		if err := a.Lib.Unshare(r.Context(), Me(r).ID, r.PathValue("token")); err != nil {
			return err
		}
		return NoContent(w)
	})

	// public: everybody with the link
	rt.Handle("GET /api/v1/share/{token}", Public, func(w http.ResponseWriter, r *http.Request) error {
		t, err := a.Lib.SharedTrack(r.Context(), r.PathValue("token"))
		if err != nil {
			return err
		}
		w.Header().Set("X-Robots-Tag", "noindex")
		return OK(w, sharedSong{Title: t.Title, Artist: t.Artist, Album: t.Album, DurationMs: t.DurationMs, HasCover: t.HasCover})
	})
	rt.Handle("GET /api/v1/share/{token}/audio", Public, func(w http.ResponseWriter, r *http.Request) error {
		t, err := a.Lib.SharedTrack(r.Context(), r.PathValue("token"))
		if err != nil {
			return err
		}
		w.Header().Set("X-Robots-Tag", "noindex")
		return serveFile(w, r, a.Lib.FilePath(t), "audio/mp4", "private, no-cache", "audio file")
	})
	rt.Handle("GET /api/v1/share/{token}/cover", Public, func(w http.ResponseWriter, r *http.Request) error {
		t, err := a.Lib.SharedTrack(r.Context(), r.PathValue("token"))
		if err != nil {
			return err
		}
		p := a.Lib.CoverPath(t)
		if p == "" {
			return NotFound("cover")
		}
		w.Header().Set("X-Robots-Tag", "noindex")
		return serveFile(w, r, p, "", "private, no-cache", "cover")
	})
}

// shareItem is one of the user's links with its address.
type shareItem struct {
	library.Share
	Path string `json:"path"`
	URL  string `json:"url"`
}

// sharedSong is what a share link shows: no ids, paths or library data.
type sharedSong struct {
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	Album      string `json:"album"`
	DurationMs int    `json:"durationMs"`
	HasCover   bool   `json:"hasCover"`
}

// serveFile sends a file with range support; contentType "" lets Go guess it.
func serveFile(w http.ResponseWriter, r *http.Request, path, contentType, cacheControl, what string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return NotFound(what)
	}
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("Cache-Control", cacheControl)
	http.ServeContent(w, r, path, st.ModTime(), f)
	return nil
}

// downloadDisposition names the file "Artist - Title.m4a", without the
// characters file systems refuse.
func downloadDisposition(title, artist string) string {
	clean := func(s string) string {
		s = strings.Map(func(r rune) rune {
			if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
				return ' '
			}
			return r
		}, s)
		return strings.Join(strings.Fields(s), " ")
	}
	name := clean(title)
	if a := clean(artist); a != "" && name != "" {
		name = a + " - " + name
	}
	if name == "" {
		name = "song"
	}
	return mime.FormatMediaType("attachment", map[string]string{"filename": name + ".m4a"})
}

// shareURL is the public address of a link; empty without BASE_URL (the app
// then uses the address it runs on).
func shareURL(baseURL, token string) string {
	if baseURL == "" {
		return ""
	}
	return baseURL + "/s/" + token
}

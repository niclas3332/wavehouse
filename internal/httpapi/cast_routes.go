package httpapi

import (
	"errors"
	"net/http"
	"os"
	"regexp"
	"time"

	"github.com/niclas3332/wavehouse/internal/cast"
	"github.com/niclas3332/wavehouse/internal/library"
)

// Speakers in the home network (internal/cast): Chromecasts fetch songs over
// signed URLs, Apple TVs ask once for the code they show.

var pinRe = regexp.MustCompile(`^[0-9]{4}$`)

func (a *API) registerCast() {
	rt := a.Router
	rt.Handle("GET /api/v1/cast/stream/{token}", Public, a.castStream)
	rt.Handle("POST /api/v1/me/player/pin", Logged, a.castPin)
	rt.Handle("GET /api/v1/admin/cast/pairings", Admin, func(w http.ResponseWriter, r *http.Request) error {
		list, err := a.Lib.CastPairings(r.Context())
		if err != nil {
			return err
		}
		if list == nil {
			list = []library.CastPairing{}
		}
		return OK(w, list)
	})
	rt.Handle("DELETE /api/v1/admin/cast/pairings/{id}", Admin, func(w http.ResponseWriter, r *http.Request) error {
		if err := a.Lib.DeleteCastCredentials(r.Context(), r.PathValue("id")); err != nil {
			return err
		}
		return NoContent(w)
	})
}

// castStream sends a song to a Chromecast; the token in the URL names the
// song and is valid for a few hours.
func (a *API) castStream(w http.ResponseWriter, r *http.Request) error {
	if a.Cast == nil {
		return NotFound("stream")
	}
	id, err := cast.VerifyStream(a.Cast.StreamSecret(), r.PathValue("token"), time.Now())
	if err != nil {
		return Errorf(http.StatusForbidden, "FORBIDDEN", "invalid or expired stream link")
	}
	t, err := a.Lib.Track(r.Context(), "", id)
	if err != nil {
		return err
	}
	path := a.Lib.FilePath(t)
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return NotFound("audio file")
	}
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", cast.ContentType(path))
	http.ServeContent(w, r, "", st.ModTime(), f)
	return nil
}

// castPin passes the code an Apple TV shows to the user's renderer.
func (a *API) castPin(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Speaker string `json:"speaker"`
		Pin     string `json:"pin"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if !pinRe.MatchString(body.Pin) {
		return BadRequest("the code has 4 digits")
	}
	if a.Cast == nil || !a.Cast.SubmitPin(Me(r).ID, body.Speaker, body.Pin) {
		return NotFound("no speaker waits for a code")
	}
	return NoContent(w)
}

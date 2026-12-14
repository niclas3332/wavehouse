package httpapi

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/niclas3332/wavehouse/internal/library"
)

func (a *API) registerStats() {
	rt := a.Router
	rt.Handle("POST /api/v1/plays", Logged, a.recordPlays)
	rt.Handle("GET /api/v1/me/stats", Logged, a.myStats)
	rt.Handle("GET /api/v1/admin/stats", Admin, a.serverStats)
}

var playIDRe = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

// recordPlays stores plays the player reports (also later, after offline use).
func (a *API) recordPlays(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Plays []library.Play `json:"plays"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if len(body.Plays) > 500 {
		return BadRequest("plays: at most 500 per request")
	}
	now := time.Now()
	list := body.Plays[:0]
	for _, p := range body.Plays {
		switch {
		case !playIDRe.MatchString(p.ID), p.TrackID == "", len(p.TrackID) > 64:
			return BadRequest("plays: invalid id or trackId")
		case p.StartedAt.After(now.Add(5 * time.Minute)), p.StartedAt.Before(now.AddDate(-1, 0, 0)):
			continue // clock of the device wrong, or very old: not kept
		}
		p.MsPlayed = min(max(p.MsPlayed, 0), 24*60*60*1000)
		if len(p.Context) > 200 {
			p.Context = p.Context[:200]
		}
		list = append(list, p)
	}
	if err := a.Lib.RecordPlays(r.Context(), Me(r).ID, list); err != nil {
		return err
	}
	return NoContent(w)
}

// location reads the time zone parameter (IANA name; default UTC).
func location(r *http.Request) (string, error) {
	tz := strings.TrimSpace(r.URL.Query().Get("tz"))
	if tz == "" {
		return "UTC", nil
	}
	if _, err := time.LoadLocation(tz); err != nil || len(tz) > 64 {
		return "", BadRequest("tz: unknown time zone")
	}
	return tz, nil
}

func (a *API) myStats(w http.ResponseWriter, r *http.Request) error {
	tz, err := location(r)
	if err != nil {
		return err
	}
	var since time.Time // all time
	switch r.URL.Query().Get("range") {
	case "", "4w":
		since = time.Now().AddDate(0, 0, -28)
	case "6m":
		since = time.Now().AddDate(0, -6, 0)
	case "all":
	default:
		return BadRequest("range: 4w, 6m or all")
	}
	st, err := a.Lib.UserStats(r.Context(), Me(r).ID, since, tz)
	if err != nil {
		return err
	}
	return OK(w, st)
}

func (a *API) serverStats(w http.ResponseWriter, r *http.Request) error {
	tz, err := location(r)
	if err != nil {
		return err
	}
	plays, err := a.Lib.ServerStats(r.Context(), Me(r).ID, tz)
	if err != nil {
		return err
	}
	storage, err := a.Lib.Storage(r.Context(), Me(r).ID)
	if err != nil {
		return err
	}
	return OK(w, map[string]any{"plays": plays, "storage": storage})
}

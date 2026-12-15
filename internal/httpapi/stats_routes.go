package httpapi

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/niclas3332/wavehouse/internal/library"
)

func (a *API) registerStats() {
	rt := a.Router
	rt.Handle("POST /api/v1/plays", Logged, a.recordPlays)
	rt.Handle("GET /api/v1/me/stats", Logged, a.myStats)
	rt.Handle("GET /api/v1/me/stats/calendar", Logged, a.myCalendar)
	rt.Handle("GET /api/v1/me/stats/day", Logged, a.myDay)
	rt.Handle("GET /api/v1/me/stats/artist", Logged, a.myArtist)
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

// statsSince reads the range parameter (4w by default) as its start time
// (zero: all time).
func statsSince(r *http.Request) (time.Time, error) {
	switch r.URL.Query().Get("range") {
	case "", "4w":
		return time.Now().AddDate(0, 0, -28), nil
	case "6m":
		return time.Now().AddDate(0, -6, 0), nil
	case "all":
		return time.Time{}, nil
	}
	return time.Time{}, BadRequest("range: 4w, 6m or all")
}

func (a *API) myStats(w http.ResponseWriter, r *http.Request) error {
	tz, err := location(r)
	if err != nil {
		return err
	}
	since, err := statsSince(r)
	if err != nil {
		return err
	}
	st, err := a.Lib.UserStats(r.Context(), Me(r).ID, since, tz)
	if err != nil {
		return err
	}
	return OK(w, st)
}

// validYear: statistics exist from 2000 up to next year.
func validYear(y int) bool { return y >= 2000 && y <= time.Now().Year()+1 }

func (a *API) myCalendar(w http.ResponseWriter, r *http.Request) error {
	tz, err := location(r)
	if err != nil {
		return err
	}
	year, err := strconv.Atoi(r.URL.Query().Get("year"))
	if err != nil || !validYear(year) {
		return Errorf(http.StatusBadRequest, "INVALID_DATE", "year: 2000 up to next year")
	}
	days, err := a.Lib.Calendar(r.Context(), Me(r).ID, year, tz)
	if err != nil {
		return err
	}
	return OK(w, map[string]any{"year": year, "days": days})
}

func (a *API) myDay(w http.ResponseWriter, r *http.Request) error {
	tz, err := location(r)
	if err != nil {
		return err
	}
	date := r.URL.Query().Get("date")
	d, err := time.Parse(time.DateOnly, date)
	if err != nil || !validYear(d.Year()) {
		return Errorf(http.StatusBadRequest, "INVALID_DATE", "date: YYYY-MM-DD from 2000 up to next year")
	}
	st, err := a.Lib.Day(r.Context(), Me(r).ID, date, tz)
	if err != nil {
		return err
	}
	return OK(w, st)
}

func (a *API) myArtist(w http.ResponseWriter, r *http.Request) error {
	tz, err := location(r)
	if err != nil {
		return err
	}
	since, err := statsSince(r)
	if err != nil {
		return err
	}
	name := r.URL.Query().Get("name")
	if strings.TrimSpace(name) == "" || len(name) > 500 {
		return BadRequest("name: 1-500 characters")
	}
	st, err := a.Lib.ArtistStats(r.Context(), Me(r).ID, name, since, tz)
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

package library

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// counted is the SQL condition for a play that counts (Spotify's rule).
const counted = `(p.ms_played >= 30000 OR p.completed)`

// Play is one listening of a track, reported by the player.
type Play struct {
	ID        string    `json:"id"`
	TrackID   string    `json:"trackId"`
	StartedAt time.Time `json:"startedAt"`
	MsPlayed  int       `json:"msPlayed"`
	Completed bool      `json:"completed"`
	Skipped   bool      `json:"skipped"`
	Context   string    `json:"context"`
}

// RecordPlays stores plays of a user; a play sent again keeps the longest
// listened time. Plays of deleted tracks are ignored.
func (s *Service) RecordPlays(ctx context.Context, userID string, plays []Play) error {
	b := &pgx.Batch{}
	for _, p := range plays {
		b.Queue(`INSERT INTO plays (id, user_id, track_id, started_at, ms_played, completed, skipped, context)
			SELECT $1, $2, $3, $4, $5, $6, $7, $8 WHERE EXISTS (SELECT 1 FROM tracks WHERE id = $3)
			ON CONFLICT (id) DO UPDATE SET ms_played = greatest(plays.ms_played, excluded.ms_played),
				completed = plays.completed OR excluded.completed, skipped = excluded.skipped
			WHERE plays.user_id = excluded.user_id`,
			p.ID, userID, p.TrackID, p.StartedAt, p.MsPlayed, p.Completed, p.Skipped, p.Context)
	}
	return s.Pool.SendBatch(ctx, b).Close()
}

// TrackCount is a track with its plays (or skips) and listened time.
type TrackCount struct {
	Track Track `json:"track"`
	Count int   `json:"count"`
	Ms    int64 `json:"ms"`
}

// ArtistCount is an artist with plays and listened time.
type ArtistCount struct {
	Artist string `json:"artist"`
	Count  int    `json:"count"`
	Ms     int64  `json:"ms"`
}

// DayTotal is the listening of one day.
type DayTotal struct {
	Day   string `json:"day"` // YYYY-MM-DD in the asked time zone
	Plays int    `json:"plays"`
	Ms    int64  `json:"ms"`
}

// UserStats is the listening of one user.
type UserStats struct {
	Plays      int           `json:"plays"`
	Ms         int64         `json:"ms"`
	Days       []DayTotal    `json:"days"`
	TopTracks  []TrackCount  `json:"topTracks"`
	TopArtists []ArtistCount `json:"topArtists"`
	Skipped    []TrackCount  `json:"skipped"`
	Hours      []int64       `json:"hours"`    // ms per hour of day 0–23
	Weekdays   []int64       `json:"weekdays"` // ms per weekday, Monday first
}

// UserStats returns the listening of a user since a time (zero: all time);
// days are counted in the time zone tz.
func (s *Service) UserStats(ctx context.Context, userID string, since time.Time, tz string) (*UserStats, error) {
	st := &UserStats{}
	err := s.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+counted+`), coalesce(sum(p.ms_played), 0)
		FROM plays p WHERE p.user_id = $1 AND p.started_at >= $2`, userID, since).Scan(&st.Plays, &st.Ms)
	if err != nil {
		return nil, err
	}
	if st.Days, err = s.days(ctx, `p.user_id = $3`, since, tz, userID); err != nil {
		return nil, err
	}
	if st.TopTracks, err = s.trackCounts(ctx, userID, `p.user_id = $1 AND p.started_at >= $2`, `count(*) FILTER (WHERE `+counted+`)`, since, 20); err != nil {
		return nil, err
	}
	if st.Skipped, err = s.trackCounts(ctx, userID, `p.user_id = $1 AND p.started_at >= $2`, `count(*) FILTER (WHERE p.skipped)`, since, 10); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT t.artist, count(*) FILTER (WHERE `+counted+`) c, sum(p.ms_played) ms
		FROM plays p JOIN tracks t ON t.id = p.track_id
		WHERE p.user_id = $1 AND p.started_at >= $2 AND t.artist <> ''
		GROUP BY t.artist HAVING count(*) FILTER (WHERE `+counted+`) > 0 ORDER BY c DESC, ms DESC LIMIT 10`, userID, since)
	if err != nil {
		return nil, err
	}
	st.TopArtists, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ArtistCount, error) {
		var a ArtistCount
		return a, r.Scan(&a.Artist, &a.Count, &a.Ms)
	})
	if st.TopArtists == nil {
		st.TopArtists = []ArtistCount{}
	}
	if err != nil {
		return nil, err
	}
	st.Hours, st.Weekdays, err = s.hoursAndWeekdays(ctx, userID, since, tz)
	return st, err
}

// hoursAndWeekdays sums the listened ms of a user since a time per hour of
// day (0–23) and per weekday (Monday first), in the time zone tz.
func (s *Service) hoursAndWeekdays(ctx context.Context, userID string, since time.Time, tz string) ([]int64, []int64, error) {
	hours, weekdays := make([]int64, 24), make([]int64, 7)
	rows, err := s.Pool.Query(ctx, `SELECT extract(hour FROM p.started_at AT TIME ZONE $3)::int h,
		extract(isodow FROM p.started_at AT TIME ZONE $3)::int d, sum(p.ms_played)
		FROM plays p WHERE p.user_id = $1 AND p.started_at >= $2 GROUP BY h, d`, userID, since, tz)
	if err != nil {
		return nil, nil, err
	}
	var h, d int
	var ms int64
	_, err = pgx.ForEachRow(rows, []any{&h, &d, &ms}, func() error {
		hours[h] += ms
		weekdays[d-1] += ms // isodow: Monday 1 … Sunday 7
		return nil
	})
	return hours, weekdays, err
}

// CalendarDay is the listening of one day of the calendar.
type CalendarDay struct {
	Date  string `json:"date"` // YYYY-MM-DD in the asked time zone
	Ms    int64  `json:"ms"`
	Plays int    `json:"plays"`
}

// Calendar returns the days of a year with plays of a user; the year and
// the days are counted in the time zone tz.
func (s *Service) Calendar(ctx context.Context, userID string, year int, tz string) ([]CalendarDay, error) {
	rows, err := s.Pool.Query(ctx, `SELECT to_char((p.started_at AT TIME ZONE $3)::date, 'YYYY-MM-DD') d,
		count(*) FILTER (WHERE `+counted+`), coalesce(sum(p.ms_played), 0)
		FROM plays p WHERE p.user_id = $1
			AND p.started_at >= make_date($2, 1, 1)::timestamp AT TIME ZONE $3
			AND p.started_at < make_date($2 + 1, 1, 1)::timestamp AT TIME ZONE $3
		GROUP BY d ORDER BY d`, userID, year, tz)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (CalendarDay, error) {
		var d CalendarDay
		return d, r.Scan(&d.Date, &d.Plays, &d.Ms)
	})
	if list == nil {
		list = []CalendarDay{}
	}
	return list, err
}

// DayPlay is one play of the day view.
type DayPlay struct {
	Track     Track     `json:"track"`
	StartedAt time.Time `json:"startedAt"`
	MsPlayed  int       `json:"msPlayed"`
	Skipped   bool      `json:"skipped"`
}

// DayStats is the listening of a user on one day.
type DayStats struct {
	Date  string    `json:"date"`
	Ms    int64     `json:"ms"`
	Plays int       `json:"plays"`
	Hours []int64   `json:"hours"` // ms per hour of day 0–23
	Items []DayPlay `json:"items"` // all plays in time order
}

// Day returns the plays of a user on one day (YYYY-MM-DD) in the time zone tz.
func (s *Service) Day(ctx context.Context, userID, date, tz string) (*DayStats, error) {
	const inDay = `p.user_id = $1 AND p.started_at >= $2::text::date::timestamp AT TIME ZONE $3
		AND p.started_at < ($2::text::date + 1)::timestamp AT TIME ZONE $3`
	st := &DayStats{Date: date, Hours: make([]int64, 24)}
	rows, err := s.Pool.Query(ctx, `SELECT extract(hour FROM p.started_at AT TIME ZONE $3)::int h,
		count(*) FILTER (WHERE `+counted+`), sum(p.ms_played)
		FROM plays p WHERE `+inDay+` GROUP BY h`, userID, date, tz)
	if err != nil {
		return nil, err
	}
	var h, n int
	var ms int64
	if _, err = pgx.ForEachRow(rows, []any{&h, &n, &ms}, func() error {
		st.Hours[h] += ms
		st.Ms += ms
		st.Plays += n
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err = s.Pool.Query(ctx, `SELECT `+trackCols+`, p.started_at, p.ms_played, p.skipped
		FROM plays p JOIN tracks t ON t.id = p.track_id WHERE `+inDay+` ORDER BY p.started_at, p.id`, userID, date, tz)
	if err != nil {
		return nil, err
	}
	st.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (DayPlay, error) {
		var p DayPlay
		t := &p.Track
		err := r.Scan(&t.ID, &t.Title, &t.Artist, &t.Album, &t.DurationMs, &t.Source, &t.MediaRef, &t.HasCover,
			&t.SizeBytes, &t.CreatedAt, &t.Liked, &t.SourceCodec, &t.SourceKbps, &t.SourceHz, &t.Genre, &t.BPM, &t.filePath, &t.coverPath,
			&p.StartedAt, &p.MsPlayed, &p.Skipped)
		return p, err
	})
	if st.Items == nil {
		st.Items = []DayPlay{}
	}
	return st, err
}

// ArtistStats is the listening of a user of one artist.
type ArtistStats struct {
	Artist    string       `json:"artist"`
	Ms        int64        `json:"ms"`
	Plays     int          `json:"plays"`
	FirstAt   *time.Time   `json:"firstAt"` // first and last counted play over all time (nil: none)
	LastAt    *time.Time   `json:"lastAt"`
	Days      []DayTotal   `json:"days"`
	TopTracks []TrackCount `json:"topTracks"`
}

// ArtistStats returns the listening of a user of the tracks of an artist
// (exact name, like the top artists) since a time (zero: all time); days
// are counted in the time zone tz.
func (s *Service) ArtistStats(ctx context.Context, userID, artist string, since time.Time, tz string) (*ArtistStats, error) {
	// $4: the artist ($1 to $3 are taken by days and trackCounts)
	const ofArtist = `p.track_id IN (SELECT id FROM tracks WHERE artist = $4 AND artist <> '')`
	st := &ArtistStats{Artist: artist}
	err := s.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+counted+` AND p.started_at >= $2),
		coalesce(sum(p.ms_played) FILTER (WHERE p.started_at >= $2), 0),
		min(p.started_at) FILTER (WHERE `+counted+`), max(p.started_at) FILTER (WHERE `+counted+`)
		FROM plays p WHERE p.user_id = $1 AND p.track_id IN (SELECT id FROM tracks WHERE artist = $3 AND artist <> '')`,
		userID, since, artist).Scan(&st.Plays, &st.Ms, &st.FirstAt, &st.LastAt)
	if err != nil {
		return nil, err
	}
	if st.Days, err = s.days(ctx, `p.user_id = $3 AND `+ofArtist, since, tz, userID, artist); err != nil { // $3 user, $4 artist
		return nil, err
	}
	st.TopTracks, err = s.trackCounts(ctx, userID, `p.user_id = $1 AND p.started_at >= $2 AND `+ofArtist,
		`count(*) FILTER (WHERE `+counted+`)`, since, 20, artist)
	return st, err
}

// days sums plays per day; where uses $3, $4, … for its own arguments.
func (s *Service) days(ctx context.Context, where string, since time.Time, tz string, extra ...any) ([]DayTotal, error) {
	args := append([]any{since, tz}, extra...)
	rows, err := s.Pool.Query(ctx, `SELECT to_char((p.started_at AT TIME ZONE $2)::date, 'YYYY-MM-DD') d,
		count(*) FILTER (WHERE `+counted+`), coalesce(sum(p.ms_played), 0)
		FROM plays p WHERE p.started_at >= $1 AND `+where+` GROUP BY d ORDER BY d`, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (DayTotal, error) {
		var d DayTotal
		return d, r.Scan(&d.Day, &d.Plays, &d.Ms)
	})
	if list == nil {
		list = []DayTotal{}
	}
	return list, err
}

// trackCounts returns tracks with the aggregate count (plays or skips) of
// the plays matching where ($1 user id for the liked flag, $2 since, $3 the
// limit; $4, … for its own arguments).
func (s *Service) trackCounts(ctx context.Context, userID, where, count string, since time.Time, n int, extra ...any) ([]TrackCount, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+trackCols+`, a.c, a.ms FROM tracks t JOIN (
			SELECT p.track_id, `+count+` c, sum(p.ms_played) ms FROM plays p WHERE `+where+` GROUP BY p.track_id
		) a ON a.track_id = t.id WHERE a.c > 0 ORDER BY a.c DESC, a.ms DESC LIMIT $3`, append([]any{userID, since, n}, extra...)...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TrackCount, error) {
		var c TrackCount
		t := &c.Track
		err := r.Scan(&t.ID, &t.Title, &t.Artist, &t.Album, &t.DurationMs, &t.Source, &t.MediaRef, &t.HasCover,
			&t.SizeBytes, &t.CreatedAt, &t.Liked, &t.SourceCodec, &t.SourceKbps, &t.SourceHz, &t.Genre, &t.BPM, &t.filePath, &t.coverPath, &c.Count, &c.Ms)
		return c, err
	})
	if list == nil {
		list = []TrackCount{}
	}
	return list, err
}

// ServerStats is the listening on the server (no history of single users).
type ServerStats struct {
	Plays       int          `json:"plays"`
	Ms          int64        `json:"ms"`
	ActiveWeek  int          `json:"activeWeek"`  // users with a play in the last 7 days
	ActiveMonth int          `json:"activeMonth"` // … 30 days
	Days        []DayTotal   `json:"days"`        // last 30 days
	TopTracks   []TrackCount `json:"topTracks"`   // last 30 days, all users
}

// ServerStats returns the listening of all users.
func (s *Service) ServerStats(ctx context.Context, adminID, tz string) (*ServerStats, error) {
	st := &ServerStats{}
	err := s.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+counted+`), coalesce(sum(p.ms_played), 0),
		count(DISTINCT p.user_id) FILTER (WHERE p.started_at >= now() - interval '7 days'),
		count(DISTINCT p.user_id) FILTER (WHERE p.started_at >= now() - interval '30 days') FROM plays p`).
		Scan(&st.Plays, &st.Ms, &st.ActiveWeek, &st.ActiveMonth)
	if err != nil {
		return nil, err
	}
	month := time.Now().AddDate(0, 0, -30)
	if st.Days, err = s.days(ctx, `true`, month, tz); err != nil {
		return nil, err
	}
	st.TopTracks, err = s.trackCounts(ctx, adminID, `p.started_at >= $2`, `count(*) FILTER (WHERE `+counted+`)`, month, 10)
	return st, err
}

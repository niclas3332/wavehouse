// Package library holds the database logic of the shared music library:
// tracks, likes, playlists, source items, settings and cookies.
package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/niclas3332/wavehouse/internal/db"
	"github.com/niclas3332/wavehouse/internal/matcher"
	"github.com/niclas3332/wavehouse/internal/secret"
)

// Errors for the API.
var (
	ErrNotFound  = db.ErrNotFound
	ErrForbidden = errors.New("not allowed")
)

// Service is the library.
type Service struct {
	Pool     *pgxpool.Pool
	Box      *secret.Box
	DataDir  string
	MediaDir string
}

// ---------- settings ----------

// Settings are the server settings changed by admins.
type Settings struct {
	TolerancePercent    float64 `json:"tolerancePercent"`
	ToleranceMinSeconds float64 `json:"toleranceMinSeconds"`
	MinMatchScore       int     `json:"minMatchScore"`
	SilenceThresholdDB  float64 `json:"silenceThresholdDb"`
	SilenceMinSeconds   float64 `json:"silenceMinSeconds"`
	SyncIntervalHours   int     `json:"syncIntervalHours"`

	ParallelDownloads      int `json:"parallelDownloads"`      // downloads at the same time per service
	DownloadWaitMinSeconds int `json:"downloadWaitMinSeconds"` // random wait between two downloads ...
	DownloadWaitMaxSeconds int `json:"downloadWaitMaxSeconds"` // ... of the same service
	RateLimitPauseMinutes  int `json:"rateLimitPauseMinutes"`  // pause of a service after a rate limit

	MatchServices []string `json:"matchServices"` // services the matcher searches (youtube, soundcloud, bandcamp)
}

// Matches reports whether the matcher searches a service.
func (s *Settings) Matches(service string) bool {
	for _, x := range s.MatchServices {
		if x == service {
			return true
		}
	}
	return false
}

// Matcher returns the matcher settings.
func (s *Settings) Matcher() matcher.Settings {
	return matcher.Settings{TolerancePercent: s.TolerancePercent, ToleranceMinSeconds: s.ToleranceMinSeconds,
		MinScore: s.MinMatchScore}
}

// GetSettings loads the settings.
func (s *Service) GetSettings(ctx context.Context) (*Settings, error) {
	var st Settings
	err := s.Pool.QueryRow(ctx, `SELECT tolerance_percent::float8, tolerance_min_seconds::float8, min_match_score,
		silence_threshold_db::float8, silence_min_seconds::float8, sync_interval_hours,
		parallel_downloads, download_wait_min_seconds, download_wait_max_seconds, rate_limit_pause_minutes, match_services
		FROM app_settings`).
		Scan(&st.TolerancePercent, &st.ToleranceMinSeconds, &st.MinMatchScore, &st.SilenceThresholdDB,
			&st.SilenceMinSeconds, &st.SyncIntervalHours,
			&st.ParallelDownloads, &st.DownloadWaitMinSeconds, &st.DownloadWaitMaxSeconds, &st.RateLimitPauseMinutes,
			&st.MatchServices)
	return &st, err
}

// SaveSettings stores the settings.
func (s *Service) SaveSettings(ctx context.Context, st *Settings) error {
	_, err := s.Pool.Exec(ctx, `UPDATE app_settings SET tolerance_percent = $1, tolerance_min_seconds = $2,
		min_match_score = $3, silence_threshold_db = $4, silence_min_seconds = $5, sync_interval_hours = $6,
		parallel_downloads = $7, download_wait_min_seconds = $8, download_wait_max_seconds = $9, rate_limit_pause_minutes = $10,
		match_services = $11`,
		st.TolerancePercent, st.ToleranceMinSeconds, st.MinMatchScore, st.SilenceThresholdDB, st.SilenceMinSeconds,
		st.SyncIntervalHours, st.ParallelDownloads, st.DownloadWaitMinSeconds, st.DownloadWaitMaxSeconds, st.RateLimitPauseMinutes,
		st.MatchServices)
	return err
}

// ---------- service pauses (rate limits) ----------

// Pause is a service that waits after a rate limit.
type Pause struct {
	Service string    `json:"service"`
	Until   time.Time `json:"until"`
	Reason  string    `json:"reason"`
}

// SetPause pauses a service until the given time (a longer running pause stays).
func (s *Service) SetPause(ctx context.Context, service string, until time.Time, reason string) (time.Time, error) {
	var got time.Time
	err := s.Pool.QueryRow(ctx, `INSERT INTO source_pauses (service, until, reason) VALUES ($1, $2, $3)
		ON CONFLICT (service) DO UPDATE SET until = greatest(source_pauses.until, EXCLUDED.until), reason = EXCLUDED.reason
		RETURNING until`, service, until, reason).Scan(&got)
	return got, err
}

// Pauses lists the services that wait now.
func (s *Service) Pauses(ctx context.Context) ([]Pause, error) {
	rows, err := s.Pool.Query(ctx, `SELECT service, until, reason FROM source_pauses WHERE until > now() ORDER BY service`)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Pause, error) {
		var p Pause
		return p, r.Scan(&p.Service, &p.Until, &p.Reason)
	})
	if list == nil {
		list = []Pause{}
	}
	return list, err
}

// DeletePause ends the pause of a service.
func (s *Service) DeletePause(ctx context.Context, service string) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM source_pauses WHERE service = $1`, service)
	return err
}

// ---------- cookies.txt ----------

// GlobalScope is the scope of the admin's cookies.txt.
const GlobalScope = "global"

// CookieStatus says whether a cookies.txt is stored.
type CookieStatus struct {
	Stored    bool       `json:"stored"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

// SetCookies stores a cookies.txt (encrypted) for a scope (GlobalScope or user id).
func (s *Service) SetCookies(ctx context.Context, scope string, content []byte) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO ytdlp_cookies (scope, content) VALUES ($1, $2)
		ON CONFLICT (scope) DO UPDATE SET content = EXCLUDED.content, updated_at = now()`, scope, s.Box.Seal(content))
	return err
}

// DeleteCookies removes the cookies.txt of a scope.
func (s *Service) DeleteCookies(ctx context.Context, scope string) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM ytdlp_cookies WHERE scope = $1`, scope)
	return err
}

// CookieInfo returns whether a scope has a cookies.txt.
func (s *Service) CookieInfo(ctx context.Context, scope string) (*CookieStatus, error) {
	var st CookieStatus
	err := s.Pool.QueryRow(ctx, `SELECT updated_at FROM ytdlp_cookies WHERE scope = $1`, scope).Scan(&st.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return &st, nil
	}
	st.Stored = err == nil
	return &st, err
}

// CookiesFor returns the cookies.txt used for a user's downloads: the user's
// own, else the global one, else nil.
func (s *Service) CookiesFor(ctx context.Context, userID string) ([]byte, error) {
	var enc []byte
	err := s.Pool.QueryRow(ctx, `SELECT content FROM ytdlp_cookies WHERE scope = $1 OR scope = $2
		ORDER BY scope = $2 LIMIT 1`, userID, GlobalScope).Scan(&enc)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.Box.Open(enc)
}

// ---------- tracks ----------

// Track is a song of the library.
type Track struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Artist     string    `json:"artist"`
	Album      string    `json:"album"`
	DurationMs int       `json:"durationMs"`
	Source     string    `json:"source"`
	MediaRef   *string   `json:"mediaRef"` // youtube:…, soundcloud:…, bandcamp:…; nil for uploads
	HasCover   bool      `json:"hasCover"`
	SizeBytes  int64     `json:"sizeBytes"`
	CreatedAt  time.Time `json:"createdAt"`
	Liked      bool      `json:"liked"`
	// quality of the downloaded/uploaded file before encoding (nil: unknown,
	// tracks added before it was recorded); the stored file is AAC 256 kbit/s
	SourceCodec *string  `json:"sourceCodec"`
	SourceKbps  *int     `json:"sourceKbps"`
	SourceHz    *int     `json:"sourceHz"`
	Genre       string   `json:"genre"`
	BPM         *float64 `json:"bpm"` // nil: unknown (not analysed or no steady beat)
	filePath    string
	coverPath   *string
}

// trackCols needs $1 = user id (for the liked flag).
const trackCols = `t.id, t.title, t.artist, t.album, t.duration_ms, t.source, t.media_ref, t.cover_path IS NOT NULL,
	t.size_bytes, t.created_at, EXISTS (SELECT 1 FROM likes l WHERE l.user_id = $1 AND l.track_id = t.id),
	t.source_codec, t.source_kbps, t.source_hz, coalesce(t.genre, ''), round(nullif(t.bpm, 0)::numeric, 1)::float8, t.file_path, t.cover_path`

func scanTrack(row pgx.Row) (Track, error) {
	var t Track
	err := row.Scan(&t.ID, &t.Title, &t.Artist, &t.Album, &t.DurationMs, &t.Source, &t.MediaRef, &t.HasCover,
		&t.SizeBytes, &t.CreatedAt, &t.Liked, &t.SourceCodec, &t.SourceKbps, &t.SourceHz, &t.Genre, &t.BPM, &t.filePath, &t.coverPath)
	return t, err
}

func collectTracks(rows pgx.Rows) ([]Track, error) {
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Track, error) { return scanTrack(r) })
	if list == nil {
		list = []Track{}
	}
	return list, err
}

// TrackQuery filters and sorts the track list.
type TrackQuery struct {
	Search string
	Artist string
	Album  string
	Liked  bool
	Sort   string // recent (default), title, artist, album, liked, plays
	Limit  int
	Offset int
}

// Tracks lists library tracks for a user.
func (s *Service) Tracks(ctx context.Context, userID string, q TrackQuery) ([]Track, int, error) {
	where := []string{"true"}
	args := []any{userID}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+itoa(len(args))))
	}
	if q.Search != "" {
		add(`(t.title || ' ' || t.artist || ' ' || t.album) ILIKE ?`, "%"+escapeLike(q.Search)+"%")
	}
	if q.Artist != "" {
		add(`t.artist = ?`, q.Artist)
	}
	if q.Album != "" {
		add(`t.album = ?`, q.Album)
	}
	if q.Liked {
		where = append(where, `EXISTS (SELECT 1 FROM likes l WHERE l.user_id = $1 AND l.track_id = t.id)`)
	}
	order := "t.created_at DESC, t.id"
	switch q.Sort {
	case "title":
		order = "lower(t.title), t.id"
	case "artist":
		order = "lower(t.artist), lower(t.album), lower(t.title), t.id"
	case "album":
		order = "lower(t.album), lower(t.title), t.id"
	case "liked":
		order = "(SELECT l.created_at FROM likes l WHERE l.user_id = $1 AND l.track_id = t.id) DESC NULLS LAST, t.id"
	case "custom": // own order of the liked songs; songs not placed yet (new likes) first, newest first
		order = "(SELECT l.rank FROM likes l WHERE l.user_id = $1 AND l.track_id = t.id) ASC NULLS FIRST, " +
			"(SELECT l.created_at FROM likes l WHERE l.user_id = $1 AND l.track_id = t.id) DESC NULLS LAST, t.id"
	case "plays": // most played by the user
		order = "(SELECT count(*) FROM plays p WHERE p.user_id = $1 AND p.track_id = t.id AND " + counted + ") DESC, t.created_at DESC, t.id"
	}
	cond := strings.Join(where, " AND ")
	var total int
	// the CTE binds $1 (user id), which cond only uses for the liked filter
	if err := s.Pool.QueryRow(ctx, `WITH me AS (SELECT $1::text) SELECT count(*) FROM tracks t WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if q.Limit <= 0 || q.Limit > 5000 {
		q.Limit = 5000
	}
	args = append(args, q.Limit, q.Offset)
	rows, err := s.Pool.Query(ctx, `SELECT `+trackCols+` FROM tracks t WHERE `+cond+` ORDER BY `+order+
		` LIMIT $`+itoa(len(args)-1)+` OFFSET $`+itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	list, err := collectTracks(rows)
	return list, total, err
}

// Track loads one track.
func (s *Service) Track(ctx context.Context, userID, id string) (*Track, error) {
	t, err := scanTrack(s.Pool.QueryRow(ctx, `SELECT `+trackCols+` FROM tracks t WHERE t.id = $2`, userID, id))
	if err != nil {
		return nil, db.NotFound(err)
	}
	return &t, nil
}

// FilePath is the absolute path of the audio file.
func (s *Service) FilePath(t *Track) string { return filepath.Join(s.MediaDir, t.filePath) }

// CoverPath is the absolute path of the cover ("" when none).
func (s *Service) CoverPath(t *Track) string {
	if t.coverPath == nil {
		return ""
	}
	return filepath.Join(s.DataDir, *t.coverPath)
}

// UpdateTrack changes title, artist, album, genre and BPM (nil: unknown).
func (s *Service) UpdateTrack(ctx context.Context, id, title, artist, album, genre string, bpm *float64) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE tracks SET title = $2, artist = $3, album = $4, genre = $5, bpm = coalesce($6, 0) WHERE id = $1`,
		id, title, artist, album, genre, bpm)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ReorderLikes stores the own order of the liked songs: trackIDs in the new
// order (all liked songs, or the first of them).
func (s *Service) ReorderLikes(ctx context.Context, userID string, trackIDs []string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE likes l SET rank = n.ord FROM unnest($2::text[]) WITH ORDINALITY AS n(tid, ord)
		WHERE l.user_id = $1 AND l.track_id = n.tid`, userID, trackIDs)
	return err
}

// DeleteTrack removes a track with its files. Source items pointing to it
// go back to "needs_review" so they can be matched again.
func (s *Service) DeleteTrack(ctx context.Context, id string) error {
	var file string
	var cover *string
	err := db.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `DELETE FROM tracks WHERE id = $1 RETURNING file_path, cover_path`, id).Scan(&file, &cover); err != nil {
			return db.NotFound(err)
		}
		_, err := tx.Exec(ctx, `UPDATE external_items SET status = 'needs_review', track_id = NULL, updated_at = now()
			WHERE track_id IS NULL AND status = 'done'`)
		return err
	})
	if err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(s.MediaDir, file))
	if cover != nil {
		_ = os.Remove(filepath.Join(s.DataDir, *cover))
	}
	return nil
}

// Group is an artist or album with its number of tracks.
type Group struct {
	Name       string `json:"name"`
	Artist     string `json:"artist,omitempty"`
	Tracks     int    `json:"tracks"`
	CoverTrack string `json:"coverTrack"` // track id with a cover ("" = none)
}

// Artists lists the artists of the library.
func (s *Service) Artists(ctx context.Context) ([]Group, error) {
	rows, err := s.Pool.Query(ctx, `SELECT artist, count(*), coalesce((array_agg(id ORDER BY created_at DESC)
		FILTER (WHERE cover_path IS NOT NULL))[1], '') FROM tracks WHERE artist <> '' GROUP BY artist ORDER BY lower(artist)`)
	if err != nil {
		return nil, err
	}
	return collectGroups(rows, false)
}

// Albums lists the albums of the library.
func (s *Service) Albums(ctx context.Context) ([]Group, error) {
	rows, err := s.Pool.Query(ctx, `SELECT album, count(*), coalesce((array_agg(id ORDER BY created_at DESC)
		FILTER (WHERE cover_path IS NOT NULL))[1], ''), mode() WITHIN GROUP (ORDER BY artist)
		FROM tracks WHERE album <> '' GROUP BY album ORDER BY lower(album)`)
	if err != nil {
		return nil, err
	}
	return collectGroups(rows, true)
}

func collectGroups(rows pgx.Rows, withArtist bool) ([]Group, error) {
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Group, error) {
		var g Group
		if withArtist {
			return g, r.Scan(&g.Name, &g.Tracks, &g.CoverTrack, &g.Artist)
		}
		return g, r.Scan(&g.Name, &g.Tracks, &g.CoverTrack)
	})
	if list == nil {
		list = []Group{}
	}
	return list, err
}

// SetLike likes or unlikes a track.
func (s *Service) SetLike(ctx context.Context, userID, trackID string, liked bool) error {
	err := db.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if liked {
			// liked by hand: a removed song may come from its sources again, and
			// a later removal at the source does not touch it
			if _, err := tx.Exec(ctx, `DELETE FROM like_removals r USING external_items e
				WHERE r.user_id = $1 AND r.external_item_id = e.id AND e.track_id = $2`, userID, trackID); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO likes (user_id, track_id) VALUES ($1, $2)
				ON CONFLICT (user_id, track_id) DO UPDATE SET origin = 'user'`, userID, trackID)
			return err
		}
		// remember songs of feeding playlists, so a sync does not add them again
		if _, err := tx.Exec(ctx, `INSERT INTO like_removals (user_id, external_item_id)
			SELECT DISTINCT $1::text, e.id FROM external_items e JOIN playlists p ON p.owner_id = $1 AND p.as_likes
			WHERE e.track_id = $2 AND (
				EXISTS (SELECT 1 FROM playlist_items i WHERE i.playlist_id = p.id AND i.external_item_id = e.id)
				OR EXISTS (SELECT 1 FROM source_members m WHERE m.playlist_id = p.id AND m.source = e.source AND m.external_id = e.external_id))
			ON CONFLICT DO NOTHING`, userID, trackID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM likes WHERE user_id = $1 AND track_id = $2`, userID, trackID)
		return err
	})
	if err != nil && strings.Contains(err.Error(), "likes_track_id_fkey") {
		return ErrNotFound
	}
	return err
}

// Stats are numbers for the start page.
type Stats struct {
	Tracks      int   `json:"tracks"`
	SizeBytes   int64 `json:"sizeBytes"`
	DurationMs  int64 `json:"durationMs"`
	Pending     int   `json:"pending"`
	NeedsReview int   `json:"needsReview"`
	Failed      int   `json:"failed"`
}

// Stats returns library numbers.
func (s *Service) Stats(ctx context.Context) (*Stats, error) {
	var st Stats
	err := s.Pool.QueryRow(ctx, `SELECT count(*), coalesce(sum(size_bytes), 0), coalesce(sum(duration_ms), 0) FROM tracks`).
		Scan(&st.Tracks, &st.SizeBytes, &st.DurationMs)
	if err != nil {
		return nil, err
	}
	err = s.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status IN ('pending', 'matching', 'downloading')),
		count(*) FILTER (WHERE status = 'needs_review'), count(*) FILTER (WHERE status = 'failed') FROM external_items`).
		Scan(&st.Pending, &st.NeedsReview, &st.Failed)
	return &st, err
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

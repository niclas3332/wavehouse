package library

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/niclas3332/wavehouse/internal/db"
)

// Lyrics sources.
const (
	LyricsLRCLIB  = "lrclib"
	LyricsYouTube = "youtube"
	LyricsManual  = "manual"
	LyricsNone    = "none" // nothing found
)

// Lyrics of a track. Source is "" when they were not searched yet.
type Lyrics struct {
	TrackID      string    `json:"trackId"`
	Synced       bool      `json:"synced"`
	Instrumental bool      `json:"instrumental"`
	Body         string    `json:"body"`
	Source       string    `json:"source"`
	FetchedAt    time.Time `json:"fetchedAt"`
	// OffsetMs is added to the times of synced lyrics: the silence cut from
	// the start of the file (lyrics are timed for the original recording).
	OffsetMs int `json:"offsetMs"`
}

// TrackLyrics returns the lyrics of a track (Source "" when not searched yet).
func (s *Service) TrackLyrics(ctx context.Context, trackID string) (*Lyrics, error) {
	l := Lyrics{TrackID: trackID}
	var trim int
	var synced, instrumental *bool
	var body, source *string
	var fetched *time.Time
	err := s.Pool.QueryRow(ctx, `SELECT t.trim_start_ms, l.synced, l.instrumental, l.body, l.source, l.fetched_at
		FROM tracks t LEFT JOIN lyrics l ON l.track_id = t.id WHERE t.id = $1`, trackID).
		Scan(&trim, &synced, &instrumental, &body, &source, &fetched)
	if err != nil {
		return nil, db.NotFound(err)
	}
	l.OffsetMs = -trim
	if source != nil {
		l.Synced, l.Instrumental, l.Body, l.Source, l.FetchedAt = *synced, *instrumental, *body, *source, *fetched
	}
	return &l, nil
}

// SaveLyrics stores the lyrics of a track (replacing older ones).
func (s *Service) SaveLyrics(ctx context.Context, l *Lyrics) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO lyrics (track_id, synced, instrumental, body, source, fetched_at)
		VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (track_id) DO UPDATE SET synced = $2, instrumental = $3, body = $4, source = $5, fetched_at = now()`,
		l.TrackID, l.Synced, l.Instrumental, l.Body, l.Source)
	return err
}

// TracksWithoutLyrics returns up to n tracks never searched, or searched
// without result more than retryAfter ago.
func (s *Service) TracksWithoutLyrics(ctx context.Context, retryAfter time.Duration, n int) ([]string, error) {
	rows, err := s.Pool.Query(ctx, `SELECT t.id FROM tracks t LEFT JOIN lyrics l ON l.track_id = t.id
		WHERE l.track_id IS NULL OR (l.source = $1 AND l.fetched_at < $2)
		ORDER BY t.created_at DESC LIMIT $3`, LyricsNone, time.Now().Add(-retryAfter), n)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return ids, err
}

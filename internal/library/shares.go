package library

import (
	"context"
	"time"

	"github.com/niclas3332/wavehouse/internal/db"
)

// Share is a link that plays a song without a login.
type Share struct {
	Token     string    `json:"token"`
	Track     Track     `json:"track"`
	CreatedAt time.Time `json:"createdAt"`
}

// ShareTrack returns the user's link for the song, made on the first call.
func (s *Service) ShareTrack(ctx context.Context, userID, trackID string) (string, error) {
	var token string
	err := s.Pool.QueryRow(ctx, `WITH t AS (SELECT id FROM tracks WHERE id = $3),
		ins AS (INSERT INTO track_shares (token, user_id, track_id) SELECT $1, $2, id FROM t
			ON CONFLICT (user_id, track_id) DO NOTHING RETURNING token)
		SELECT token FROM ins
		UNION ALL SELECT token FROM track_shares WHERE user_id = $2 AND track_id = $3
		LIMIT 1`, db.NewID(), userID, trackID).Scan(&token)
	return token, db.NotFound(err)
}

// SharedTrack is the song of a link.
func (s *Service) SharedTrack(ctx context.Context, token string) (*Track, error) {
	t, err := scanTrack(s.Pool.QueryRow(ctx, `SELECT `+trackCols+` FROM track_shares sh
		JOIN tracks t ON t.id = sh.track_id WHERE sh.token = $2`, "", token))
	if err != nil {
		return nil, db.NotFound(err)
	}
	return &t, nil
}

// Shares lists the user's links, newest first.
func (s *Service) Shares(ctx context.Context, userID string) ([]Share, error) {
	rows, err := s.Pool.Query(ctx, `SELECT sh.token, sh.created_at, `+trackCols+` FROM track_shares sh
		JOIN tracks t ON t.id = sh.track_id WHERE sh.user_id = $1 ORDER BY sh.created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Share{}
	for rows.Next() {
		var sh Share
		t := &sh.Track
		if err := rows.Scan(&sh.Token, &sh.CreatedAt, &t.ID, &t.Title, &t.Artist, &t.Album, &t.DurationMs, &t.Source,
			&t.MediaRef, &t.HasCover, &t.SizeBytes, &t.CreatedAt, &t.Liked, &t.SourceCodec, &t.SourceKbps, &t.SourceHz,
			&t.Genre, &t.BPM, &t.filePath, &t.coverPath); err != nil {
			return nil, err
		}
		list = append(list, sh)
	}
	return list, rows.Err()
}

// Unshare deletes one of the user's links.
func (s *Service) Unshare(ctx context.Context, userID, token string) error {
	tag, err := s.Pool.Exec(ctx, `DELETE FROM track_shares WHERE token = $1 AND user_id = $2`, token, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return db.ErrNotFound
	}
	return nil
}

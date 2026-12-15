package library

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// PlayerState is the player of a user: queue, current song and position.
// Volume stays on each device.
type PlayerState struct {
	Queue      []string        `json:"queue"`    // track ids in play order
	Original   []string        `json:"original"` // order before shuffling
	Index      int             `json:"index"`
	PositionMs int             `json:"positionMs"`
	Shuffle    bool            `json:"shuffle"`
	Repeat     string          `json:"repeat"` // off, all, one
	Context    json.RawMessage `json:"context"`
	UpdatedAt  time.Time       `json:"updatedAt"`
}

// MaxQueue is the most songs a stored queue may have.
const MaxQueue = 5000

// ErrQueueChanged: the position belongs to a song that is no longer at that
// place of the stored queue (another device changed it).
var ErrQueueChanged = errors.New("the queue was changed meanwhile")

// Player returns the stored player (nil when none).
func (s *Service) Player(ctx context.Context, userID string) (*PlayerState, error) {
	var p PlayerState
	err := s.Pool.QueryRow(ctx, `SELECT queue, original, idx, position_ms, shuffle, repeat, context, updated_at
		FROM player_state WHERE user_id = $1`, userID).
		Scan(&p.Queue, &p.Original, &p.Index, &p.PositionMs, &p.Shuffle, &p.Repeat, &p.Context, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &p, err
}

// SavePlayer stores the whole player and returns the time of the change.
func (s *Service) SavePlayer(ctx context.Context, userID string, p *PlayerState) (time.Time, error) {
	var ctxArg any
	if len(p.Context) > 0 && string(p.Context) != "null" {
		ctxArg = p.Context
	}
	var at time.Time
	err := s.Pool.QueryRow(ctx, `INSERT INTO player_state (user_id, queue, original, idx, position_ms, shuffle, repeat, context, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
		ON CONFLICT (user_id) DO UPDATE SET queue = $2, original = $3, idx = $4, position_ms = $5, shuffle = $6,
			repeat = $7, context = $8, updated_at = now()
		RETURNING updated_at`,
		userID, p.Queue, p.Original, p.Index, p.PositionMs, p.Shuffle, p.Repeat, ctxArg).Scan(&at)
	return at, err
}

// SavePlayerPosition stores only song and position, when trackID is still at
// index of the stored queue.
func (s *Service) SavePlayerPosition(ctx context.Context, userID, trackID string, index, positionMs int) (time.Time, error) {
	var at time.Time
	err := s.Pool.QueryRow(ctx, `UPDATE player_state SET idx = $3, position_ms = $4, updated_at = now()
		WHERE user_id = $1 AND queue[$3 + 1] = $2 RETURNING updated_at`, userID, trackID, index, positionMs).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return at, ErrQueueChanged
	}
	return at, err
}

// TracksByIDs returns the tracks of ids in the same order (an id may repeat);
// ids of deleted tracks are left out.
func (s *Service) TracksByIDs(ctx context.Context, userID string, ids []string) ([]Track, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+trackCols+` FROM unnest($2::text[]) WITH ORDINALITY AS u(id, n)
		JOIN tracks t ON t.id = u.id ORDER BY u.n`, userID, ids)
	if err != nil {
		return nil, err
	}
	return collectTracks(rows)
}

package library

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// CastPairing is a stored pairing with a speaker.
type CastPairing struct {
	SpeakerID string    `json:"speakerId"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

// CastCredentials returns the stored pairing of a speaker ("" = none).
func (s *Service) CastCredentials(ctx context.Context, speakerID string) (string, error) {
	var enc []byte
	err := s.Pool.QueryRow(ctx, `SELECT creds FROM cast_credentials WHERE speaker_id = $1`, speakerID).Scan(&enc)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	plain, err := s.Box.Open(enc)
	return string(plain), err
}

// SaveCastCredentials stores the pairing of a speaker (encrypted).
func (s *Service) SaveCastCredentials(ctx context.Context, speakerID, name, creds string) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO cast_credentials (speaker_id, name, creds) VALUES ($1, $2, $3)
		ON CONFLICT (speaker_id) DO UPDATE SET name = $2, creds = $3, created_at = now()`,
		speakerID, name, s.Box.Seal([]byte(creds)))
	return err
}

// DeleteCastCredentials forgets the pairing of a speaker.
func (s *Service) DeleteCastCredentials(ctx context.Context, speakerID string) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM cast_credentials WHERE speaker_id = $1`, speakerID)
	return err
}

// CastPairings lists the stored pairings, newest first.
func (s *Service) CastPairings(ctx context.Context) ([]CastPairing, error) {
	rows, err := s.Pool.Query(ctx, `SELECT speaker_id, name, created_at FROM cast_credentials ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (CastPairing, error) {
		var p CastPairing
		return p, r.Scan(&p.SpeakerID, &p.Name, &p.CreatedAt)
	})
}

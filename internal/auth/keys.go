package auth

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/niclas3332/wavehouse/internal/db"
	"github.com/niclas3332/wavehouse/internal/secret"
)

// API keys let apps like Home Assistant act as a user ("Authorization:
// Bearer wh_…"). A key never has admin rights.

// MaxKeys is the most keys a user may have.
const MaxKeys = 20

// keyPrefix starts every key, so a key is easy to recognise.
const keyPrefix = "wh_"

// Errors of the key functions.
var (
	ErrTooManyKeys = errors.New("too many API keys")
	ErrKeyName     = errors.New("the name needs 1 to 60 characters")
)

// Key is an API key as its user sees it (the token is shown only once).
type Key struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

// CreateKey adds a key for the user and returns it with its token.
func (s *Service) CreateKey(ctx context.Context, userID, name string) (Key, string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 60 {
		return Key{}, "", ErrKeyName
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Key{}, "", err
	}
	defer tx.Rollback(ctx)
	// one key at a time per user, so the limit holds
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, userID); err != nil {
		return Key{}, "", err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM api_keys WHERE user_id = $1`, userID).Scan(&n); err != nil {
		return Key{}, "", err
	}
	if n >= MaxKeys {
		return Key{}, "", ErrTooManyKeys
	}
	token := keyPrefix + secret.RandomToken(32)
	k := Key{ID: db.NewID(), Name: name}
	if err := tx.QueryRow(ctx, `INSERT INTO api_keys (id, user_id, name, token_hash) VALUES ($1, $2, $3, $4)
		RETURNING created_at`, k.ID, userID, name, s.box.Hash(token)).Scan(&k.CreatedAt); err != nil {
		return Key{}, "", err
	}
	return k, token, tx.Commit(ctx)
}

// Keys lists the keys of the user, newest first.
func (s *Service) Keys(ctx context.Context, userID string) ([]Key, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name, created_at, last_used_at FROM api_keys WHERE user_id = $1
		ORDER BY created_at DESC, id`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Key, error) {
		var k Key
		err := r.Scan(&k.ID, &k.Name, &k.CreatedAt, &k.LastUsedAt)
		return k, err
	})
}

// DeleteKey removes a key of the user (db.ErrNotFound when the user has none
// with that id).
func (s *Service) DeleteKey(ctx context.Context, userID, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM api_keys WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return db.ErrNotFound
	}
	return nil
}

// resolveKey returns the user of a "Bearer wh_…" header (nil when the key is
// unknown). The user never has admin rights.
func (s *Service) resolveKey(ctx context.Context, header string) (*User, error) {
	token, _ := strings.CutPrefix(header, "Bearer ")
	hash := s.box.Hash(token)
	var uid string
	var lastUsed *time.Time
	err := s.pool.QueryRow(ctx, `SELECT user_id, last_used_at FROM api_keys WHERE token_hash = $1`, hash).
		Scan(&uid, &lastUsed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if lastUsed == nil || time.Since(*lastUsed) > time.Hour {
		_, _ = s.pool.Exec(ctx, `UPDATE api_keys SET last_used_at = now() WHERE token_hash = $1`, hash)
	}
	u, err := s.GetUser(ctx, uid)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u.IsAdmin, u.ViaKey = false, true
	return u, nil
}

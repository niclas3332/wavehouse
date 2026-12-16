package library

import (
	"context"
	"strings"
)

// NextAuto is the rule for the end of a song, the same as next(true) in the
// web player (web/src/player/store.ts): repeat one plays the song again
// (restart), the next song follows, and at the end of the queue repeat all
// starts again at the first song; otherwise the player stops at the first song.
func NextAuto(p *PlayerState) (index int, playing bool, restart bool) {
	if len(p.Queue) == 0 {
		return 0, false, false
	}
	if p.Repeat == "one" {
		return p.Index, true, true
	}
	if p.Index+1 < len(p.Queue) {
		return p.Index + 1, true, false
	}
	return 0, p.Repeat == "all", false
}

// IsCastDevice tells whether a device id is a speaker the server plays on.
func IsCastDevice(id string) bool { return strings.HasPrefix(id, "cast-") }

// AdvancePlayer moves the player to the next song by NextAuto, when device is
// still the active device and nobody changed the player since expectVersion.
// It returns nil when that is not so (another change came first).
func (s *Service) AdvancePlayer(ctx context.Context, userID, device string, expectVersion int64) (*PlayerState, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	cur, err := scanPlayer(tx.QueryRow(ctx, `SELECT `+playerCols+` FROM player_state WHERE user_id = $1 FOR UPDATE`, userID))
	if err != nil || cur == nil || cur.ActiveDevice != device || cur.Version != expectVersion {
		return nil, err
	}
	index, playing, _ := NextAuto(cur)
	p, err := scanPlayer(tx.QueryRow(ctx, `UPDATE player_state SET idx = $2, position_ms = 0, playing = $3,
			version = version + 1, updated_at = now()
		WHERE user_id = $1 RETURNING `+playerCols, userID, index, playing))
	if err != nil {
		return nil, err
	}
	return p, tx.Commit(ctx)
}

// RendererUpdate stores what a speaker reports (position, playing, its own
// volume) when device is still the active device; otherwise it returns nil.
// A report of the position alone keeps the version: devices that push
// meanwhile are not taken as stale for it.
func (s *Service) RendererUpdate(ctx context.Context, userID, device string, positionMs int, playing bool, volume *float64) (*PlayerState, error) {
	return scanPlayer(s.Pool.QueryRow(ctx, `UPDATE player_state SET position_ms = $3, playing = $4,
			volume = coalesce($5, volume),
			version = version + CASE WHEN playing <> $4 OR volume <> coalesce($5::float8, volume) THEN 1 ELSE 0 END,
			updated_at = now()
		WHERE user_id = $1 AND active_device = $2 RETURNING `+playerCols, userID, device, positionMs, playing, volume))
}

// RendererReport stores what a speaker reports (the position, its own volume)
// when device is still the active device and the player is still at
// expectVersion: a change the renderer has not taken yet (a pause or a jump
// from a tab) stays. It never changes play/pause. A position alone keeps the
// version: devices that push meanwhile are not taken as stale for it.
func (s *Service) RendererReport(ctx context.Context, userID, device string, expectVersion int64, positionMs int, volume *float64) (*PlayerState, error) {
	return scanPlayer(s.Pool.QueryRow(ctx, `UPDATE player_state SET position_ms = $4, volume = coalesce($5, volume),
			version = version + CASE WHEN volume <> coalesce($5::float8, volume) THEN 1 ELSE 0 END,
			updated_at = now()
		WHERE user_id = $1 AND active_device = $2 AND version = $3 RETURNING `+playerCols,
		userID, device, expectVersion, positionMs, volume))
}

// ReleaseDevice pauses the player and frees the device when it is the active
// one (a speaker that failed or was taken by another app).
func (s *Service) ReleaseDevice(ctx context.Context, userID, device string) (*PlayerState, error) {
	return scanPlayer(s.Pool.QueryRow(ctx, `UPDATE player_state SET
			position_ms = position_ms + CASE WHEN playing THEN (extract(epoch FROM now() - updated_at) * 1000)::int ELSE 0 END,
			playing = false, active_device = '', version = version + 1, updated_at = now()
		WHERE user_id = $1 AND active_device = $2 RETURNING `+playerCols, userID, device))
}

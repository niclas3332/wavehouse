package library

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// PlayerState is the one player of a user, shared by all devices: queue,
// current song, position and the device that plays the sound.
type PlayerState struct {
	Queue        []string        `json:"queue"`    // track ids in play order
	Original     []string        `json:"original"` // order before shuffling
	Index        int             `json:"index"`
	PositionMs   int             `json:"positionMs"` // at UpdatedAt
	Playing      bool            `json:"playing"`
	Shuffle      bool            `json:"shuffle"`
	Repeat       string          `json:"repeat"` // off, all, one
	Context      json.RawMessage `json:"context"`
	ActiveDevice string          `json:"activeDevice"`
	Volume       float64         `json:"volume"`
	Version      int64           `json:"version"`
	QueueVersion int64           `json:"queueVersion"`
	UpdatedAt    time.Time       `json:"updatedAt"`
}

// PlayerUpdate is a change sent by a device. Queue and Original are nil when
// only song, position or playing changed.
type PlayerUpdate struct {
	Device     string
	Queue      []string
	Original   []string
	TrackID    string // song at Index (checked when Queue is nil)
	Index      int
	PositionMs int
	Playing    bool
	Shuffle    bool
	Repeat     string
	Context    json.RawMessage
	Volume     *float64 // nil: keep
	// BaseVersion is the player version the device knew (0: unknown, taken as
	// current). A push based on an older version keeps the song and position
	// of the server (a speaker may have moved on meanwhile).
	BaseVersion int64
	// Seek: the position is a jump; while a speaker plays, other positions
	// are ignored (the speaker knows the position, not the tab)
	Seek bool
	// Online tells whether a device is connected now (the active device may
	// only stay active while it is)
	Online func(device string) bool
}

// MaxQueue is the most songs a stored queue may have.
const MaxQueue = 5000

// ErrQueueChanged: the song is no longer at that place of the stored queue
// (another device changed it); the device sends the whole queue.
var ErrQueueChanged = errors.New("the queue was changed meanwhile")

const playerCols = `queue, original, idx, position_ms, playing, shuffle, repeat, context, active_device, volume,
	version, queue_version, updated_at`

func scanPlayer(row pgx.Row) (*PlayerState, error) {
	var p PlayerState
	err := row.Scan(&p.Queue, &p.Original, &p.Index, &p.PositionMs, &p.Playing, &p.Shuffle, &p.Repeat, &p.Context,
		&p.ActiveDevice, &p.Volume, &p.Version, &p.QueueVersion, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &p, err
}

// Player returns the stored player (nil when none).
func (s *Service) Player(ctx context.Context, userID string) (*PlayerState, error) {
	return scanPlayer(s.Pool.QueryRow(ctx, `SELECT `+playerCols+` FROM player_state WHERE user_id = $1`, userID))
}

// UpdatePlayer stores a change of a device. A device that starts playing
// while no connected device plays the sound becomes the active device.
func (s *Service) UpdatePlayer(ctx context.Context, userID string, u *PlayerUpdate) (*PlayerState, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	cur, err := scanPlayer(tx.QueryRow(ctx, `SELECT `+playerCols+` FROM player_state WHERE user_id = $1 FOR UPDATE`, userID))
	if err != nil {
		return nil, err
	}
	queue, original := u.Queue, u.Original
	queueChanged := queue != nil
	stale := u.BaseVersion > 0 && cur != nil && u.BaseVersion < cur.Version
	index, position := u.Index, u.PositionMs
	if queue == nil {
		if !stale && (cur == nil || u.Index < 0 || u.Index >= len(cur.Queue) || cur.Queue[u.Index] != u.TrackID) {
			return nil, ErrQueueChanged
		}
		queue, original = cur.Queue, cur.Original
	}
	if stale {
		// keep the song that plays now, found again in a new queue; a new queue
		// without it is a new choice of the device: its song from its place
		found := -1
		if cur.Index >= 0 && cur.Index < len(cur.Queue) {
			if !queueChanged {
				found = cur.Index
			} else {
				found = slices.Index(queue, cur.Queue[cur.Index])
			}
		}
		switch {
		case found >= 0:
			index, position = found, cur.Position()
		case !queueChanged:
			index, position = cur.Index, cur.Position()
		case index < 0 || index >= len(queue):
			index, position = 0, 0
		}
	}
	active := ""
	var version, queueVersion int64
	if cur != nil {
		active, version, queueVersion = cur.ActiveDevice, cur.Version, cur.QueueVersion
		if queueChanged && (!equal(cur.Queue, queue) || !equal(cur.Original, original)) {
			queueVersion++
		}
	} else {
		queueVersion = 1
	}
	if active != "" && u.Online != nil && !u.Online(active) {
		active = "" // the active device is gone
	}
	if active == "" && u.Playing {
		active = u.Device
	}
	if !stale && !u.Seek && cur != nil && IsCastDevice(active) && sameSong(cur, queue, index) {
		position = cur.Position() // the speaker knows where the song is
	}
	var ctxArg any
	if len(u.Context) > 0 && string(u.Context) != "null" {
		ctxArg = u.Context
	}
	p, err := scanPlayer(tx.QueryRow(ctx, `INSERT INTO player_state (user_id, queue, original, idx, position_ms, playing,
			shuffle, repeat, context, active_device, volume, version, queue_version, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, coalesce($11, 0.9), $12, $13, now())
		ON CONFLICT (user_id) DO UPDATE SET queue = $2, original = $3, idx = $4, position_ms = $5, playing = $6,
			shuffle = $7, repeat = $8, context = $9, active_device = $10, volume = coalesce($11, player_state.volume),
			version = $12, queue_version = $13, updated_at = now()
		RETURNING `+playerCols,
		userID, queue, original, index, position, u.Playing, u.Shuffle, u.Repeat, ctxArg, active, u.Volume,
		version+1, queueVersion))
	if err != nil {
		return nil, err
	}
	return p, tx.Commit(ctx)
}

// TransferPlayer moves the sound to device ("" = no device: playback stops).
// The position goes on from where the song is now.
func (s *Service) TransferPlayer(ctx context.Context, userID, device string) (*PlayerState, error) {
	return scanPlayer(s.Pool.QueryRow(ctx, `UPDATE player_state SET
			position_ms = position_ms + CASE WHEN playing THEN (extract(epoch FROM now() - updated_at) * 1000)::int ELSE 0 END,
			playing = playing AND $2 <> '', active_device = $2, version = version + 1, updated_at = now()
		WHERE user_id = $1 RETURNING `+playerCols, userID, device))
}

// StopPlayer pauses the player when device is still the active one (it went
// offline): the position stays where the song was then.
func (s *Service) StopPlayer(ctx context.Context, userID, device string, at time.Time) (*PlayerState, error) {
	return scanPlayer(s.Pool.QueryRow(ctx, `UPDATE player_state SET
			position_ms = position_ms + CASE WHEN playing THEN greatest(0, extract(epoch FROM $3 - updated_at) * 1000)::int ELSE 0 END,
			playing = false, active_device = '', version = version + 1, updated_at = now()
		WHERE user_id = $1 AND active_device = $2 RETURNING `+playerCols, userID, device, at))
}

// ReleasePlayers pauses all players and frees their device (server start:
// nobody is connected).
func (s *Service) ReleasePlayers(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `UPDATE player_state SET playing = false, active_device = '', version = version + 1,
		updated_at = now() WHERE playing OR active_device <> ''`)
	return err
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

// sameSong tells whether queue[index] is the song that plays in cur.
func sameSong(cur *PlayerState, queue []string, index int) bool {
	return cur.Index >= 0 && cur.Index < len(cur.Queue) && index >= 0 && index < len(queue) &&
		cur.Queue[cur.Index] == queue[index]
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// View is the player as devices see it (the "player" event and the API
// answer without the queue); the position is the one of now.
func (p *PlayerState) View() map[string]any {
	track := ""
	if p.Index >= 0 && p.Index < len(p.Queue) {
		track = p.Queue[p.Index]
	}
	return map[string]any{
		"index": p.Index, "positionMs": p.Position(), "playing": p.Playing, "shuffle": p.Shuffle, "repeat": p.Repeat,
		"context": p.Context, "activeDevice": p.ActiveDevice, "volume": p.Volume, "version": p.Version,
		"queueVersion": p.QueueVersion, "trackId": track,
	}
}

// Position returns the position now (it goes on while playing).
func (p *PlayerState) Position() int {
	if !p.Playing {
		return p.PositionMs
	}
	return p.PositionMs + int(time.Since(p.UpdatedAt).Milliseconds())
}

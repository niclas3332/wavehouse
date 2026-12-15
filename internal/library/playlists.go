package library

import (
	"context"
	"errors"
	"hash/fnv"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/niclas3332/wavehouse/internal/db"
)

// Playlist is a playlist of a user.
type Playlist struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Description  string     `json:"description"`
	ImageURL     *string    `json:"imageUrl"` // stored image, else the source's image through the picture cache
	Source       string     `json:"source"`
	SourceRef    string     `json:"sourceRef"`
	SyncEnabled  bool       `json:"syncEnabled"`
	LastSyncedAt *time.Time `json:"lastSyncedAt"`
	SyncError    string     `json:"syncError"`
	CreatedAt    time.Time  `json:"createdAt"`
	ItemCount    int        `json:"itemCount"`
	ReadyCount   int        `json:"readyCount"`   // items with an audio file
	DurationMs   int64      `json:"durationMs"`   // of the ready items
	CoverTrackID *string    `json:"coverTrackId"` // first ready track with a cover
	ItemLimit    *int       `json:"itemLimit"`    // imported playlists: only the newest N songs (nil: all)
	AsLikes      bool       `json:"asLikes"`      // feeds the liked songs and is not listed as a playlist
	OwnerID      string     `json:"-"`
	imagePath    *string
}

const playlistCols = `p.id, p.name, p.description, p.image_url, p.source, p.source_ref, p.sync_enabled, p.last_synced_at,
	p.sync_error, p.created_at, p.owner_id, p.item_limit, p.image_path, coalesce(p.image_source, ''), p.as_likes,
	(SELECT count(*) FROM playlist_items i WHERE i.playlist_id = p.id),
	(SELECT count(*) FROM playlist_items i LEFT JOIN external_items e ON e.id = i.external_item_id
		WHERE i.playlist_id = p.id AND coalesce(i.track_id, e.track_id) IS NOT NULL),
	(SELECT coalesce(sum(t.duration_ms), 0) FROM playlist_items i LEFT JOIN external_items e ON e.id = i.external_item_id
		JOIN tracks t ON t.id = coalesce(i.track_id, e.track_id) WHERE i.playlist_id = p.id),
	(SELECT t.id FROM playlist_items i LEFT JOIN external_items e ON e.id = i.external_item_id
		JOIN tracks t ON t.id = coalesce(i.track_id, e.track_id) WHERE i.playlist_id = p.id AND t.cover_path IS NOT NULL
		ORDER BY i.position LIMIT 1)`

func scanPlaylist(row pgx.Row) (Playlist, error) {
	var p Playlist
	var source string
	err := row.Scan(&p.ID, &p.Name, &p.Description, &p.ImageURL, &p.Source, &p.SourceRef, &p.SyncEnabled, &p.LastSyncedAt,
		&p.SyncError, &p.CreatedAt, &p.OwnerID, &p.ItemLimit, &p.imagePath, &source, &p.AsLikes,
		&p.ItemCount, &p.ReadyCount, &p.DurationMs, &p.CoverTrackID)
	switch {
	case p.imagePath != nil:
		h := fnv.New32a()
		_, _ = h.Write([]byte(source))
		u := "/api/v1/playlists/" + p.ID + "/image?v=" + strconv.FormatUint(uint64(h.Sum32()), 36)
		p.ImageURL = &u
	case p.ImageURL != nil && *p.ImageURL != "":
		u := "/api/v1/img?u=" + url.QueryEscape(*p.ImageURL) // not stored yet
		p.ImageURL = &u
	default:
		p.ImageURL = nil
	}
	return p, err
}

// ImagePath is the absolute path of the stored playlist image ("" when none).
func (s *Service) ImagePath(p *Playlist) string {
	if p.imagePath == nil {
		return ""
	}
	return filepath.Join(s.DataDir, *p.imagePath)
}

// PlaylistImageSource returns the image address of the source and the
// address the stored file came from ("" when none).
func (s *Service) PlaylistImageSource(ctx context.Context, id string) (src, stored string, err error) {
	err = s.Pool.QueryRow(ctx, `SELECT coalesce(image_url, ''), coalesce(image_source, '') FROM playlists WHERE id = $1`, id).
		Scan(&src, &stored)
	return src, stored, db.NotFound(err)
}

// SetPlaylistImage stores the image file (relative to the data directory)
// loaded from source.
func (s *Service) SetPlaylistImage(ctx context.Context, id, rel, source string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE playlists SET image_path = $2, image_source = $3 WHERE id = $1`, id, rel, source)
	return err
}

// Playlists lists the playlists of a user.
func (s *Service) Playlists(ctx context.Context, userID string) ([]Playlist, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+playlistCols+` FROM playlists p WHERE p.owner_id = $1 AND NOT p.as_likes
		ORDER BY lower(p.name), p.id`, userID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Playlist, error) { return scanPlaylist(r) })
	if list == nil {
		list = []Playlist{}
	}
	return list, err
}

// Playlist loads a playlist of the user.
func (s *Service) Playlist(ctx context.Context, userID, id string) (*Playlist, error) {
	p, err := scanPlaylist(s.Pool.QueryRow(ctx, `SELECT `+playlistCols+` FROM playlists p WHERE p.id = $1`, id))
	if err != nil {
		return nil, db.NotFound(err)
	}
	if p.OwnerID != userID {
		return nil, ErrNotFound
	}
	return &p, nil
}

// PendingItem is a playlist entry without audio file yet.
type PendingItem struct {
	ItemID     int64  `json:"itemId"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	DurationMs int    `json:"durationMs"`
	Status     string `json:"status"`
	Error      string `json:"error"`
}

// Item is an entry of a playlist.
type Item struct {
	Position int `json:"position"`
	// own order of an imported playlist (nil: not placed yet); manual
	// playlists use the position
	CustomRank *int         `json:"customRank"`
	AddedAt    time.Time    `json:"addedAt"`
	Track      *Track       `json:"track"`
	Pending    *PendingItem `json:"pending"`
}

// Items returns the entries of a playlist in order.
func (s *Service) Items(ctx context.Context, userID, playlistID string) ([]Item, error) {
	rows, err := s.Pool.Query(ctx, `SELECT i.position, i.custom_rank, i.added_at, t.id IS NOT NULL,
		coalesce(t.id, ''), coalesce(t.title, ''), coalesce(t.artist, ''), coalesce(t.album, ''), coalesce(t.duration_ms, 0),
		coalesce(t.source, ''), t.media_ref, t.cover_path IS NOT NULL, coalesce(t.size_bytes, 0), coalesce(t.created_at, now()),
		EXISTS (SELECT 1 FROM likes l WHERE l.user_id = $1 AND l.track_id = t.id),
		t.source_codec, t.source_kbps, t.source_hz, coalesce(t.genre, ''), round(nullif(t.bpm, 0)::numeric, 1)::float8,
		coalesce(e.id, 0), coalesce(e.title, ''), coalesce(e.artist, ''), coalesce(e.duration_ms, 0), coalesce(e.status, ''),
		coalesce(e.error, '')
		FROM playlist_items i
		LEFT JOIN external_items e ON e.id = i.external_item_id
		LEFT JOIN tracks t ON t.id = coalesce(i.track_id, e.track_id)
		WHERE i.playlist_id = $2 ORDER BY i.position`, userID, playlistID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Item, error) {
		var it Item
		var hasTrack bool
		var t Track
		var p PendingItem
		err := r.Scan(&it.Position, &it.CustomRank, &it.AddedAt, &hasTrack, &t.ID, &t.Title, &t.Artist, &t.Album, &t.DurationMs,
			&t.Source, &t.MediaRef, &t.HasCover, &t.SizeBytes, &t.CreatedAt, &t.Liked,
			&t.SourceCodec, &t.SourceKbps, &t.SourceHz, &t.Genre, &t.BPM,
			&p.ItemID, &p.Title, &p.Artist, &p.DurationMs, &p.Status, &p.Error)
		if hasTrack {
			it.Track = &t
		} else {
			it.Pending = &p
		}
		return it, err
	})
	if list == nil {
		list = []Item{}
	}
	return list, err
}

// CreatePlaylist adds a manual playlist.
func (s *Service) CreatePlaylist(ctx context.Context, userID, name, description string) (*Playlist, error) {
	id := db.NewID()
	if _, err := s.Pool.Exec(ctx, `INSERT INTO playlists (id, owner_id, name, description) VALUES ($1, $2, $3, $4)`,
		id, userID, name, description); err != nil {
		return nil, err
	}
	return s.Playlist(ctx, userID, id)
}

// PlaylistChange holds the fields to change; nil fields stay.
type PlaylistChange struct {
	Name        *string
	Description *string
	SyncEnabled *bool
	ItemLimit   *int // 0: all songs
}

// UpdatePlaylist changes a playlist. limitChanged reports a new item limit of
// an imported playlist (it needs a sync then).
func (s *Service) UpdatePlaylist(ctx context.Context, userID, id string, c PlaylistChange) (limitChanged bool, err error) {
	p, err := s.Playlist(ctx, userID, id)
	if err != nil {
		return false, err
	}
	setLimit := c.ItemLimit != nil && p.Source != "manual"
	var limit *int
	if setLimit && *c.ItemLimit > 0 {
		limit = c.ItemLimit
	}
	_, err = s.Pool.Exec(ctx, `UPDATE playlists SET name = coalesce($2, name), description = coalesce($3, description),
		sync_enabled = coalesce($4, sync_enabled), item_limit = CASE WHEN $5 THEN $6 ELSE item_limit END, updated_at = now()
		WHERE id = $1`, id, c.Name, c.Description, c.SyncEnabled, setLimit, limit)
	if err != nil {
		return false, err
	}
	old := 0
	if p.ItemLimit != nil {
		old = *p.ItemLimit
	}
	return setLimit && old != *c.ItemLimit, nil
}

// DeletePlaylist removes a playlist and its image (the tracks stay in the library).
func (s *Service) DeletePlaylist(ctx context.Context, userID, id string) error {
	var image *string
	err := s.Pool.QueryRow(ctx, `DELETE FROM playlists WHERE id = $1 AND owner_id = $2 RETURNING image_path`, id, userID).Scan(&image)
	if err != nil {
		return db.NotFound(err)
	}
	if image != nil {
		_ = os.Remove(filepath.Join(s.DataDir, *image))
	}
	return nil
}

// errNotManual: tracks can only be added to or removed from manual playlists.
var errNotManual = errors.New("only manual playlists can be changed; imported playlists follow their source")

// errNotImported: only imported playlists can feed the liked songs.
var errNotImported = errors.New("only imported playlists can be used as liked songs")

// IsNotImported reports the error of using a manual playlist as liked songs.
func IsNotImported(err error) bool { return errors.Is(err, errNotImported) }

// IsNotManual reports the error of changing an imported playlist.
func IsNotManual(err error) bool { return errors.Is(err, errNotManual) }

// AddTracks appends library tracks to a manual playlist.
func (s *Service) AddTracks(ctx context.Context, userID, id string, trackIDs []string) error {
	p, err := s.Playlist(ctx, userID, id)
	if err != nil {
		return err
	}
	if p.Source != "manual" {
		return errNotManual
	}
	return db.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM playlists WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO playlist_items (playlist_id, position, track_id)
			SELECT $1, (SELECT coalesce(max(position), -1) FROM playlist_items WHERE playlist_id = $1) + n.ord, n.tid
			FROM unnest($2::text[]) WITH ORDINALITY AS n(tid, ord) JOIN tracks t ON t.id = n.tid`, id, trackIDs)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE playlists SET updated_at = now() WHERE id = $1`, id)
		return err
	})
}

// AddItems appends source items (songs that may still be downloading) to a
// manual playlist; they show as their track once it is downloaded.
func (s *Service) AddItems(ctx context.Context, userID, id string, itemIDs []int64) error {
	p, err := s.Playlist(ctx, userID, id)
	if err != nil {
		return err
	}
	if p.Source != "manual" {
		return errNotManual
	}
	return db.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM playlists WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO playlist_items (playlist_id, position, external_item_id)
			SELECT $1, (SELECT coalesce(max(position), -1) FROM playlist_items WHERE playlist_id = $1) + n.ord, n.iid
			FROM unnest($2::bigint[]) WITH ORDINALITY AS n(iid, ord) JOIN external_items e ON e.id = n.iid`, id, itemIDs)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE playlists SET updated_at = now() WHERE id = $1`, id)
		return err
	})
}

// SetPlaylistImageURL sets the picture address of a playlist (a service's image).
func (s *Service) SetPlaylistImageURL(ctx context.Context, id, u string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE playlists SET image_url = nullif($2, '') WHERE id = $1`, id, u)
	return err
}

// RemoveItem removes the entry at a position of a manual playlist.
func (s *Service) RemoveItem(ctx context.Context, userID, id string, position int) error {
	p, err := s.Playlist(ctx, userID, id)
	if err != nil {
		return err
	}
	if p.Source != "manual" {
		return errNotManual
	}
	return db.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM playlist_items WHERE playlist_id = $1 AND position = $2`, id, position)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return renumber(ctx, tx, id)
	})
}

// MoveItem moves the entry at from to the position to (manual playlists).
func (s *Service) MoveItem(ctx context.Context, userID, id string, from, to int) error {
	p, err := s.Playlist(ctx, userID, id)
	if err != nil {
		return err
	}
	if p.Source != "manual" {
		return errNotManual
	}
	return db.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		// shift with an offset first: the primary key forbids duplicates in between
		if _, err := tx.Exec(ctx, `UPDATE playlist_items SET position = CASE
				WHEN position = $2 THEN $3
				WHEN $2 < $3 AND position > $2 AND position <= $3 THEN position - 1
				WHEN $2 > $3 AND position >= $3 AND position < $2 THEN position + 1
				ELSE position END + 1000000
			WHERE playlist_id = $1`, id, from, to); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE playlist_items SET position = position - 1000000 WHERE playlist_id = $1`, id)
		return err
	})
}

// RemoveItems removes the entries at several positions of a manual playlist.
func (s *Service) RemoveItems(ctx context.Context, userID, id string, positions []int) error {
	p, err := s.Playlist(ctx, userID, id)
	if err != nil {
		return err
	}
	if p.Source != "manual" {
		return errNotManual
	}
	return db.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM playlist_items WHERE playlist_id = $1 AND position = ANY($2)`, id, positions); err != nil {
			return err
		}
		if err := renumber(ctx, tx, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE playlists SET updated_at = now() WHERE id = $1`, id)
		return err
	})
}

// ErrBadOrder: the new order does not name every entry exactly once.
var ErrBadOrder = errors.New("the order must name every position of the playlist exactly once")

// Reorder stores a new order: positions of all entries in the new order.
// Manual playlists get new positions; imported playlists keep the source
// order in the position and store the own order in custom_rank.
func (s *Service) Reorder(ctx context.Context, userID, id string, positions []int) error {
	p, err := s.Playlist(ctx, userID, id)
	if err != nil {
		return err
	}
	return db.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM playlists WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		var n int
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT count(*), count(*) = cardinality($2::int[])
				AND count(*) = (SELECT count(DISTINCT x) FROM unnest($2::int[]) x)
				AND bool_and(position = ANY($2)) FROM playlist_items WHERE playlist_id = $1`, id, positions).Scan(&n, &ok); err != nil {
			return err
		}
		if !ok || n == 0 {
			return ErrBadOrder
		}
		if p.Source != "manual" {
			_, err := tx.Exec(ctx, `UPDATE playlist_items i SET custom_rank = n.ord - 1
				FROM unnest($2::int[]) WITH ORDINALITY AS n(pos, ord) WHERE i.playlist_id = $1 AND i.position = n.pos`, id, positions)
			return err
		}
		// offset first: the primary key forbids duplicates in between
		if _, err := tx.Exec(ctx, `UPDATE playlist_items i SET position = n.ord - 1 + 1000000
				FROM unnest($2::int[]) WITH ORDINALITY AS n(pos, ord) WHERE i.playlist_id = $1 AND i.position = n.pos`, id, positions); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE playlist_items SET position = position - 1000000 WHERE playlist_id = $1`, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE playlists SET updated_at = now() WHERE id = $1`, id)
		return err
	})
}

// renumber makes the positions 0..n-1 again.
func renumber(ctx context.Context, tx pgx.Tx, playlistID string) error {
	_, err := tx.Exec(ctx, `UPDATE playlist_items i SET position = n.rn + 1000000 FROM (
			SELECT position, row_number() OVER (ORDER BY position) - 1 AS rn FROM playlist_items WHERE playlist_id = $1
		) n WHERE i.playlist_id = $1 AND i.position = n.position`, playlistID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE playlist_items SET position = position - 1000000 WHERE playlist_id = $1`, playlistID)
	return err
}

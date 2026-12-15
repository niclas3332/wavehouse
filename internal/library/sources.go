package library

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/niclas3332/wavehouse/internal/db"
	"github.com/niclas3332/wavehouse/internal/matcher"
	"github.com/niclas3332/wavehouse/internal/media"
)

// ---------- source accounts ----------

// SourceAccount is a connection of a user to a playlist source.
type SourceAccount struct {
	Kind      string    `json:"kind"`
	BaseURL   string    `json:"baseUrl"`
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"createdAt"`
}

// SaveSourceAccount stores a connection; secretJSON is encrypted.
func (s *Service) SaveSourceAccount(ctx context.Context, userID, kind, baseURL, label string, secretJSON []byte) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO source_accounts (user_id, kind, base_url, secret, label) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (user_id, kind) DO UPDATE SET base_url = EXCLUDED.base_url, secret = EXCLUDED.secret, label = EXCLUDED.label`,
		userID, kind, baseURL, s.Box.Seal(secretJSON), label)
	return err
}

// UpdateSourceSecret replaces only the secret (refreshed OAuth tokens).
func (s *Service) UpdateSourceSecret(ctx context.Context, userID, kind string, secretJSON []byte) error {
	_, err := s.Pool.Exec(ctx, `UPDATE source_accounts SET secret = $3 WHERE user_id = $1 AND kind = $2`,
		userID, kind, s.Box.Seal(secretJSON))
	return err
}

// SourceAccounts lists the connections of a user.
func (s *Service) SourceAccounts(ctx context.Context, userID string) ([]SourceAccount, error) {
	rows, err := s.Pool.Query(ctx, `SELECT kind, base_url, label, created_at FROM source_accounts WHERE user_id = $1 ORDER BY kind`, userID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (SourceAccount, error) {
		var a SourceAccount
		return a, r.Scan(&a.Kind, &a.BaseURL, &a.Label, &a.CreatedAt)
	})
	if list == nil {
		list = []SourceAccount{}
	}
	return list, err
}

// SourceSecret returns base URL and decrypted secret of a connection.
func (s *Service) SourceSecret(ctx context.Context, userID, kind string) (string, []byte, error) {
	var base string
	var enc []byte
	err := s.Pool.QueryRow(ctx, `SELECT base_url, secret FROM source_accounts WHERE user_id = $1 AND kind = $2`, userID, kind).
		Scan(&base, &enc)
	if err != nil {
		return "", nil, db.NotFound(err)
	}
	plain, err := s.Box.Open(enc)
	return base, plain, err
}

// DeleteSourceAccount removes a connection (imported playlists stay, sync stops).
func (s *Service) DeleteSourceAccount(ctx context.Context, userID, kind string) error {
	return db.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM source_accounts WHERE user_id = $1 AND kind = $2`, userID, kind); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE playlists SET sync_enabled = false WHERE owner_id = $1 AND source = $2`, userID, kind)
		return err
	})
}

// ---------- imported playlists ----------

// ImportPlaylist creates (or returns) the playlist for a source playlist.
// limit > 0 keeps only the newest songs; on a new import of an existing
// playlist the limit is replaced.
func (s *Service) ImportPlaylist(ctx context.Context, userID, source, ref, name, image string, limit int) (*Playlist, error) {
	var img *string
	if image != "" {
		img = &image
	}
	var lim *int
	if limit > 0 {
		lim = &limit
	}
	var id string
	err := s.Pool.QueryRow(ctx, `INSERT INTO playlists (id, owner_id, name, image_url, source, source_ref, sync_enabled, item_limit)
		VALUES ($1, $2, $3, $4, $5, $6, true, $7)
		ON CONFLICT (owner_id, source, source_ref) WHERE source <> 'manual' DO UPDATE SET sync_enabled = true,
			item_limit = EXCLUDED.item_limit
		RETURNING id`, db.NewID(), userID, name, img, source, ref, lim).Scan(&id)
	if err != nil {
		return nil, err
	}
	return s.Playlist(ctx, userID, id)
}

// SyncTarget is a playlist to synchronize.
type SyncTarget struct {
	ID            string
	OwnerID       string
	Source        string
	SourceRef     string
	SourceVersion string
	ItemLimit     int // 0: all
	AsLikes       bool
}

// SyncTarget loads the sync data of a playlist.
func (s *Service) SyncTarget(ctx context.Context, id string) (*SyncTarget, error) {
	var t SyncTarget
	err := s.Pool.QueryRow(ctx, `SELECT id, owner_id, source, source_ref, source_version, coalesce(item_limit, 0), as_likes
		FROM playlists WHERE id = $1`, id).
		Scan(&t.ID, &t.OwnerID, &t.Source, &t.SourceRef, &t.SourceVersion, &t.ItemLimit, &t.AsLikes)
	if err != nil {
		return nil, db.NotFound(err)
	}
	return &t, nil
}

// DueSyncTargets returns imported playlists with sync on whose last sync is
// older than the interval.
func (s *Service) DueSyncTargets(ctx context.Context, interval time.Duration) ([]SyncTarget, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id, owner_id, source, source_ref, source_version, coalesce(item_limit, 0), as_likes FROM playlists
		WHERE sync_enabled AND source <> 'manual' AND (last_synced_at IS NULL OR last_synced_at < $1)
		ORDER BY last_synced_at NULLS FIRST`, time.Now().Add(-interval))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (SyncTarget, error) {
		var t SyncTarget
		return t, r.Scan(&t.ID, &t.OwnerID, &t.Source, &t.SourceRef, &t.SourceVersion, &t.ItemLimit, &t.AsLikes)
	})
}

// MarkSynced stores the result of a sync without content change.
func (s *Service) MarkSynced(ctx context.Context, id string, syncErr error) error {
	msg := ""
	if syncErr != nil {
		msg = syncErr.Error()
	}
	_, err := s.Pool.Exec(ctx, `UPDATE playlists SET last_synced_at = now(), sync_error = $2 WHERE id = $1`, id, msg)
	return err
}

// SourceItem is a song to store for a playlist.
type SourceItem struct {
	Source     string // spotify | youtube (videos of a YouTube playlist)
	ExternalID string
	Title      string
	Artist     string
	Album      string
	DurationMs int
	ISRC       string
	CoverURL   string
	AddedAt    *time.Time
}

// Newest keeps the n newest songs (n <= 0: all) in their order. Songs with an
// added date are ranked by it (newest first, ties by later position); without
// dates (YouTube playlists) the last n positions count as the newest.
func Newest(items []SourceItem, n int) []SourceItem {
	if n <= 0 || len(items) <= n {
		return items
	}
	dated := true
	for _, it := range items {
		if it.AddedAt == nil {
			dated = false
			break
		}
	}
	if !dated {
		return items[len(items)-n:]
	}
	idx := make([]int, len(items))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		ta, tb := *items[idx[a]].AddedAt, *items[idx[b]].AddedAt
		if !ta.Equal(tb) {
			return ta.After(tb)
		}
		return idx[a] > idx[b]
	})
	keep := make([]bool, len(items))
	for _, i := range idx[:n] {
		keep[i] = true
	}
	out := make([]SourceItem, 0, n)
	for i, it := range items {
		if keep[i] {
			out = append(out, it)
		}
	}
	return out
}

// ReplaceItems stores the content of a synchronized playlist: upserts the
// source items, rewrites the playlist entries and returns the ids of items
// that still need work (status pending).
func (s *Service) ReplaceItems(ctx context.Context, playlistID, userID, name, image, version string, items []SourceItem) ([]int64, error) {
	var pending []int64
	err := db.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM playlists WHERE id = $1 FOR UPDATE`, playlistID); err != nil {
			return err
		}
		ids := make([]int64, len(items))
		for i, it := range items {
			var isrc, cover *string
			if it.ISRC != "" {
				isrc = &it.ISRC
			}
			if it.CoverURL != "" {
				cover = &it.CoverURL
			}
			var ref *string
			if it.Source == media.YouTube {
				r := media.NewRef(media.YouTube, it.ExternalID).String()
				ref = &r
			}
			var status string
			err := tx.QueryRow(ctx, `INSERT INTO external_items (source, external_id, title, artist, album, duration_ms, isrc,
					cover_url, media_ref, requested_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
				ON CONFLICT (source, external_id) DO UPDATE SET title = EXCLUDED.title, artist = EXCLUDED.artist,
					album = EXCLUDED.album, duration_ms = EXCLUDED.duration_ms,
					isrc = coalesce(EXCLUDED.isrc, external_items.isrc), cover_url = coalesce(EXCLUDED.cover_url, external_items.cover_url)
				RETURNING id, status`, it.Source, it.ExternalID, it.Title, it.Artist, it.Album, it.DurationMs, isrc, cover, ref, userID).
				Scan(&ids[i], &status)
			if err != nil {
				return err
			}
			if status == "pending" {
				pending = append(pending, ids[i])
			}
		}
		// keep the own order of the user: per song, in source order for songs
		// that are in the playlist more than once
		ranks := map[int64][]int{}
		rr, err := tx.Query(ctx, `SELECT external_item_id, custom_rank FROM playlist_items
			WHERE playlist_id = $1 AND external_item_id IS NOT NULL AND custom_rank IS NOT NULL ORDER BY position`, playlistID)
		if err != nil {
			return err
		}
		for rr.Next() {
			var id int64
			var rank int
			if err := rr.Scan(&id, &rank); err != nil {
				rr.Close()
				return err
			}
			ranks[id] = append(ranks[id], rank)
		}
		rr.Close()
		if err := rr.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM playlist_items WHERE playlist_id = $1`, playlistID); err != nil {
			return err
		}
		rows := make([][]any, len(items))
		for i, it := range items {
			added := time.Now()
			if it.AddedAt != nil {
				added = *it.AddedAt
			}
			var rank *int
			if r := ranks[ids[i]]; len(r) > 0 {
				rank = &r[0]
				ranks[ids[i]] = r[1:]
			}
			rows[i] = []any{playlistID, i, ids[i], added, rank}
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"playlist_items"}, []string{"playlist_id", "position", "external_item_id", "added_at", "custom_rank"},
			pgx.CopyFromRows(rows)); err != nil {
			return err
		}
		var img *string
		if image != "" {
			img = &image
		}
		_, err = tx.Exec(ctx, `UPDATE playlists SET name = CASE WHEN $2 = '' THEN name ELSE $2 END,
			image_url = coalesce($3, image_url), source_version = $4, last_synced_at = now(), sync_error = '', updated_at = now()
			WHERE id = $1`, playlistID, name, img, version)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, feedLikesOfPlaylist, playlistID)
		return err
	})
	return pending, err
}

// ---------- source items (matching, downloads, review) ----------

// ExternalItem is a song of a playlist source.
type ExternalItem struct {
	ID          int64                `json:"id"`
	Source      string               `json:"source"`
	ExternalID  string               `json:"externalId"`
	Title       string               `json:"title"`
	Artist      string               `json:"artist"`
	Album       string               `json:"album"`
	DurationMs  int                  `json:"durationMs"`
	ISRC        string               `json:"isrc"`
	CoverURL    string               `json:"coverUrl"`
	Status      string               `json:"status"`
	MediaRef    string               `json:"mediaRef"` // chosen song at a service
	TrackID     string               `json:"trackId"`
	Candidates  []matcher.Candidate  `json:"candidates"`
	Error       string               `json:"error"`
	UpdatedAt   time.Time            `json:"updatedAt"`
	RequestedBy string               `json:"-"`
	Playlists   []ExternalItemParent `json:"playlists,omitempty"`
}

// ExternalItemParent names a playlist an item belongs to.
type ExternalItemParent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const itemCols = `e.id, e.source, e.external_id, e.title, e.artist, e.album, e.duration_ms, coalesce(e.isrc, ''),
	coalesce(e.cover_url, ''), e.status, coalesce(e.media_ref, ''), coalesce(e.track_id, ''), e.candidates, e.error,
	e.updated_at, coalesce(e.requested_by, '')`

func scanItem(row pgx.Row) (ExternalItem, error) {
	var it ExternalItem
	var cand []byte
	err := row.Scan(&it.ID, &it.Source, &it.ExternalID, &it.Title, &it.Artist, &it.Album, &it.DurationMs, &it.ISRC,
		&it.CoverURL, &it.Status, &it.MediaRef, &it.TrackID, &cand, &it.Error, &it.UpdatedAt, &it.RequestedBy)
	if err == nil {
		_ = json.Unmarshal(cand, &it.Candidates)
		if it.Candidates == nil {
			it.Candidates = []matcher.Candidate{}
		}
	}
	return it, err
}

// Item loads a source item.
func (s *Service) Item(ctx context.Context, id int64) (*ExternalItem, error) {
	it, err := scanItem(s.Pool.QueryRow(ctx, `SELECT `+itemCols+` FROM external_items e WHERE e.id = $1`, id))
	if err != nil {
		return nil, db.NotFound(err)
	}
	return &it, nil
}

// SetItemMeta sets title, artist and duration of an item (single videos are
// added before their metadata is known).
func (s *Service) SetItemMeta(ctx context.Context, id int64, title, artist string, durationMs int) error {
	_, err := s.Pool.Exec(ctx, `UPDATE external_items SET title = $2, artist = $3, duration_ms = $4, updated_at = now() WHERE id = $1`,
		id, title, artist, durationMs)
	return err
}

// SetItemStatus changes status and error of an item.
func (s *Service) SetItemStatus(ctx context.Context, id int64, status, errMsg string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE external_items SET status = $2, error = $3, updated_at = now() WHERE id = $1`, id, status, errMsg)
	return err
}

// SetItemMatch stores the candidates and, when chosen != "", the song to load.
func (s *Service) SetItemMatch(ctx context.Context, id int64, cands []matcher.Candidate, chosen media.Ref) error {
	cj, _ := json.Marshal(cands)
	status := "needs_review"
	var ref *string
	if chosen != "" {
		r := chosen.String()
		status, ref = "downloading", &r
	}
	_, err := s.Pool.Exec(ctx, `UPDATE external_items SET candidates = $2, media_ref = coalesce($3, media_ref),
		status = $4, error = '', updated_at = now() WHERE id = $1`, id, cj, ref, status)
	return err
}

// ChooseMedia sets the song of an item by hand (review list).
func (s *Service) ChooseMedia(ctx context.Context, id int64, ref media.Ref) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE external_items SET media_ref = $2, status = 'downloading', error = '', updated_at = now()
		WHERE id = $1`, id, ref.String())
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// LinkTrack marks all items waiting for a song as done with the track.
func (s *Service) LinkTrack(ctx context.Context, ref media.Ref, trackID string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE external_items SET track_id = $2, status = 'done', error = '', updated_at = now()
		WHERE media_ref = $1 AND status IN ('pending', 'matching', 'downloading', 'failed', 'cancelled')`, ref.String(), trackID)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, feedLikesOfRef, ref.String())
	return err
}

// CancelItems marks source items whose jobs were cancelled (only those still
// waiting or loading).
func (s *Service) CancelItems(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := s.Pool.Exec(ctx, `UPDATE external_items SET status = 'cancelled', error = '', updated_at = now()
		WHERE id = ANY($1) AND status IN ('pending', 'matching', 'downloading')`, ids)
	return err
}

// TrackIDByRef returns the library track of a song ("" when none).
func (s *Service) TrackIDByRef(ctx context.Context, ref media.Ref) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx, `SELECT id FROM tracks WHERE media_ref = $1`, ref.String()).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// ItemFilter selects items for the downloads and review pages.
type ItemFilter struct {
	Statuses []string
	UserID   string // only items in playlists of this user ("" = all)
	Limit    int
}

// Items lists source items, newest change first, with their playlists.
func (s *Service) ExternalItems(ctx context.Context, f ItemFilter) ([]ExternalItem, error) {
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 500
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+itemCols+`,
		coalesce((SELECT json_agg(json_build_object('id', p.id, 'name', p.name) ORDER BY p.name)
			FROM (SELECT DISTINCT p.id, p.name FROM playlist_items i JOIN playlists p ON p.id = i.playlist_id
				WHERE i.external_item_id = e.id AND ($2 = '' OR p.owner_id = $2)) p), '[]')
		FROM external_items e
		WHERE e.status = ANY($1) AND ($2 = '' OR EXISTS (SELECT 1 FROM playlist_items i JOIN playlists p ON p.id = i.playlist_id
			WHERE i.external_item_id = e.id AND p.owner_id = $2) OR e.requested_by = $2)
		ORDER BY e.updated_at DESC LIMIT $3`, f.Statuses, f.UserID, f.Limit)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ExternalItem, error) {
		var it ExternalItem
		var cand, parents []byte
		err := r.Scan(&it.ID, &it.Source, &it.ExternalID, &it.Title, &it.Artist, &it.Album, &it.DurationMs, &it.ISRC,
			&it.CoverURL, &it.Status, &it.MediaRef, &it.TrackID, &cand, &it.Error, &it.UpdatedAt, &it.RequestedBy, &parents)
		_ = json.Unmarshal(cand, &it.Candidates)
		_ = json.Unmarshal(parents, &it.Playlists)
		if it.Candidates == nil {
			it.Candidates = []matcher.Candidate{}
		}
		return it, err
	})
	if list == nil {
		list = []ExternalItem{}
	}
	return list, err
}

// SongMeta is what is known about a song before it is downloaded (from a
// search result). Empty fields are filled in by the download.
type SongMeta struct {
	Title      string
	Artist     string
	DurationMs int
	CoverURL   string
}

// AddSingle creates (or returns) the source item for a single song of a service.
func (s *Service) AddSingle(ctx context.Context, userID string, ref media.Ref, meta SongMeta) (int64, string, error) {
	var id int64
	var status string
	var cover *string
	if meta.CoverURL != "" {
		cover = &meta.CoverURL
	}
	err := s.Pool.QueryRow(ctx, `INSERT INTO external_items (source, external_id, title, artist, duration_ms, cover_url, media_ref, requested_by)
		VALUES ($1, $2, coalesce(nullif($3, ''), $2), $4, $5, $6, $7, $8)
		ON CONFLICT (source, external_id) DO UPDATE SET requested_by = coalesce(external_items.requested_by, EXCLUDED.requested_by),
			title = CASE WHEN external_items.title = external_items.external_id THEN EXCLUDED.title ELSE external_items.title END,
			artist = CASE WHEN external_items.artist = '' THEN EXCLUDED.artist ELSE external_items.artist END,
			duration_ms = CASE WHEN external_items.duration_ms = 0 THEN EXCLUDED.duration_ms ELSE external_items.duration_ms END,
			cover_url = coalesce(external_items.cover_url, EXCLUDED.cover_url)
		RETURNING id, status`, ref.Service(), ref.ID(), meta.Title, meta.Artist, meta.DurationMs, cover, ref.String(), userID).
		Scan(&id, &status)
	return id, status, err
}

// MediaState says whether a song is in the library or on its way.
type MediaState struct {
	TrackID string `json:"trackId,omitempty"` // in the library
	Status  string `json:"status,omitempty"`  // status of the newest source item, when not in the library
}

// MediaStates returns the state of each known ref (unknown refs are missing).
func (s *Service) MediaStates(ctx context.Context, refs []string) (map[string]MediaState, error) {
	out := map[string]MediaState{}
	if len(refs) == 0 {
		return out, nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT v.ref, coalesce(t.id, ''),
			coalesce((SELECT e.status FROM external_items e WHERE e.media_ref = v.ref ORDER BY e.updated_at DESC LIMIT 1), '')
		FROM unnest($1::text[]) v(ref) LEFT JOIN tracks t ON t.media_ref = v.ref`, refs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref string
		var st MediaState
		if err := rows.Scan(&ref, &st.TrackID, &st.Status); err != nil {
			return nil, err
		}
		if st.TrackID != "" {
			st.Status = ""
		}
		if st.TrackID != "" || st.Status != "" {
			out[ref] = st
		}
	}
	return out, rows.Err()
}

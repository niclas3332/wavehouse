package library

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/niclas3332/wavehouse/internal/db"
)

// Liked songs fed by imported playlists ("Use as liked songs", playlists.as_likes).
//
// Rules:
//   - A song of such a playlist that has a track becomes a like (origin 'source'),
//     unless the user removed it from their liked songs before (like_removals).
//   - The "only the newest N" limit only limits fetching: a song that falls out of
//     it stays liked. Only a song that is gone from the full list at the source
//     (source_members) loses its like, and only when the like came from a source
//     and no other feeding playlist still has the song.

// feedLikes adds the likes of feeding playlists; filter narrows the items ($1).
func feedLikes(filter string) string {
	return `INSERT INTO likes (user_id, track_id, origin, created_at)
		SELECT p.owner_id, e.track_id, 'source', min(i.added_at)
		FROM playlists p
		JOIN playlist_items i ON i.playlist_id = p.id
		JOIN external_items e ON e.id = i.external_item_id
		WHERE p.as_likes AND e.track_id IS NOT NULL AND ` + filter + `
			AND NOT EXISTS (SELECT 1 FROM like_removals r WHERE r.user_id = p.owner_id AND r.external_item_id = e.id)
		GROUP BY p.owner_id, e.track_id
		ON CONFLICT (user_id, track_id) DO NOTHING`
}

var (
	feedLikesOfPlaylist = feedLikes(`p.id = $1`)
	feedLikesOfRef      = feedLikes(`e.media_ref = $1`)
)

// otherFeedHas is true when another feeding playlist of the owner ($1) besides
// $2 still has a song with the track (column expression trackExpr).
func otherFeedHas(trackExpr string) string {
	return `EXISTS (SELECT 1 FROM playlists o
		JOIN external_items oe ON oe.track_id = ` + trackExpr + `
		WHERE o.owner_id = $1 AND o.as_likes AND o.id <> $2 AND (
			EXISTS (SELECT 1 FROM source_members m WHERE m.playlist_id = o.id AND m.source = oe.source AND m.external_id = oe.external_id)
			OR EXISTS (SELECT 1 FROM playlist_items oi WHERE oi.playlist_id = o.id AND oi.external_item_id = oe.id)))`
}

// SetAsLikes turns "Use as liked songs" on or off for an imported playlist.
// On: its songs become likes once, in the playlist's order, after the existing
// likes; the playlist leaves the playlist lists. Off: the playlist shows again,
// the likes stay and count as liked by hand.
func (s *Service) SetAsLikes(ctx context.Context, userID, id string, on bool) error {
	p, err := s.Playlist(ctx, userID, id)
	if err != nil {
		return err
	}
	if p.Source == "manual" {
		return errNotImported
	}
	return db.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE playlists SET as_likes = $2, updated_at = now() WHERE id = $1`, id, on); err != nil {
			return err
		}
		if on {
			_, err := tx.Exec(ctx, `INSERT INTO likes (user_id, track_id, origin, created_at, rank)
				SELECT $2, x.track_id, 'source', x.added_at,
					coalesce((SELECT max(l.rank) FROM likes l WHERE l.user_id = $2), 0) + row_number() OVER (ORDER BY x.ord, x.position)
				FROM (SELECT DISTINCT ON (e.track_id) e.track_id, i.added_at, coalesce(i.custom_rank, i.position) AS ord, i.position
					FROM playlist_items i JOIN external_items e ON e.id = i.external_item_id
					WHERE i.playlist_id = $1 AND e.track_id IS NOT NULL
						AND NOT EXISTS (SELECT 1 FROM like_removals r WHERE r.user_id = $2 AND r.external_item_id = e.id)
					ORDER BY e.track_id, coalesce(i.custom_rank, i.position)) x
				ON CONFLICT (user_id, track_id) DO NOTHING`, id, userID)
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE likes l SET origin = 'user' WHERE l.user_id = $1 AND l.origin = 'source'
			AND NOT `+otherFeedHas("l.track_id"), userID, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM source_members WHERE playlist_id = $1`, id)
		return err
	})
}

// SyncLikeMembers stores the full song list of a feeding playlist (before the
// limit) and removes the likes of songs that are gone at the source. Called by
// the sync before the limit is applied; does nothing for other playlists.
func (s *Service) SyncLikeMembers(ctx context.Context, playlistID string, all []SourceItem) error {
	return db.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var owner string
		var asLikes bool
		if err := tx.QueryRow(ctx, `SELECT owner_id, as_likes FROM playlists WHERE id = $1 FOR UPDATE`, playlistID).
			Scan(&owner, &asLikes); err != nil {
			return db.NotFound(err)
		}
		if !asLikes {
			return nil
		}
		var known bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM source_members WHERE playlist_id = $1)`, playlistID).Scan(&known); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TEMP TABLE new_members (source text, external_id text) ON COMMIT DROP`); err != nil {
			return err
		}
		rows := make([][]any, len(all))
		for i, it := range all {
			rows[i] = []any{it.Source, it.ExternalID}
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"new_members"}, []string{"source", "external_id"}, pgx.CopyFromRows(rows)); err != nil {
			return err
		}
		// the first sync only learns the list; an empty list is more likely a
		// source error than "everything unliked", so it removes nothing
		if known && len(all) > 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM likes l USING source_members m, external_items e
				WHERE m.playlist_id = $2 AND e.source = m.source AND e.external_id = m.external_id AND e.track_id = l.track_id
					AND l.user_id = $1 AND l.origin = 'source'
					AND NOT EXISTS (SELECT 1 FROM new_members n WHERE n.source = m.source AND n.external_id = m.external_id)
					AND NOT EXISTS (SELECT 1 FROM new_members n JOIN external_items ne ON ne.source = n.source AND ne.external_id = n.external_id
						WHERE ne.track_id = l.track_id)
					AND NOT `+otherFeedHas("l.track_id"), owner, playlistID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM source_members WHERE playlist_id = $1`, playlistID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO source_members (playlist_id, source, external_id)
			SELECT DISTINCT $1, source, external_id FROM new_members`, playlistID)
		return err
	})
}

// LikeSources lists the playlists that feed the liked songs of a user.
func (s *Service) LikeSources(ctx context.Context, userID string) ([]Playlist, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+playlistCols+` FROM playlists p WHERE p.owner_id = $1 AND p.as_likes
		ORDER BY p.created_at, p.id`, userID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Playlist, error) { return scanPlaylist(r) })
	if list == nil {
		list = []Playlist{}
	}
	return list, err
}

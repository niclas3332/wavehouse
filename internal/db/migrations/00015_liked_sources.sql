-- +goose Up
-- Liked songs fed by imported playlists ("Use as liked songs").
-- likes.origin: 'user' = liked by hand, 'source' = added by a playlist that feeds the likes.
ALTER TABLE likes ADD COLUMN origin text NOT NULL DEFAULT 'user' CHECK (origin IN ('user', 'source'));
ALTER TABLE playlists ADD COLUMN as_likes boolean NOT NULL DEFAULT false;

-- Songs the user removed from their liked songs while a source fed them: never added again.
CREATE TABLE like_removals (
    user_id          text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    external_item_id bigint NOT NULL REFERENCES external_items (id) ON DELETE CASCADE,
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, external_item_id)
);

-- Full song list of a playlist that feeds the likes, before the "only the newest N" limit,
-- so a sync can tell songs removed at the source from songs that only fell out of the limit.
CREATE TABLE source_members (
    playlist_id text NOT NULL REFERENCES playlists (id) ON DELETE CASCADE,
    source      text NOT NULL,
    external_id text NOT NULL,
    PRIMARY KEY (playlist_id, source, external_id)
);

-- One-time move: the imported "Liked Songs" of YourSpotify-MCP / Spotify become the liked songs.
UPDATE playlists SET as_likes = true WHERE source IN ('yourspotify', 'spotify') AND source_ref = 'liked';

INSERT INTO likes (user_id, track_id, origin, created_at, rank)
SELECT p.owner_id, e.track_id, 'source', i.added_at,
       coalesce((SELECT max(l.rank) FROM likes l WHERE l.user_id = p.owner_id), 0)
         + row_number() OVER (PARTITION BY p.owner_id ORDER BY coalesce(i.custom_rank, i.position), i.position)
FROM playlists p
JOIN playlist_items i ON i.playlist_id = p.id
JOIN external_items e ON e.id = i.external_item_id
WHERE p.as_likes AND e.track_id IS NOT NULL
ON CONFLICT (user_id, track_id) DO NOTHING;

-- +goose Down
UPDATE playlists SET as_likes = false;
DELETE FROM likes WHERE origin = 'source';
DROP TABLE source_members;
DROP TABLE like_removals;
ALTER TABLE playlists DROP COLUMN as_likes;
ALTER TABLE likes DROP COLUMN origin;

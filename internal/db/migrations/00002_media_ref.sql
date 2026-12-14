-- +goose Up
-- Songs are identified by a media ref "<service>:<id>" (youtube:dQw4w9WgXcQ,
-- soundcloud:1200564529, bandcamp:artist.bandcamp.com/track/name) instead of a YouTube id.

ALTER TABLE tracks ADD COLUMN media_ref text UNIQUE;
UPDATE tracks SET media_ref = 'youtube:' || youtube_id WHERE youtube_id IS NOT NULL;
ALTER TABLE tracks DROP COLUMN youtube_id;
ALTER TABLE tracks DROP CONSTRAINT tracks_source_check;
ALTER TABLE tracks ADD CONSTRAINT tracks_source_check CHECK (source IN ('youtube', 'soundcloud', 'bandcamp', 'upload'));

ALTER TABLE external_items ADD COLUMN media_ref text;
UPDATE external_items SET media_ref = 'youtube:' || youtube_id WHERE youtube_id IS NOT NULL;
UPDATE external_items SET candidates = coalesce((
    SELECT jsonb_agg((c - 'youtubeId') || jsonb_build_object(
        'ref', 'youtube:' || (c ->> 'youtubeId'),
        'url', 'https://music.youtube.com/watch?v=' || (c ->> 'youtubeId')))
    FROM jsonb_array_elements(candidates) c), '[]'::jsonb)
WHERE jsonb_array_length(candidates) > 0;
DROP INDEX external_items_youtube;
ALTER TABLE external_items DROP COLUMN youtube_id;
CREATE INDEX external_items_media ON external_items (media_ref);
-- single songs added from a search or a link: source = service, external_id = id at the service
ALTER TABLE external_items DROP CONSTRAINT external_items_source_check;
ALTER TABLE external_items ADD CONSTRAINT external_items_source_check
    CHECK (source IN ('spotify', 'youtube', 'soundcloud', 'bandcamp'));

-- +goose Down
ALTER TABLE external_items DROP CONSTRAINT external_items_source_check;
ALTER TABLE external_items ADD CONSTRAINT external_items_source_check CHECK (source IN ('spotify', 'youtube'));
ALTER TABLE external_items ADD COLUMN youtube_id text;
UPDATE external_items SET youtube_id = substr(media_ref, 9) WHERE media_ref LIKE 'youtube:%';
DROP INDEX external_items_media;
ALTER TABLE external_items DROP COLUMN media_ref;
CREATE INDEX external_items_youtube ON external_items (youtube_id);

ALTER TABLE tracks ADD COLUMN youtube_id text UNIQUE;
UPDATE tracks SET youtube_id = substr(media_ref, 9) WHERE media_ref LIKE 'youtube:%';
ALTER TABLE tracks DROP COLUMN media_ref;
ALTER TABLE tracks DROP CONSTRAINT tracks_source_check;
ALTER TABLE tracks ADD CONSTRAINT tracks_source_check CHECK (source IN ('youtube', 'upload'));

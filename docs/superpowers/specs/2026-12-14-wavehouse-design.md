# wavehouse – design (2026-12-14)

## Why
Own the audio of the playlists one listens to, self-hosted on Unraid, played in a streaming-style web app (PWA,
offline). Spotify only gives metadata (DRM); the audio comes from YouTube Music via yt-dlp. Without Spotify Premium
no new Spotify app can be created, so the playlists come from a yourspotify-mcp server (`music.niclas.xyz`) via a
new read-only API with API keys. The direct Spotify login stays as an option for other users.

## Decisions
- Shared library for all users; playlists, likes and source connections per user. Files stored once.
- M4A/AAC 256 kbit/s after trimming silence at start and end (`silencedetect`, 100 ms kept, never more than half).
- Imported playlists (YouTube, YourSpotify, Spotify) are synced periodically (default 6 h) and on demand.
- Users are created by the admin; first admin from `ADMIN_USERNAME`/`ADMIN_PASSWORD`.
- `cookies.txt`: server-wide plus optional per user (user file wins), stored encrypted.
- No safe match → review list with the top 5 candidates, new search, or a pasted link.
- Matching: ISRC search first, then "artist title" on YouTube Music (`#songs`, full extraction for durations),
  fallback `ytsearch`. Duration within tolerance is required (default ±5 %, min. ±3 s); score = duration 30 +
  title 40 + artists 25 + YT Music bonus 5 − 50 per unwanted version word (live, remix, …) not in the original.
- Public at `media.niclas.xyz`, local `media.local.niclas.xyz`; media files on their own Unraid share.

## Approaches considered
1. **One Go container + Postgres + River job queue (chosen):** one image, retries and periodic jobs in Postgres,
   no Redis, fits the Unraid conventions (shared `pgvector-18`).
2. Separate worker container with Redis queue: more parts to run, no benefit at this size.
3. Use an existing server (Navidrome/Jellyfin) with a download sidecar: no review list, no playlist sync from
   YourSpotify, two UIs.

## Architecture
React PWA ⇄ REST `/api/v1` + SSE ⇄ Go (stdlib mux) ⇄ Postgres (app tables + River). Workers: sync playlist,
sync all (every 15 min, checks due playlists and source versions), match, download (yt-dlp → probe → silence →
encode with tags and cover → insert track → link items), upload. Files: `MEDIA_DIR/<2>/<id>.m4a`,
`DATA_DIR/covers/<2>/<id>.jpg`. yt-dlp is copied from the image to `DATA_DIR/bin` and updated there.

## Offline (PWA)
`vite-plugin-pwa` with injectManifest. Downloads go to Cache Storage `wh-audio` (full 200 responses), metadata to
IndexedDB. The service worker answers stream requests from that cache with range support; library JSON is
network-first with a fallback cache.

## Not included (yet)
Drag-and-drop reordering in the UI (API exists), per-user listening history, transcoding to other formats.

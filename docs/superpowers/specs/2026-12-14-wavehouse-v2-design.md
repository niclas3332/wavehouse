# wavehouse v2: rate limits, playlists, SoundCloud, lyrics, stats

Date: 2026-12-14. Builds on `2026-12-14-wavehouse-design.md`.

## Why

Niclas listens a lot to phonk and small artists that are often missing on YouTube Music, mostly from the newest
part of large playlists (750 liked songs, of which he hears the newest ~100). The first real test run hit a
YouTube rate limit after ~80 downloads, and every job then failed on its own. wavehouse needs to survive that,
offer SoundCloud as a second source, and feel more like Spotify (sorting, search in playlists, lyrics, stats).

## Decisions by Niclas

- Rate limit: when YouTube limits, **all** YouTube work pauses at once (no job runs into an error one by one).
  Settings for it are editable in the admin page.
- Playlists: sort like Spotify (custom order, title, artist, album, date added, length), search inside a
  playlist, and an import limit ("only the newest N songs").
- SoundCloud: search + add, matcher fallback, SoundCloud cookies. **No** import of SoundCloud playlists/likes.
- Songs are identified by a media ref (`youtube:…`, `soundcloud:…`, `bandcamp:…`), not by the YouTube id
  (approved, because more services will follow).
- Bandcamp as third service; artist pages (search an artist, open the page, see the songs).
- SoundCloud has no ISRC (checked: yt-dlp data has none) → matching by title, artist, length.
- Lyrics: LRCLIB (lrclib.net) first, YouTube captions as fallback. Synced lyrics shown line by line.
- Stats: each user sees their own; the admin sees server totals, not each user's history.
- Admin gets storage stats.

## Phases (each one works on its own; commit per phase, **one push at the end** to save CI minutes; I show
Niclas the result of each phase)

### 1. Rate-limit protection

- New table `source_pauses (source text PK, until timestamptz, reason text)`.
- yt-dlp errors are classified: "rate-limited", HTTP 429, "Sign in to confirm you're not a bot" → rate limit.
  On a rate limit the job sets `until = now() + pause` for its source (`youtube` or `soundcloud`) and
  **snoozes itself** (`river.JobSnooze`, no attempt is used up).
- Every job that needs a source (sync of a YouTube playlist, match fallback via yt-dlp, download) checks the
  pause first and snoozes until it ends. Items keep their status; the UI shows a banner on Downloads and Home:
  "YouTube paused until 22:40 (rate limit)" with an admin button "Resume now".
- Throttling: a per-source limiter in the process: at most `parallel` downloads at once and a random wait of
  `min..max` seconds between two downloads of the same source. yt-dlp also gets `--sleep-requests 1`.
- Admin settings (new columns in `app_settings`): parallel downloads (default 1), wait between downloads
  (default 5–15 s), pause after a rate limit (default 60 min).
- The direct YouTube Music search (one request per search) is not throttled.

### 2. Playlists: sort, search, import limit

- Sort menu in every playlist, like Spotify: custom order (source order), title, artist, album, date added,
  length; ascending/descending. Remembered per playlist in the browser (localStorage).
- Search field in the playlist header: filters title/artist/album in the loaded list (client side).
  Playing from a sorted/filtered view plays that order.
- Import limit: `playlists.item_limit int NULL`. Choosable at import (all, newest 50/100/250, own number) and
  later in "Edit playlist". Sync keeps only the newest N: YourSpotify/Spotify by `added_at`, YouTube by
  position (the last N). Songs that drop out are removed from the playlist, not from the library.

### 3. SoundCloud

- **New abstraction (needs approval):** a song's audio source is a *media ref* `youtube:<id>` or
  `soundcloud:<id>` instead of only a YouTube id. Migration: `tracks.media_ref` (unique) filled from
  `youtube_id`, same for `external_items` and candidates; `youtube_id` columns are removed afterwards.
  In Go a small `provider` package maps a ref to a URL and offers Search/Info/Download for YouTube and
  SoundCloud (both through yt-dlp; YouTube search through `ytmusic`). Later services (Bandcamp, Audiomack)
  only add a provider.
- Search page: a switch "YouTube Music · SoundCloud · Both". Songs from both appear in one list with a source
  badge; albums stay YouTube Music only.
- Matcher: YouTube Music first (ISRC, then text). Without a safe match it searches SoundCloud and ranks those
  results with the same scoring. The review list shows candidates of both with a badge.
- Cookies: the existing cookies.txt (global and per user) is used for both; the help text says to export
  youtube.com **and** soundcloud.com cookies into the same file (Go+ gives AAC 256 kbit/s instead of 160).
- Audio is processed like YouTube audio (silence trim, AAC 256k, tags, cover, genre tag from SoundCloud).

### 4. Lyrics

- Table `lyrics (track_id PK, synced bool, body text, source text, fetched_at)`; `body` is LRC when synced.
- After every new track (and once as a background job for existing tracks): LRCLIB `GET /api/get` with
  artist, title, album, duration; if nothing, `/api/search`; if still nothing, YouTube subtitles of the video
  (`--write-subs`, no auto-captions, converted from VTT to LRC). "Instrumental" is stored as such.
  User-Agent: `wavehouse (self-hosted)`. Requests are throttled (1/s).
- Player: lyrics button in the player bar and the full-screen player. Synced: current line highlighted,
  auto-scroll, click on a line seeks. Plain: scrollable text. Admins can edit or reload lyrics of a track.

### 5. Storage stats and analytics

- Storage (admin page): disk size and free space of the media folder (statfs), size and count per source
  (YouTube, SoundCloud, upload), covers and temp folder, largest songs, songs in no playlist and not liked,
  growth per month.
- Plays: table `plays (id, user_id, track_id, started_at, ms_played, completed, context)`. The player reports a
  play after 30 s or at the end (Spotify's rule) and the final listened time on skip. Offline plays are kept in
  IndexedDB and sent later.
- "Your stats" page per user: range (4 weeks, 6 months, all time), top songs, top artists, listening time per
  day, most skipped. Library gets a "most played" sort.
- Admin: plays per day, top songs on the server, active users, total listening time. No per-user history.
- Charts are plain SVG/HTML (no chart library).

### 6. Bandcamp (added by Niclas)

- Bandcamp has no public API since 2013. `jfonsecadev/bandcamp-api` (last change 2023) only offers
  album-of-the-day/genre/weekly lists, no search, so it is not used.
- Search: the endpoint the bandcamp.com search box uses (`POST /api/bcsearch_public_api/1/autocomplete_elastic`,
  filter t = tracks, a = albums, b = artists; checked: ~0.5 s, 50 results with ids, artist, album, cover,
  URL; no length). Unofficial like the YouTube Music search: on errors the search shows a message.
- Length and details: the endpoint of the Bandcamp app, `GET /api/mobile/25/tralbum_details?band_id=…&
  tralbum_type=t|a&tralbum_id=…` (checked: 0.24 s; tracks with exact `duration`, tags, album, release date,
  stream URL). For albums it returns all tracks. Search results are enriched in parallel (top 20).
  The track page has the same data (`"duration":"P00H03M12S"`, `data-tralbum`) as a fallback.
- Audio through yt-dlp (free streams are MP3 128 kbit/s).
- Provider `bandcamp:<host>/track/<name>`; search page switch gets "Bandcamp"; matcher tries Bandcamp after
  SoundCloud; albums from Bandcamp can be added as a whole (once, not synced).

### 7. Artist pages (added by Niclas)

- Search page gets an "Artists" tab (YouTube Music artists, Bandcamp artists; SoundCloud users by search
  through yt-dlp is not offered by yt-dlp, so SoundCloud artists open from a song's artist link).
- Artist page `/artist/:provider/:id`: picture, name, songs (top songs on YouTube Music, all tracks on
  SoundCloud/Bandcamp), albums/singles; every song and album can be added like in the search. Songs already in
  the library show "In your library" and play.
- YouTube Music: browse API of the artist (one request); SoundCloud: `soundcloud.com/<user>/tracks` through
  yt-dlp (flat); Bandcamp: `<artist>.bandcamp.com/music` through yt-dlp.

## Other services (later)

yt-dlp also supports Audiomack, Audius, Jamendo, HearThis.at and Mixcloud (DJ mixes) by link. Spotify, Deezer,
Tidal, Apple Music are DRM protected and not possible. With the provider package each is one more provider.

## Non-goals

- No SoundCloud playlist/likes import (not chosen).
- No public sharing of stats between users.
- No lossless quality: sources deliver lossy audio; files stay AAC 256k.

## Left to the builder

Exact UI layout of the stats page and the lyrics panel (follow the existing design tokens), error texts,
backfill speed for lyrics, the exact regexes for rate-limit detection.

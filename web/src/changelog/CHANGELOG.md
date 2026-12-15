# Release notes

Newest version first. Each release also has a page on [GitHub](https://github.com/niclas3332/wavehouse/releases).

## v1.0.0 · 2026-12-15

### First release

- Music library in the style of a streaming app, in the browser or as an installed app on the phone, with offline playlists and songs.
- Sources: YouTube and YouTube Music playlists, the playlists and liked songs of a [YourSpotify-MCP](https://github.com/niclas3332/yourspotify-mcp) server, a direct Spotify login, single songs from the search and your own files.
- Search at YouTube Music, SoundCloud and Bandcamp with preview before the download.
- Matching of Spotify songs by ISRC, title, artist and length; unsure matches wait in **Downloads → Review**.
- Silence at the start and end is removed; songs are stored as AAC 256 kbit/s with tags and cover.
- One player per account for all devices, AirPlay on Safari, lyrics, BPM and listening statistics.

### Downloads

- Downloads load the best audio stream of a service, on YouTube Opus instead of AAC.
- A song that a service refuses alone, e.g. because of an age check, is taken from the next candidate or another service. Other downloads of the service keep running.
- Failed songs can get another source: candidates, a new search or a link.

### Installation

- [`compose.yaml`](https://github.com/niclas3332/wavehouse/blob/main/compose.yaml): app and PostgreSQL with one `docker compose up -d`.
- Unraid template in [`deploy/unraid`](https://github.com/niclas3332/wavehouse/blob/main/deploy/unraid/wavehouse.xml).
- Optional telemetry: `TELEMETRY=true` sends an anonymous usage ping once a day ([details](https://github.com/niclas3332/wavehouse/blob/main/docs/telemetry.md)).

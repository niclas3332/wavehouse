# wavehouse

**English** · [Deutsch](README.de.md)

A self-hosted music library in the style of a streaming app. wavehouse downloads the audio of your playlists from
YouTube Music, removes silence at the start and end, stores the songs as M4A on your server and plays them in the
browser or as an installed app (PWA) – also offline.

| Feature | |
|---|---|
| YouTube & YouTube Music | Import playlists (kept in sync) or single videos with yt-dlp, optional `cookies.txt` (server-wide and per user) |
| YourSpotify | Use the playlists and liked songs of a [yourspotify-mcp](https://github.com/niclas3332/yourspotify-mcp) server via API key – no Spotify Premium needed |
| Spotify | Optional direct login (needs your own Spotify developer app) |
| Matching | Spotify metadata → YouTube Music search by ISRC, title and artist; the length must be within a tolerance (default ±5 %, min. ±3 s). Unsure matches go to a review list with the top 5 candidates |
| Audio | Silence detection and trimming, AAC 256 kbit/s, tags and square cover |
| Upload | Your own MP3, FLAC, WAV, … files |
| Library | Shared by all users; playlists, likes and sources per user |
| Player | Queue, shuffle, repeat, lock screen controls (Media Session) |
| Offline | Download playlists or songs to the device (PWA, Cache Storage, seeking works offline) |
| Languages | English, German |

## Run

wavehouse is one container (Go server with the web UI, ffmpeg, Deno, yt-dlp) plus PostgreSQL.

```sh
cp .env.example .env     # fill in APP_SECRET, ADMIN_PASSWORD, BASE_URL, DATABASE_URL
docker compose -f docker-compose.example.yml up -d
```

Open `http://localhost:8080` and sign in with `ADMIN_USERNAME` / `ADMIN_PASSWORD`. The admin creates further users
under **Admin**.

### Settings (environment)

| Variable | Default | Meaning |
|---|---|---|
| `DATABASE_URL` | – | PostgreSQL connection (required) |
| `APP_SECRET` | – | ≥ 32 characters, encrypts stored keys and cookies (required, keep it) |
| `BASE_URL` | – | Public address, e.g. `https://music.example.com` (https enables secure cookies) |
| `ADMIN_USERNAME`, `ADMIN_PASSWORD` | – | First admin, created when no user exists |
| `DATA_DIR` | `/app/data` | Covers, yt-dlp binary, temporary files |
| `MEDIA_DIR` | `/app/media` | Audio files (put it on a disk with space) |
| `DOWNLOAD_WORKERS` | `4` | Upper limit for parallel downloads per service (the admin page sets the actual value, default 1) |
| `MAX_UPLOAD_MB` | `500` | Maximum size per uploaded file |
| `YTDLP_AUTO_UPDATE` | `true` | Update yt-dlp at every start |
| `METRICS_TOKEN` | – | Enables `/metrics` (Prometheus) with `Authorization: Bearer <token>` |
| `SPOTIFY_CLIENT_ID`, `SPOTIFY_CLIENT_SECRET` | – | Direct Spotify source, redirect URI `BASE_URL/api/v1/sources/spotify/callback` |

The container runs as user `99:100` (Unraid `nobody:users`); `/app/data` and `/app/media` must be writable for it.

### YourSpotify as source

1. In YourSpotify: **Settings → API keys → Create**. Copy the key (`ysk_…`).
2. In wavehouse: **Import → YourSpotify**, enter the address of your YourSpotify server and the key.
3. Choose playlists and import them. wavehouse checks them every 6 hours (Admin → sync interval) and
   loads new songs. **Sync now** on a playlist first asks YourSpotify for a fresh backup.

YourSpotify can only read your own and shared playlists plus your liked songs.

### cookies.txt

YouTube sometimes blocks downloads ("Sign in to confirm you're not a bot", HTTP 403). A `cookies.txt` of a
YouTube account helps: export it with a browser extension in Netscape format and store it under **Admin**
(server-wide) or **Settings** (only for you). Use a separate account if possible.

## Develop

Requirements: Go 1.26, Node 22, PostgreSQL, ffmpeg, yt-dlp and Deno.

```sh
make dev   # backend on :8080 with .env
make web   # web UI with hot reload on :5173 (proxies /api to :8080)
make test  # go vet, go test, tsc, vitest
make image # amd64 Docker image
```

The Go server embeds `web/dist`; the Docker build creates it.

## Legal

wavehouse is a tool for your own, private music library. Respect the terms of the services you use and the
copyright of the music. The project is not affiliated with Spotify, YouTube or Google.

## License

[MIT](LICENSE)

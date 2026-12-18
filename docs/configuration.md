[Deutsch](configuration.de.md) | **English**

# Configuration

All settings are environment variables. Matching, downloads and sync intervals are set by the admin in the app under **Admin**.

| Variable | Default | Meaning |
|---|---|---|
| `DATABASE_URL` | – | PostgreSQL connection (required; set by `compose.yaml`) |
| `APP_SECRET` | – | At least 32 characters; encrypts stored `cookies.txt` files and source keys (required, keep it) |
| `BASE_URL` | – | Address you open the app with, e.g. `https://music.example.com` (https turns on secure cookies) |
| `ADMIN_USERNAME`, `ADMIN_PASSWORD` | – | First admin, created when no user exists |
| `DATA_DIR` | `/app/data` | Covers, playlist pictures, yt-dlp, caches, temporary files |
| `MEDIA_DIR` | `/app/media` | Audio files |
| `DOWNLOAD_WORKERS` | `4` | Most parallel downloads per service the admin page can set |
| `YOUTUBE_REGION` | – | Country code like `DK`: the search gets the YouTube Music results of this country instead of the country of the server's IP address. Downloads use the country set in the account of the `cookies.txt` |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. Every minute each AirPlay speaker logs an info line with packets, packet loss, buffer and Wi-Fi signal; problems (lost packets, gaps, an empty buffer, a clock out of sync) are warnings, also in the admin error log. `debug` adds every session step and a report every 10 s |
| `MAX_UPLOAD_MB` | `500` | Maximum size per uploaded file |
| `YTDLP_AUTO_UPDATE` | `true` | Update yt-dlp at every start |
| `METRICS_TOKEN` | – | Turns on `/metrics` for Prometheus with `Authorization: Bearer <token>` |
| `SPOTIFY_CLIENT_ID`, `SPOTIFY_CLIENT_SECRET` | – | Direct Spotify source, see [Sources](sources.md#spotify) |
| `TELEMETRY` | off | `true` sends an anonymous usage ping once a day, see [Telemetry](telemetry.md) |
| `CAST_DEVICES` | `true` | Play on AirPlay 2 speakers and Chromecasts in the home network, see [Speakers](installation.md#speakers) |
| `CAST_BASE_URL` | `http://<LAN IP>:<port>` | Address Chromecasts fetch the songs from |
| `TZ` | – | Time zone of the container |
| `HTTP_ADDR` | `:8080` | Address the server listens on |

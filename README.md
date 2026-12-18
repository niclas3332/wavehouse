[Deutsch](README.de.md) | **English**

# wavehouse

**Your own music streaming app: the songs of your playlists as files on your server, played in the browser or as an app on your phone, also offline.**

wavehouse downloads the songs of your playlists from YouTube Music, SoundCloud and Bandcamp, removes silence at the start and end and stores them as M4A. Playlists come from YouTube, from your Spotify account via [YourSpotify-MCP](https://github.com/niclas3332/yourspotify-mcp) or a direct Spotify login, or you search and add songs yourself.

## Screenshots

<img src="docs/screenshots/desktop-home.png" alt="Home">

<table>
<tr>
<td width="50%"><img src="docs/screenshots/desktop-playlist.png" alt="Playlist"><br><sub>Playlist</sub></td>
<td width="50%"><img src="docs/screenshots/desktop-player.png" alt="Player"><br><sub>Player</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/screenshots/desktop-search.png" alt="Search"><br><sub>Search</sub></td>
<td width="50%"><img src="docs/screenshots/desktop-library.png" alt="Library"><br><sub>Library</sub></td>
</tr>
</table>

### On mobile

<table>
<tr>
<td width="25%"><img src="docs/screenshots/mobile-home.png" alt="Home"><br><sub>Home</sub></td>
<td width="25%"><img src="docs/screenshots/mobile-playlist.png" alt="Playlist"><br><sub>Playlist</sub></td>
<td width="25%"><img src="docs/screenshots/mobile-search.png" alt="Search"><br><sub>Search</sub></td>
<td width="25%"><img src="docs/screenshots/mobile-player.png" alt="Player"><br><sub>Player</sub></td>
</tr>
</table>

## Features

- **Sources:** YouTube and YouTube Music playlists (kept in sync), the playlists and liked songs of a [YourSpotify-MCP](https://github.com/niclas3332/yourspotify-mcp) server (no Spotify Premium needed), a direct Spotify login, single songs from the search, your own files.
- **Search** at YouTube Music, SoundCloud and Bandcamp, with preview before the download.
- **Matching** of Spotify songs by ISRC, title, artist and length; unsure matches wait in a review list.
- **Audio:** best stream of the service, silence trimmed, AAC 256 kbit/s, tags and cover, BPM.
- **Player:** one player per account for all devices, queue, lock screen controls, AirPlay, lyrics.
- **Speakers:** the server plays on AirPlay 2 speakers (HomePod, stereo pairs, Apple TV) and Chromecasts in the home network, several AirPlay speakers in sync, each with its own volume.
- **Offline:** playlists and songs on the device (installable web app).
- Several users with a shared library; English and German.

## Quick start

```sh
curl -O https://raw.githubusercontent.com/niclas3332/wavehouse/main/compose.yaml
curl -o .env https://raw.githubusercontent.com/niclas3332/wavehouse/main/.env.example
# fill in APP_SECRET, POSTGRES_PASSWORD, BASE_URL and ADMIN_PASSWORD in .env
docker compose up -d
```

Open `BASE_URL` and log in with `ADMIN_USERNAME` / `ADMIN_PASSWORD`. On Unraid install it from **Apps** or use the [template](https://github.com/niclas3332/unraid-templates/blob/main/templates/wavehouse.xml).

## Documentation

- [Installation](docs/installation.md): Docker Compose, Unraid, updates
- [Configuration](docs/configuration.md): all settings
- [Sources](docs/sources.md): YourSpotify-MCP, Spotify, YouTube and `cookies.txt`
- [Telemetry](docs/telemetry.md): what the optional usage ping sends
- [Development](docs/development.md): build and test

## Support

If you like wavehouse, you can support the project on [GitHub Sponsors](https://github.com/sponsors/niclas3332) or via [PayPal](https://www.paypal.com/paypalme/niclas3332).

## Legal

wavehouse is a tool for your own, private music library. Respect the terms of the services you use and the copyright of the music. The project is not affiliated with Spotify, YouTube, SoundCloud, Bandcamp or Google.

## License

[GPL-3.0](LICENSE). The AirPlay 2 sender in `internal/airplay` is ported from
[saundo](https://github.com/4202217/saundo) (GPL-3.0); see [NOTICE](NOTICE).

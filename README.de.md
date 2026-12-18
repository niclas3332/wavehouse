**Deutsch** | [English](README.md)

# wavehouse

**Deine eigene Musik-Streaming-App: die Songs deiner Playlists als Dateien auf deinem Server, abgespielt im Browser oder als App auf dem Handy, auch offline.**

wavehouse lädt die Songs deiner Playlists von YouTube Music, SoundCloud und Bandcamp, entfernt Stille am Anfang und Ende und speichert sie als M4A. Playlists kommen von YouTube, von deinem Spotify-Konto über [YourSpotify-MCP](https://github.com/niclas3332/yourspotify-mcp) oder einen direkten Spotify-Login, oder du suchst und fügst Songs selbst hinzu.

## Screenshots

<img src="docs/screenshots/desktop-home.png" alt="Startseite">

<table>
<tr>
<td width="50%"><img src="docs/screenshots/desktop-playlist.png" alt="Playlist"><br><sub>Playlist</sub></td>
<td width="50%"><img src="docs/screenshots/desktop-player.png" alt="Player"><br><sub>Player</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/screenshots/desktop-search.png" alt="Suche"><br><sub>Suche</sub></td>
<td width="50%"><img src="docs/screenshots/desktop-library.png" alt="Bibliothek"><br><sub>Bibliothek</sub></td>
</tr>
</table>

### Mobil

<table>
<tr>
<td width="25%"><img src="docs/screenshots/mobile-home.png" alt="Startseite"><br><sub>Startseite</sub></td>
<td width="25%"><img src="docs/screenshots/mobile-playlist.png" alt="Playlist"><br><sub>Playlist</sub></td>
<td width="25%"><img src="docs/screenshots/mobile-search.png" alt="Suche"><br><sub>Suche</sub></td>
<td width="25%"><img src="docs/screenshots/mobile-player.png" alt="Player"><br><sub>Player</sub></td>
</tr>
</table>

## Funktionen

- **Quellen:** Playlists von YouTube und YouTube Music (mit Abgleich), die Playlists und Lieblingssongs eines [YourSpotify-MCP](https://github.com/niclas3332/yourspotify-mcp)-Servers (ohne Spotify Premium), ein direkter Spotify-Login, einzelne Songs aus der Suche, eigene Dateien.
- **Suche** bei YouTube Music, SoundCloud und Bandcamp, mit Vorschau vor dem Download.
- **Zuordnung** von Spotify-Songs über ISRC, Titel, Künstler und Länge; unsichere Treffer warten in einer Prüfliste.
- **Audio:** bester Stream des Dienstes, Stille entfernt, AAC 256 kbit/s, Tags und Cover, BPM.
- **Player:** ein Player pro Konto für alle Geräte, Warteschlange, Steuerung auf dem Sperrbildschirm, AirPlay, Songtexte.
- **Lautsprecher:** der Server spielt auf AirPlay-2-Lautsprechern (HomePod, Stereopaare, Apple TV) und Chromecasts im Heimnetz, mehrere AirPlay-Lautsprecher synchron, jeder mit eigener Lautstärke.
- **Offline:** Playlists und Songs auf dem Gerät (installierbare Web-App).
- Mehrere Benutzer mit gemeinsamer Bibliothek; Englisch und Deutsch.

## Schnellstart

```sh
curl -O https://raw.githubusercontent.com/niclas3332/wavehouse/main/compose.yaml
curl -o .env https://raw.githubusercontent.com/niclas3332/wavehouse/main/.env.example
# in .env APP_SECRET, POSTGRES_PASSWORD, BASE_URL und ADMIN_PASSWORD eintragen
docker compose up -d
```

`BASE_URL` öffnen und mit `ADMIN_USERNAME` / `ADMIN_PASSWORD` anmelden. Auf Unraid über **Apps** installieren oder die [Vorlage](https://github.com/niclas3332/unraid-templates/blob/main/templates/wavehouse.xml) nutzen.

## Dokumentation

- [Installation](docs/installation.de.md): Docker Compose, Unraid, Updates
- [Einstellungen](docs/configuration.de.md): alle Einstellungen
- [Quellen](docs/sources.de.md): YourSpotify-MCP, Spotify, YouTube und `cookies.txt`
- [Telemetrie](docs/telemetry.de.md): was der optionale Nutzungs-Ping sendet
- [Entwickeln](docs/development.de.md): bauen und testen

## Unterstützen

Wenn dir wavehouse gefällt, kannst du das Projekt über [GitHub Sponsors](https://github.com/sponsors/niclas3332) oder per [PayPal](https://www.paypal.com/paypalme/niclas3332) unterstützen.

## Rechtliches

wavehouse ist ein Werkzeug für deine eigene, private Musiksammlung. Beachte die Nutzungsbedingungen der Dienste und das Urheberrecht an der Musik. Das Projekt steht in keiner Verbindung zu Spotify, YouTube, SoundCloud, Bandcamp oder Google.

## Lizenz

[GPL-3.0](LICENSE). Der AirPlay-2-Sender in `internal/airplay` stammt aus
[saundo](https://github.com/4202217/saundo) (GPL-3.0); siehe [NOTICE](NOTICE).

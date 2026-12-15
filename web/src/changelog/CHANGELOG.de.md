# Versionshinweise

Neueste Version zuerst. Jede Version hat auch eine Seite auf [GitHub](https://github.com/niclas3332/wavehouse/releases).

## v1.0.0 · 2026-12-15

### Erste Version

- Musikbibliothek im Stil einer Streaming-App, im Browser oder als installierte App auf dem Handy, mit Playlists und Songs für offline.
- Quellen: Playlists von YouTube und YouTube Music, die Playlists und Lieblingssongs eines [YourSpotify-MCP](https://github.com/niclas3332/yourspotify-mcp)-Servers, ein direkter Spotify-Login, einzelne Songs aus der Suche und eigene Dateien.
- Suche bei YouTube Music, SoundCloud und Bandcamp mit Vorschau vor dem Download.
- Zuordnung von Spotify-Songs über ISRC, Titel, Künstler und Länge; unsichere Treffer warten unter **Downloads → Prüfen**.
- Stille am Anfang und Ende wird entfernt; Songs werden als AAC 256 kbit/s mit Tags und Cover gespeichert.
- Ein Player pro Konto für alle Geräte, AirPlay in Safari, Songtexte, BPM und Hörstatistiken.

### Downloads

- Downloads laden den besten Audiostream eines Dienstes, bei YouTube Opus statt AAC.
- Ein Song, den ein Dienst als einzigen verweigert, z. B. wegen einer Altersprüfung, kommt vom nächsten Treffer oder einem anderen Dienst. Die anderen Downloads des Dienstes laufen weiter.
- Fehlgeschlagene Songs bekommen eine andere Quelle: Treffer, eine neue Suche oder einen Link.

### Installation

- [`compose.yaml`](https://github.com/niclas3332/wavehouse/blob/main/compose.yaml): App und PostgreSQL mit einem `docker compose up -d`.
- Unraid-Vorlage in [`deploy/unraid`](https://github.com/niclas3332/wavehouse/blob/main/deploy/unraid/wavehouse.xml).
- Optionale Telemetrie: `TELEMETRY=true` sendet einmal am Tag einen anonymen Nutzungs-Ping ([Details](https://github.com/niclas3332/wavehouse/blob/main/docs/telemetry.de.md)).

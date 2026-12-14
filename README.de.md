# wavehouse

[English](README.md) · **Deutsch**

Eine selbst gehostete Musikbibliothek im Stil einer Streaming-App. wavehouse lädt das Audio deiner Playlists von
YouTube Music, entfernt Stille am Anfang und Ende, speichert die Songs als M4A auf deinem Server und spielt sie im
Browser oder als installierte App (PWA) ab – auch offline.

| Funktion | |
|---|---|
| YouTube & YouTube Music | Playlists (mit Abgleich) oder einzelne Videos per yt-dlp importieren, optional `cookies.txt` (serverweit und pro Benutzer) |
| YourSpotify | Playlists und Lieblingssongs eines [yourspotify-mcp](https://github.com/niclas3332/yourspotify-mcp)-Servers per API-Key nutzen – ohne Spotify Premium |
| Spotify | Optional direkte Anmeldung (braucht eine eigene Spotify-Developer-App) |
| Abgleich | Spotify-Metadaten → YouTube-Music-Suche über ISRC, Titel und Künstler; die Länge muss in der Toleranz liegen (Standard ±5 %, mind. ±3 s). Unsichere Treffer kommen in eine Prüf-Liste mit den 5 besten Kandidaten |
| Audio | Stille erkennen und schneiden, AAC 256 kbit/s, Tags und quadratisches Cover |
| Upload | Eigene MP3-, FLAC-, WAV-, …-Dateien |
| Bibliothek | Gemeinsam für alle Benutzer; Playlists, Lieblingssongs und Quellen pro Benutzer |
| Player | Warteschlange, Zufall, Wiederholen, Steuerung auf dem Sperrbildschirm (Media Session) |
| Offline | Playlists oder Songs aufs Gerät laden (PWA, Cache Storage, Spulen klappt offline) |
| Sprachen | Englisch, Deutsch |

## Starten

wavehouse ist ein Container (Go-Server mit Web-Oberfläche, ffmpeg, Deno, yt-dlp) plus PostgreSQL.

```sh
cp .env.example .env     # APP_SECRET, ADMIN_PASSWORD, BASE_URL, DATABASE_URL eintragen
docker compose -f docker-compose.example.yml up -d
```

`http://localhost:8080` öffnen und mit `ADMIN_USERNAME` / `ADMIN_PASSWORD` anmelden. Weitere Benutzer legt der
Admin unter **Verwaltung** an.

### Einstellungen (Umgebung)

| Variable | Standard | Bedeutung |
|---|---|---|
| `DATABASE_URL` | – | PostgreSQL-Verbindung (Pflicht) |
| `APP_SECRET` | – | ≥ 32 Zeichen, verschlüsselt gespeicherte Keys und Cookies (Pflicht, aufbewahren) |
| `BASE_URL` | – | Öffentliche Adresse, z. B. `https://music.example.com` (https schaltet sichere Cookies an) |
| `ADMIN_USERNAME`, `ADMIN_PASSWORD` | – | Erster Admin, wird angelegt, wenn es noch keinen Benutzer gibt |
| `DATA_DIR` | `/app/data` | Cover, yt-dlp-Programm, temporäre Dateien |
| `MEDIA_DIR` | `/app/media` | Audiodateien (auf eine Platte mit Platz legen) |
| `DOWNLOAD_WORKERS` | `4` | Obergrenze für parallele Downloads pro Dienst (der echte Wert steht in der Verwaltung, Standard 1) |
| `MAX_UPLOAD_MB` | `500` | Maximale Größe pro hochgeladener Datei |
| `YTDLP_AUTO_UPDATE` | `true` | yt-dlp bei jedem Start aktualisieren |
| `METRICS_TOKEN` | – | Schaltet `/metrics` (Prometheus) mit `Authorization: Bearer <token>` an |
| `SPOTIFY_CLIENT_ID`, `SPOTIFY_CLIENT_SECRET` | – | Direkte Spotify-Quelle, Redirect-URI `BASE_URL/api/v1/sources/spotify/callback` |

Der Container läuft als Benutzer `99:100` (Unraid `nobody:users`); `/app/data` und `/app/media` müssen für ihn
beschreibbar sein.

### YourSpotify als Quelle

1. In YourSpotify: **Einstellungen → API-Keys → Anlegen**. Key (`ysk_…`) kopieren.
2. In wavehouse: **Import → YourSpotify**, Adresse des YourSpotify-Servers und den Key eintragen.
3. Playlists auswählen und importieren. wavehouse prüft sie alle 6 Stunden (Verwaltung → Abgleich-Intervall) und
   lädt neue Songs. **Jetzt abgleichen** bei einer Playlist lässt YourSpotify vorher eine frische Sicherung machen.

YourSpotify kann nur eigene und gemeinsame Playlists sowie deine Lieblingssongs lesen.

### cookies.txt

YouTube blockiert Downloads manchmal („Sign in to confirm you're not a bot“, HTTP 403). Eine `cookies.txt` eines
YouTube-Kontos hilft: mit einer Browser-Erweiterung im Netscape-Format exportieren und unter **Verwaltung**
(serverweit) oder **Einstellungen** (nur für dich) speichern. Nutze wenn möglich ein eigenes Konto dafür.

## Entwickeln

Voraussetzungen: Go 1.26, Node 22, PostgreSQL, ffmpeg, yt-dlp und Deno.

```sh
make dev   # Backend auf :8080 mit .env
make web   # Web-Oberfläche mit Hot Reload auf :5173 (leitet /api an :8080 weiter)
make test  # go vet, go test, tsc, vitest
make image # amd64-Docker-Image
```

Der Go-Server bettet `web/dist` ein; der Docker-Build erzeugt es.

## Rechtliches

wavehouse ist ein Werkzeug für deine eigene, private Musiksammlung. Beachte die Nutzungsbedingungen der Dienste und
das Urheberrecht an der Musik. Das Projekt steht in keiner Verbindung zu Spotify, YouTube oder Google.

## Lizenz

[MIT](LICENSE)

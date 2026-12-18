**Deutsch** | [English](configuration.md)

# Einstellungen

Alle Einstellungen sind Umgebungsvariablen. Zuordnung, Downloads und Abgleich-Intervalle stellt der Admin in der App unter **Verwaltung** ein.

| Variable | Standard | Bedeutung |
|---|---|---|
| `DATABASE_URL` | – | PostgreSQL-Verbindung (Pflicht; `compose.yaml` setzt sie) |
| `APP_SECRET` | – | Mindestens 32 Zeichen; verschlüsselt gespeicherte `cookies.txt`-Dateien und Quellen-Keys (Pflicht, aufbewahren) |
| `BASE_URL` | – | Adresse, mit der du die App öffnest, z. B. `https://music.example.com` (https schaltet sichere Cookies an) |
| `ADMIN_USERNAME`, `ADMIN_PASSWORD` | – | Erster Admin, wird angelegt, wenn es noch keinen Benutzer gibt |
| `DATA_DIR` | `/app/data` | Cover, Playlist-Bilder, yt-dlp, Caches, temporäre Dateien |
| `MEDIA_DIR` | `/app/media` | Audiodateien |
| `DOWNLOAD_WORKERS` | `4` | Höchstzahl paralleler Downloads pro Dienst, die die Verwaltung einstellen kann |
| `YOUTUBE_REGION` | – | Ländercode wie `DK`: Die Suche bekommt die Ergebnisse von YouTube Music für dieses Land statt für das Land der IP-Adresse des Servers. Downloads nutzen das Land, das im Konto der `cookies.txt` eingestellt ist |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` oder `error`. Jeder AirPlay-Lautsprecher schreibt jede Minute eine Info-Zeile mit Paketen, Paketverlust, Puffer und WLAN-Signal; Probleme (verlorene Pakete, Lücken, leerer Puffer, Uhr nicht synchron) sind Warnungen, auch im Fehlerprotokoll im Admin-Bereich. `debug` zeigt zusätzlich jeden Schritt der Verbindung und alle 10 s einen Bericht |
| `MAX_UPLOAD_MB` | `500` | Maximale Größe pro hochgeladener Datei |
| `YTDLP_AUTO_UPDATE` | `true` | yt-dlp bei jedem Start aktualisieren |
| `METRICS_TOKEN` | – | Schaltet `/metrics` für Prometheus mit `Authorization: Bearer <token>` an |
| `SPOTIFY_CLIENT_ID`, `SPOTIFY_CLIENT_SECRET` | – | Direkte Spotify-Quelle, siehe [Quellen](sources.de.md#spotify) |
| `TELEMETRY` | aus | `true` sendet einmal am Tag einen anonymen Nutzungs-Ping, siehe [Telemetrie](telemetry.de.md) |
| `CAST_DEVICES` | `true` | Auf AirPlay-2-Lautsprechern und Chromecasts im Heimnetz spielen, siehe [Lautsprecher](installation.de.md#lautsprecher) |
| `CAST_BASE_URL` | `http://<LAN-IP>:<Port>` | Adresse, von der Chromecasts die Songs holen |
| `TZ` | – | Zeitzone des Containers |
| `HTTP_ADDR` | `:8080` | Adresse, auf der der Server lauscht |

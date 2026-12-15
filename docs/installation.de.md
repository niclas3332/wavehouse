**Deutsch** | [English](installation.md)

# Installation

wavehouse ist ein Container (Go-Server mit Web-Oberfläche, ffmpeg, Deno, yt-dlp) plus eine PostgreSQL-Datenbank (16 oder neuer). Das Image ist `ghcr.io/niclas3332/wavehouse` für `linux/amd64`.

## Docker Compose

[`compose.yaml`](../compose.yaml) startet die App und PostgreSQL.

1. `compose.yaml` und `.env.example` in einen leeren Ordner laden und `.env.example` in `.env` umbenennen.
2. `.env` ausfüllen:
   - `APP_SECRET` und `POSTGRES_PASSWORD`: jeweils `openssl rand -hex 32`. `APP_SECRET` aufbewahren: es verschlüsselt gespeicherte `cookies.txt`-Dateien und Quellen-Keys.
   - `BASE_URL`: die Adresse, mit der du die App öffnest, ohne Schrägstrich am Ende.
   - `ADMIN_USERNAME` und `ADMIN_PASSWORD`: der erste Admin. Weitere Benutzer legt der Admin in der App an.
3. `docker compose up -d`, dann `BASE_URL` öffnen.

Songs liegen in `./media`, Cover, yt-dlp und Caches in `./data`, die Datenbank im Volume `db-data`.

**Update:** `docker compose pull && docker compose up -d`. Die App migriert die Datenbank selbst.

## Unraid

1. Eine PostgreSQL-Datenbank anlegen, z. B. mit dem offiziellen `postgres`-Container:
   ```sql
   CREATE ROLE wavehouse LOGIN PASSWORD '…';
   CREATE DATABASE wavehouse OWNER wavehouse;
   ```
2. wavehouse über **Apps** installieren oder die [Vorlage](https://github.com/niclas3332/unraid-templates/blob/main/templates/wavehouse.xml) von Hand hinzufügen: nach `/boot/config/plugins/dockerMan/templates-user/` kopieren, dann Docker → Add Container → Template.
3. Base URL, Database URL, App secret und den Admin ausfüllen. **Music** auf einen Share mit Platz legen.
4. Apply, dann die Web-Oberfläche öffnen.

**Update:** Docker → wavehouse → Update.

## Hinter einem Reverse Proxy

- `BASE_URL` auf die öffentliche `https://`-Adresse setzen: das schaltet sichere Cookies an.
- Die Live-Aktualisierung nutzt Server-Sent Events unter `/api/v1/events`: dafür das Puffern der Antworten abschalten.
- Uploads können groß sein (`MAX_UPLOAD_MB`, Standard 500): die Größengrenze des Proxys anheben.

## Dateirechte

Der Container läuft als Benutzer `99:100` (Unraid `nobody:users`). `/app/data` und `/app/media` müssen für ihn beschreibbar sein.

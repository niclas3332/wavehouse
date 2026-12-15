[Deutsch](installation.de.md) | **English**

# Installation

wavehouse is one container (Go server with the web UI, ffmpeg, Deno, yt-dlp) plus a PostgreSQL database (16 or newer). The image is `ghcr.io/niclas3332/wavehouse` for `linux/amd64`.

## Docker Compose

[`compose.yaml`](../compose.yaml) starts the app and PostgreSQL.

1. Download `compose.yaml` and `.env.example` into an empty folder and rename `.env.example` to `.env`.
2. Fill in `.env`:
   - `APP_SECRET` and `POSTGRES_PASSWORD`: each `openssl rand -hex 32`. Keep `APP_SECRET`: it encrypts stored `cookies.txt` files and source keys.
   - `BASE_URL`: the address you open the app with, without a slash at the end.
   - `ADMIN_USERNAME` and `ADMIN_PASSWORD`: the first admin. Further users are created by the admin in the app.
3. `docker compose up -d`, then open `BASE_URL`.

Songs are stored in `./media`, covers, yt-dlp and caches in `./data`, the database in the volume `db-data`.

**Update:** `docker compose pull && docker compose up -d`. The app migrates the database itself.

## Unraid

1. Create a PostgreSQL database, e.g. with the official `postgres` container:
   ```sql
   CREATE ROLE wavehouse LOGIN PASSWORD '…';
   CREATE DATABASE wavehouse OWNER wavehouse;
   ```
2. Install wavehouse from **Apps**, or add the [template](https://github.com/niclas3332/unraid-templates/blob/main/templates/wavehouse.xml) by hand: copy it to `/boot/config/plugins/dockerMan/templates-user/`, then Docker → Add Container → Template.
3. Fill in Base URL, Database URL, App secret and the admin. Put **Music** on a share with space.
4. Apply, then open the web UI.

**Update:** Docker → wavehouse → Update.

## Behind a reverse proxy

- Set `BASE_URL` to the public `https://` address: it turns on secure cookies.
- The live updates use server-sent events under `/api/v1/events`: turn off response buffering for them.
- Uploads can be large (`MAX_UPLOAD_MB`, default 500): raise the body size limit of the proxy.

## File permissions

The container runs as user `99:100` (Unraid `nobody:users`). `/app/data` and `/app/media` must be writable for it.

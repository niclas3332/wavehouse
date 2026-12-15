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

## Speakers

wavehouse finds AirPlay 2 speakers and Chromecasts itself (`CAST_DEVICES`, on by default). For that the container needs:

- **An address in the home network:** `network_mode: host` (Unraid template default: host) or a LAN network (macvlan/`br0`/`eth0` on Unraid with its own IP). In host mode the app listens on port 8080 of the server; change it with `HTTP_ADDR`. In a plain Docker bridge network the server finds no speakers. Chromecasts fetch the songs from `http://<this IP>:8080`; set `CAST_BASE_URL` if they must use another address.
- **The time ports 319 and 320** for HomePods and stereo pairs. The image gives the server the right to open them (`cap_net_bind_service`), although it does not run as root. Do not start it with `cap_drop: ALL` or `no-new-privileges`: then the server does not start.
- With its own IP the container may reach the database over the LAN: allow that address in PostgreSQL's `pg_hba.conf`.

A reverse proxy in another Docker network can still reach the app: connect the container to that network too (Unraid: Post Arguments `&& docker network connect <network> wavehouse`).

Servers outside a home network set `CAST_DEVICES=false`.

## Behind a reverse proxy

- Set `BASE_URL` to the public `https://` address: it turns on secure cookies.
- The live updates use server-sent events under `/api/v1/events`: turn off response buffering for them.
- Uploads can be large (`MAX_UPLOAD_MB`, default 500): raise the body size limit of the proxy.

## File permissions

The container runs as user `99:100` (Unraid `nobody:users`). `/app/data` and `/app/media` must be writable for it.

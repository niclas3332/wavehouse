[Deutsch](telemetry.de.md) | **English**

# Telemetry

Telemetry helps me see how many installations exist and whether they are used. It is **off** when the variable `TELEMETRY` is missing. The **Unraid template and [`.env.example`](../.env.example) (Docker Compose) set `TELEMETRY=true`**.

When it is on, the app sends this data once a day (the first time one minute after the start) to `https://tracked.niclas.xyz/track`:

| Field | Content |
|---|---|
| `app` | Always `wavehouse` |
| `id` | Random id of your installation (64 hex characters). It is created on the first send and stored in your database. |
| `version` | Version of the app, e.g. `1.0.0` |
| `arch` | CPU architecture, e.g. `amd64` |
| `has_tracks` | `true` if the library has at least one song |
| `active_7d` | `true` if a song was played in the last 7 days |
| `downloads_7d` | `true` if a song was added in the last 7 days |

Nothing else: no user names, no songs, no playlists, no addresses from your settings.

Every send is written to the log (line `telemetry: sending` with the exact data). If the server is not reachable, the data is dropped and not sent again.

**Turn it off:** remove the variable `TELEMETRY` or set it to `false`. Docker Compose: change the line in `.env`, then run `docker compose up -d`. Unraid: edit the container and set the field **Telemetry** to `false`.

The code that collects and sends the data: [`internal/telemetry/telemetry.go`](../internal/telemetry/telemetry.go).

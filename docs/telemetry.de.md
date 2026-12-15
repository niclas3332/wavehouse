**Deutsch** | [English](telemetry.md)

# Telemetrie

Mit der Telemetrie sehe ich, wie viele Installationen es gibt und ob sie genutzt werden. Sie ist **aus**, wenn die Variable `TELEMETRY` fehlt. Die **Unraid-Vorlage und [`.env.example`](../.env.example) (Docker Compose) setzen `TELEMETRY=true`**.

Ist sie an, sendet die App einmal am Tag (das erste Mal eine Minute nach dem Start) diese Daten an `https://tracked.niclas.xyz/track`:

| Feld | Inhalt |
|---|---|
| `app` | Immer `wavehouse` |
| `id` | Zufällige ID deiner Installation (64 Hex-Zeichen). Sie entsteht beim ersten Senden und liegt in deiner Datenbank. |
| `version` | Version der App, z. B. `1.0.0` |
| `arch` | CPU-Architektur, z. B. `amd64` |
| `has_tracks` | `true`, wenn die Bibliothek mindestens einen Song hat |
| `active_7d` | `true`, wenn in den letzten 7 Tagen ein Song abgespielt wurde |
| `downloads_7d` | `true`, wenn in den letzten 7 Tagen ein Song dazukam |

Sonst nichts: keine Benutzernamen, keine Songs, keine Playlists, keine Adressen aus deinen Einstellungen.

Jedes Senden steht im Log (Zeile `telemetry: sending` mit den genauen Daten). Ist der Server nicht erreichbar, werden die Daten verworfen und nicht erneut gesendet.

**Abschalten:** Variable `TELEMETRY` entfernen oder auf `false` setzen. Docker Compose: Zeile in `.env` ändern, dann `docker compose up -d`. Unraid: Container bearbeiten und im Feld **Telemetry** `false` eintragen.

Der Code, der die Daten sammelt und sendet: [`internal/telemetry/telemetry.go`](../internal/telemetry/telemetry.go).

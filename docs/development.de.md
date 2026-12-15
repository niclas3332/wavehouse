**Deutsch** | [English](development.md)

# Entwickeln

Voraussetzungen: Go 1.26, Node 22, PostgreSQL, ffmpeg, yt-dlp und Deno (yt-dlp braucht es für YouTube). `aubiotrack` (Paket `aubio-tools`) ist optional und gibt Songs ihre BPM.

```sh
make dev   # Backend auf :8080 mit .env
make web   # Web-Oberfläche mit Hot Reload auf :5173 (leitet /api an :8080 weiter)
make test  # go vet, go test, tsc, vitest
make image # amd64-Docker-Image (deploy/docker/Dockerfile)
```

Der Go-Server bettet `web/dist` ein; der Docker-Build erzeugt es.

## Aufbau

- `cmd/wavehouse`: Serverstart
- `internal/`: Datenbank und Migrationen, Jobs (Abgleich, Zuordnung, Downloads), die APIs der Dienste, HTTP-API
- `web/`: React, TypeScript und Tailwind; Texte in `web/src/i18n`, Versionshinweise in `web/src/changelog`
- `deploy/`: Dockerfile und Unraid-Vorlage

## Versionen

Der GitHub-Workflow baut das Image bei jedem Push auf `main` (Tags `latest` und der Commit). Ein Tag `vX.Y.Z` baut eine Version mit den Tags `X.Y.Z`, `X.Y` und `latest`. Jede Version kommt in `web/src/changelog/CHANGELOG.md` und `CHANGELOG.de.md`; die App zeigt sie hinter der Versionsnummer.

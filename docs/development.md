[Deutsch](development.de.md) | **English**

# Development

Requirements: Go 1.26, Node 22, PostgreSQL, ffmpeg, yt-dlp and Deno (yt-dlp needs it for YouTube). `aubiotrack` (package `aubio-tools`) is optional and gives songs their BPM.

```sh
make dev   # backend on :8080 with .env
make web   # web UI with hot reload on :5173 (passes /api to :8080)
make test  # go vet, go test, tsc, vitest
make image # amd64 Docker image (deploy/docker/Dockerfile)
```

The Go server embeds `web/dist`; the Docker build creates it.

## Layout

- `cmd/wavehouse`: server start
- `internal/`: database and migrations, jobs (sync, matching, downloads), the services' APIs, HTTP API
- `web/`: React, TypeScript and Tailwind; texts in `web/src/i18n`, release notes in `web/src/changelog`
- `deploy/`: Dockerfile and Unraid template

## Releases

The GitHub workflow builds the image on every push to `main` (tags `latest` and the commit). A tag `vX.Y.Z` builds a release with the tags `X.Y.Z`, `X.Y` and `latest`. Add each version to `web/src/changelog/CHANGELOG.md` and `CHANGELOG.de.md`; the app shows them behind the version number.

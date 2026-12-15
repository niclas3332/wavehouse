# syntax=docker/dockerfile:1
#
# wavehouse image (app only; PostgreSQL is external or comes from compose.yaml).
# Build: docker buildx build --platform linux/amd64 -f deploy/docker/Dockerfile -t wavehouse .

# 1) web UI
FROM node:22-trixie-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# 2) server binary with the embedded web UI
FROM golang:1.26-trixie AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY web/embed.go ./web/embed.go
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.Version=${VERSION}" -o /out/wavehouse ./cmd/wavehouse

# 3) runtime: ffmpeg, aubiotrack (BPM), deno (JS runtime that yt-dlp needs for YouTube), yt-dlp
FROM debian:trixie-slim
# aubiotrack is taken alone from aubio-tools: the package itself pulls in Python and numpy (+70 MB)
RUN apt-get update \
 && apt-get install -y --no-install-recommends ffmpeg ca-certificates tzdata curl libaubio5 libjack-jackd2-0 libcap2-bin \
 && cd /tmp && apt-get download aubio-tools && dpkg-deb -x aubio-tools_*.deb aubio \
 && install -m 755 aubio/usr/bin/aubiotrack /usr/local/bin/aubiotrack && rm -rf /tmp/aubio* \
 && rm -rf /var/lib/apt/lists/*
COPY --from=denoland/deno:bin /deno /usr/local/bin/deno
# yt-dlp is copied to DATA_DIR/bin at the first start and updated there (yt-dlp -U)
RUN mkdir -p /opt/yt-dlp \
 && curl -fsSL -o /opt/yt-dlp/yt-dlp https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp_linux \
 && chmod 755 /opt/yt-dlp/yt-dlp \
 && apt-get purge -y curl && apt-get autoremove -y
COPY --from=server /out/wavehouse /app/wavehouse
# speakers: the PTP clock of HomePods uses UDP 319/320; user 99 may bind them in any network mode (also host,
# where --sysctl net.ipv4.ip_unprivileged_port_start is not allowed)
RUN setcap cap_net_bind_service=+ep /app/wavehouse \
 && apt-get purge -y libcap2-bin && apt-get autoremove -y
RUN mkdir -p /app/data /app/media && chown -R 99:100 /app/data /app/media
ENV HTTP_ADDR=:8080 \
    DATA_DIR=/app/data \
    MEDIA_DIR=/app/media \
    YTDLP_PATH=/app/data/bin/yt-dlp \
    YTDLP_SEED=/opt/yt-dlp/yt-dlp \
    HOME=/app/data
# Unraid: nobody:users
USER 99:100
EXPOSE 8080
VOLUME ["/app/data", "/app/media"]
HEALTHCHECK --interval=30s --timeout=6s --start-period=30s CMD ["/app/wavehouse", "healthcheck"]
ENTRYPOINT ["/app/wavehouse"]

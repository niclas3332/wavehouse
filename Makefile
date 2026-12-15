.PHONY: dev web test image

# backend on :8080 (needs a .env), web UI with hot reload on :5173
dev:
	set -a && . ./.env && set +a && go run ./cmd/wavehouse

web:
	cd web && WAVEHOUSE_API=http://127.0.0.1:8080 npm run dev

test:
	go vet ./... && go test ./...
	cd web && npx tsc -b && npx vitest run

# amd64 image, as on Unraid
image:
	docker buildx build --platform linux/amd64 -f deploy/docker/Dockerfile --load -t wavehouse:amd64 .

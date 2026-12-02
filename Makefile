.PHONY: dev build linux release

# Vite (HMR) on :5180 proxies /api to the Go server on :8081, which air rebuilds on every .go change.
dev:
	@trap 'kill 0' EXIT; (cd web && npm run dev) & go run github.com/air-verse/air@latest -c .air.toml; wait

build:
	cd web && npm run build
	go build -o little-reel .

# Linux binaries, stamped with the build time (that is what updating compares). Release is the same plus publishing.
linux:
	cd web && npm run build
	mkdir -p dist
	STAMP=$$(date -u +%Y-%m-%dT%H:%M:%SZ); \
	for arch in amd64 arm64; do \
		GOOS=linux GOARCH=$$arch CGO_ENABLED=0 go build -ldflags "-X main.buildTime=$$STAMP" -o dist/little-reel-linux-$$arch . || exit 1; \
	done

# Build both binaries and publish them as release $(TAG) (default v0.1.0), replacing what is there. Commit first.
release:
	./scripts/release.sh

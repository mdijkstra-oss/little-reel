.PHONY: dev build linux

# Vite (HMR) on :5180 proxies /api to the Go server on :8081, which air rebuilds on every .go change.
dev:
	@trap 'kill 0' EXIT; (cd web && npm run dev) & go run github.com/air-verse/air@latest -c .air.toml; wait

build:
	cd web && npm run build
	go build -o little-reel .

# Binary for the child's Linux laptop (Mint on a 64-bit PC); use GOARCH=arm64 for ARM.
linux:
	cd web && npm run build
	mkdir -p dist
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o dist/little-reel-linux-amd64 .

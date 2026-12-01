.PHONY: dev build

# Vite (HMR) on :5180 proxies /api to the Go server on :8081, which air rebuilds on every .go change.
dev:
	@trap 'kill 0' EXIT; (cd web && npm run dev) & go run github.com/air-verse/air@latest -c .air.toml; wait

build:
	cd web && npm run build
	go build -o little-reel .

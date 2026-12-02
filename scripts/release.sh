#!/bin/sh
# Builds the Linux binaries and publishes them, with update.json, as the GitHub release $TAG (default v0.1.0).
# Files of an existing release are replaced. update.json goes up last, so nothing offers an update before its binaries exist.
set -eu
cd "$(dirname "$0")/.."
TAG=${TAG:-v0.1.0}

(cd web && npm run build)
if [ -n "$(git status --porcelain)" ]; then
	echo "Commit your changes first (including web/dist), so the release matches the code." >&2
	exit 1
fi
git push origin HEAD

STAMP=$(date -u +%Y-%m-%dT%H:%M:%SZ)
mkdir -p dist
for arch in amd64 arm64; do
	GOOS=linux GOARCH=$arch CGO_ENABLED=0 go build -ldflags "-X main.buildTime=$STAMP" -o "dist/little-reel-linux-$arch" .
done

sum() { if command -v sha256sum >/dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1; }
AMD=$(sum dist/little-reel-linux-amd64)
ARM=$(sum dist/little-reel-linux-arm64)
printf '{"built":"%s","sha256":{"linux-amd64":"%s","linux-arm64":"%s"}}\n' "$STAMP" "$AMD" "$ARM" > dist/update.json

NOTES="Linux binaries with the web app built in.

    chmod +x little-reel-linux-amd64
    ./little-reel-linux-amd64

SHA-256:
- little-reel-linux-amd64 \`$AMD\`
- little-reel-linux-arm64 \`$ARM\`"

gh release view "$TAG" >/dev/null 2>&1 || gh release create "$TAG" --title "Little Reel" --notes "$NOTES" --target "$(git rev-parse HEAD)"
gh release upload "$TAG" dist/little-reel-linux-amd64 dist/little-reel-linux-arm64 --clobber
gh release upload "$TAG" dist/update.json --clobber
gh release edit "$TAG" --notes "$NOTES"
git tag -f "$TAG" HEAD >/dev/null
git push --force origin "$TAG"
echo "Released $TAG built $STAMP"

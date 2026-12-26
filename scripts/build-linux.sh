#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT_DIR"

VERSION="${VERSION:-0.1.0}"
UPDATE_FEED="${UPDATE_FEED:-https://deckpal.gamedev.tools/releases/update-linux-amd64.json}"
RELEASE_NOTES="${RELEASE_NOTES:-}"

KEY_PATH="${DECKPAL_ROOTCTL_KEY:-$ROOT_DIR/.keys/rootctl-ed25519.key}"
# Backward compatibility with initial key filename
if [ ! -f "$KEY_PATH" ] && [ -f "$ROOT_DIR/.keys/helper-ed25519.key" ]; then
  KEY_PATH="$ROOT_DIR/.keys/helper-ed25519.key"
fi
if [ ! -f "$KEY_PATH" ]; then
  echo "ERROR: signing key not found at $KEY_PATH" >&2
  echo "Run: go run ./cmd/rootctl-sign keygen --out $KEY_PATH" >&2
  exit 1
fi

UPDATE_PUBKEY="$(go run ./cmd/rootctl-sign pubkey --key "$KEY_PATH" --format base64)"

TMP_BIN="$(mktemp /tmp/deckpal-rootctl-XXXXXX)"
trap 'rm -f "$TMP_BIN"' EXIT

echo "[1/4] Building deckpal-rootctl (linux/amd64, CGO_ENABLED=0)..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$TMP_BIN" ./cmd/deckpal-rootctl

echo "[2/4] Signing & compressing deckpal-rootctl..."
mkdir -p pkg/rootctl/assets
go run ./cmd/rootctl-sign sign --key "$KEY_PATH" --in "$TMP_BIN" --out pkg/rootctl/assets/rootctl.sig
gzip -9 -c "$TMP_BIN" > pkg/rootctl/assets/rootctl.gz

echo "[3/4] Building deckpal-linux v${VERSION} (with embedded rootctl + mygo.Updater)..."
LDFLAGS="-X main.AppVersion=v${VERSION}"
LDFLAGS="${LDFLAGS} -X github.com/egoist/mygo.packageName=DeckPal"
LDFLAGS="${LDFLAGS} -X github.com/egoist/mygo.packageVersion=${VERSION}"
LDFLAGS="${LDFLAGS} -X github.com/egoist/mygo.packageUpdateFeed=${UPDATE_FEED}"
LDFLAGS="${LDFLAGS} -X github.com/egoist/mygo.packageUpdateKey=${UPDATE_PUBKEY}"

GOOS=linux GOARCH=amd64 go build -tags embed_rootctl -ldflags="${LDFLAGS}" -o deckpal-linux ./cmd/deckpal

echo "[4/4] Packaging mygo.Updater tar.gz archive & signed manifest..."
go run ./cmd/rootctl-sign release \
  --key "$KEY_PATH" \
  --bin deckpal-linux \
  --version "$VERSION" \
  --notes "$RELEASE_NOTES" \
  --out-dir dist/releases

ls -lh deckpal-linux dist/releases/update-linux-amd64.json "dist/releases/v${VERSION}/deckpal-linux-amd64.tar.gz"

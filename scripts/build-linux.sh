#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT_DIR"

KEY_PATH="${DECKHERO_HELPER_KEY:-$ROOT_DIR/.keys/helper-ed25519.key}"
if [ ! -f "$KEY_PATH" ]; then
  echo "ERROR: signing key not found at $KEY_PATH" >&2
  echo "Run: go run ./cmd/helper-sign keygen $KEY_PATH" >&2
  exit 1
fi

TMP_BIN="$(mktemp /tmp/deckhero-helper-XXXXXX)"
trap 'rm -f "$TMP_BIN"' EXIT

echo "[1/3] Building deckhero-helper (linux/amd64, CGO_ENABLED=0)..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$TMP_BIN" ./cmd/deckhero-helper

echo "[2/3] Signing & compressing deckhero-helper..."
mkdir -p pkg/helper/assets
go run ./cmd/helper-sign sign "$KEY_PATH" "$TMP_BIN" pkg/helper/assets/helper.sig
gzip -9 -c "$TMP_BIN" > pkg/helper/assets/helper.gz

echo "[3/3] Building deckhero-linux (linux/amd64)..."
GOOS=linux GOARCH=amd64 go build -o deckhero-linux .

ls -lh pkg/helper/assets/helper.gz pkg/helper/assets/helper.sig deckhero-linux

#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT_DIR"

KEY_PATH="${DECKHERO_ROOTCTL_KEY:-$ROOT_DIR/.keys/rootctl-ed25519.key}"
# Backward compatibility with initial key filename
if [ ! -f "$KEY_PATH" ] && [ -f "$ROOT_DIR/.keys/helper-ed25519.key" ]; then
  KEY_PATH="$ROOT_DIR/.keys/helper-ed25519.key"
fi
if [ ! -f "$KEY_PATH" ]; then
  echo "ERROR: signing key not found at $KEY_PATH" >&2
  echo "Run: go run ./cmd/rootctl-sign keygen --out $KEY_PATH" >&2
  exit 1
fi

TMP_BIN="$(mktemp /tmp/deckhero-rootctl-XXXXXX)"
trap 'rm -f "$TMP_BIN"' EXIT

echo "[1/3] Building deckhero-rootctl (linux/amd64, CGO_ENABLED=0)..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$TMP_BIN" ./cmd/deckhero-rootctl

echo "[2/3] Signing & compressing deckhero-rootctl..."
mkdir -p pkg/rootctl/assets
go run ./cmd/rootctl-sign sign --key "$KEY_PATH" --in "$TMP_BIN" --out pkg/rootctl/assets/rootctl.sig
gzip -9 -c "$TMP_BIN" > pkg/rootctl/assets/rootctl.gz

echo "[3/3] Building deckhero-linux (linux/amd64, with embedded rootctl)..."
GOOS=linux GOARCH=amd64 go build -tags embed_rootctl -o deckhero-linux ./cmd/deckhero

ls -lh pkg/rootctl/assets/rootctl.gz pkg/rootctl/assets/rootctl.sig deckhero-linux

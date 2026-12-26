---
name: deckpal-release
description: >-
  Build, sign, package, and publish a new release of DeckPal (Deck 搭子) to
  Cloudflare R2 (deckpal.gamedev.tools) for both one-click installer downloads
  and in-app mygo.Updater OTA updates. Activate whenever the user asks to
  release, publish, bump, or ship a new version of DeckPal.
---

# DeckPal Release & OTA Update Runbook

Use this workflow whenever publishing a new version `X.Y.Z` of **DeckPal（Deck 搭子）** to Cloudflare R2 (`https://deckpal.gamedev.tools/releases/`).

> **Security rules**:
> - Never commit `.keys/*` or print private key / API token contents into repository files or logs.
> - Always mint a **short-lived (15 min)** R2 write token via the `cloudflare_cloudflare` MCP and **delete it immediately** after upload.
> - Always upload `update-linux-amd64.json` **LAST** so clients never fetch a manifest pointing to a not-yet-uploaded archive.

---

## Step 1: Pre-flight Checks

1. Confirm the target semantic version `X.Y.Z` (without leading `v`, e.g. `0.1.1`) and optional release notes (`RELEASE_NOTES`).
2. Check the currently published live version to ensure `X.Y.Z` is strictly newer:
   ```bash
   curl -sS https://deckpal.gamedev.tools/releases/update-linux-amd64.json
   ```
3. Verify code health before building:
   ```bash
   go vet ./...
   go test ./...
   ```
4. Ensure the local Ed25519 signing key exists at `.keys/rootctl-ed25519.key` (or `.keys/helper-ed25519.key`). If missing, stop and ask the user — do **not** silently generate a new key, because existing installs verify updates and `deckpal-rootctl` self-upgrades against the compiled-in public key!

---

## Step 2: Build, Sign & Package

Run the unified release build script:

```bash
VERSION="X.Y.Z" RELEASE_NOTES="本次更新说明" ./scripts/build-linux.sh
GOOS=linux GOARCH=amd64 go vet -tags embed_rootctl ./...
```

This produces:
- `deckpal-linux` — Linux amd64 binary with embedded signed `deckpal-rootctl` (`-tags embed_rootctl`) and `mygo.Updater` ldflags (`packageVersion`, `packageUpdateFeed`, `packageUpdateKey`).
- `dist/releases/vX.Y.Z/deckpal-linux-amd64.tar.gz` — `mygo.Updater` archive containing `deckpal` (`0755`).
- `dist/releases/update-linux-amd64.json` — Ed25519-signed manifest (base64 signature of the archive's SHA-256 digest).

Inspect `dist/releases/update-linux-amd64.json` to confirm `version`, `url`, `size`, and `signature` are populated.

---

## Step 3: Discover Cloudflare IDs & Mint Ephemeral Upload Token

Using the `cloudflare_cloudflare` MCP (`execute` tool):
1. Discover `accountId` via `GET /accounts` and `zoneId` via `GET /zones?name=gamedev.tools`.
2. Look up the `Workers R2 Storage Write` permission group via `GET /accounts/{accountId}/tokens/permission_groups` (or reuse its group ID).
3. Create a **15-minute** temporary token via `POST /accounts/{accountId}/tokens` scoped to `com.cloudflare.api.account.{accountId}` with `Workers R2 Storage Write`.
4. Record the returned `token.id` (for mandatory deletion in Step 5) and `token.value`.

---

## Step 4: Upload Artifacts to R2 Bucket `deckpal` (Strict Order)

Upload using `curl -fS -X PUT --upload-file ...` against:
`https://api.cloudflare.com/client/v4/accounts/${ACCOUNT_ID}/r2/buckets/deckpal/objects/<KEY>`

Upload in this **exact order**:

1. **Versioned OTA archive** (immutable cache):
   - Key: `releases/vX.Y.Z/deckpal-linux-amd64.tar.gz`
   - File: `dist/releases/vX.Y.Z/deckpal-linux-amd64.tar.gz`
   - Headers: `Content-Type: application/gzip`, `Cache-Control: public, max-age=31536000, immutable`
2. **Versioned raw binary** (immutable archive):
   - Key: `releases/vX.Y.Z/deckpal-linux`
   - File: `deckpal-linux`
   - Headers: `Content-Type: application/octet-stream`, `Cache-Control: public, max-age=31536000, immutable`
3. **Latest installer binary** (for `DeckPalInstaller.desktop`):
   - Key: `releases/latest/deckpal-linux`
   - File: `deckpal-linux`
   - Headers: `Content-Type: application/octet-stream`, `Cache-Control: public, max-age=300`
4. **Update manifest (MUST BE LAST)**:
   - Key: `releases/update-linux-amd64.json`
   - File: `dist/releases/update-linux-amd64.json`
   - Headers: `Content-Type: application/json; charset=utf-8`, `Cache-Control: public, max-age=60`

*(If `scripts/DeckPalInstaller.desktop` or `web/index.html` also changed in this release, upload `releases/latest/DeckPalInstaller.desktop` and/or `index.html` with `Cache-Control: public, max-age=0, must-revalidate`.)*

---

## Step 5: Revoke Token & Purge Cloudflare Cache (Mandatory)

Immediately run via `cloudflare_cloudflare` MCP (`execute`):
1. `DELETE /accounts/{accountId}/tokens/{tokenId}` — verify `success: true`.
2. `POST /zones/{zoneId}/purge_cache` with:
   ```json
   {
     "files": [
       "https://deckpal.gamedev.tools/releases/update-linux-amd64.json",
       "https://deckpal.gamedev.tools/releases/latest/deckpal-linux"
     ]
   }
   ```
   *(Include `https://deckpal.gamedev.tools/` and `https://deckpal.gamedev.tools/index.html` if `web/index.html` was updated.)*

---

## Step 6: Live Verification

Verify both endpoints return `HTTP/2 200` and match the new version:

```bash
curl -sS https://deckpal.gamedev.tools/releases/update-linux-amd64.json
curl -sI "https://deckpal.gamedev.tools/releases/vX.Y.Z/deckpal-linux-amd64.tar.gz" | grep -iE '^(HTTP/|content-length|cache-control)'
```

Confirm:
- `version` in `update-linux-amd64.json` equals `X.Y.Z`.
- `content-length` of the `.tar.gz` equals `size` in the manifest.
- `git status -s` is clean (neither `dist/`, `deckpal-linux`, nor `pkg/rootctl/assets/rootctl.*` should be tracked).

Report the released version, archive size, and live URLs concisely to the user.

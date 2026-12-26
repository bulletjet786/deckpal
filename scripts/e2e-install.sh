#!/usr/bin/env bash
set -euo pipefail

# DeckPal Steam Deck Real-Device E2E Test:
#   Fresh Install -> First-Launch Bootstrap -> Uninstall (Zero Residue) -> Reinstall
#
# Usage:
#   ./scripts/e2e-install.sh                       # Default: isolated sandbox HOME on Steam Deck, downloads from deckpal.gamedev.tools
#   ./scripts/e2e-install.sh --local-bin ./deckpal-linux  # Upload a local build instead of R2 latest (for pre-release verification)
#   ./scripts/e2e-install.sh --real-home           # Run directly against /home/deck (destructive to existing DeckPal install!)
#   DECK_HOST=deck@192.168.1.50 ./scripts/e2e-install.sh

DECK_HOST="${DECK_HOST:-deck@steamdeck.local}"
INSTALLER_URL="https://deckpal.gamedev.tools/releases/latest/DeckPalInstaller.desktop"
LOCAL_BIN=""
REAL_HOME=false

while [[ $# -gt 0 ]]; do
  case "$1" in
    --local-bin)
      LOCAL_BIN="${2:?missing path for --local-bin}"
      shift 2
      ;;
    --real-home)
      REAL_HOME=true
      shift
      ;;
    -h|--help)
      sed -n '3,12p' "$0"
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 1
      ;;
  esac
done

echo "=== DeckPal E2E Test (host=${DECK_HOST}, real_home=${REAL_HOME}, local_bin=${LOCAL_BIN:-<online R2>}) ==="

REMOTE_LOCAL_BIN=""
if [[ -n "$LOCAL_BIN" ]]; then
  if [[ ! -f "$LOCAL_BIN" ]]; then
    echo "ERROR: local binary not found: $LOCAL_BIN" >&2
    exit 1
  fi
  REMOTE_LOCAL_BIN="/tmp/deckpal-e2e-local-$$"
  echo "[0/5] Uploading local binary ${LOCAL_BIN} -> ${DECK_HOST}:${REMOTE_LOCAL_BIN}..."
  scp -q -o ConnectTimeout=8 "$LOCAL_BIN" "${DECK_HOST}:${REMOTE_LOCAL_BIN}"
fi

cleanup_remote_tmp() {
  if [[ -n "$REMOTE_LOCAL_BIN" ]]; then
    ssh -o ConnectTimeout=8 "$DECK_HOST" "rm -f '${REMOTE_LOCAL_BIN}'" >/dev/null 2>&1 || true
  fi
}
trap cleanup_remote_tmp EXIT

ssh -o ConnectTimeout=8 "$DECK_HOST" bash -s -- "$INSTALLER_URL" "$REAL_HOME" "$REMOTE_LOCAL_BIN" <<'REMOTE_EOF'
set -euo pipefail

INSTALLER_URL="$1"
REAL_HOME="$2"
REMOTE_LOCAL_BIN="$3"

if [[ "$REAL_HOME" == "true" ]]; then
  TEST_HOME="$HOME"
  echo "[1/5] Environment check (REAL HOME=${TEST_HOME})..."
else
  TEST_HOME="$(mktemp -d /tmp/deckpal-e2e-home.XXXXXX)"
  trap 'rm -rf "$TEST_HOME"' EXIT
  echo "[1/5] Environment check (SANDBOX HOME=${TEST_HOME})..."
fi

# Verify no deckpal-clash.service is installed/active (normal user environment)
if [[ -f /etc/systemd/system/deckpal-clash.service ]]; then
  echo "FAIL: /etc/systemd/system/deckpal-clash.service exists; normal user environment must not have it" >&2
  exit 1
fi
if pgrep -x mihomo >/dev/null 2>&1; then
  echo "WARN: mihomo process is currently running on Steam Deck (not a pure direct-connection environment)"
else
  echo "  OK: No deckpal-clash.service and no running mihomo proxy"
fi

# Verify landing page & installer .desktop -> install.sh -> update manifest are reachable directly
INSTALLER_FILE="${TEST_HOME}/DeckPalInstaller.desktop"
curl -fsSL --connect-timeout 10 "$INSTALLER_URL" -o "$INSTALLER_FILE"
grep -q 'deckpal.gamedev.tools/releases/latest/install.sh' "$INSTALLER_FILE"
INSTALL_SH="${TEST_HOME}/install.sh"
curl -fsSL --connect-timeout 10 "https://deckpal.gamedev.tools/releases/latest/install.sh" -o "$INSTALL_SH"
bash -n "$INSTALL_SH"
MANIFEST_URL="$(grep -oE 'https://[^"]+update-linux-amd64\.json' "$INSTALL_SH" | head -n1)"
MANIFEST_JSON="$(curl -fsSL --connect-timeout 10 "$MANIFEST_URL")"
ARCHIVE_URL="$(printf '%s\n' "$MANIFEST_JSON" | grep -oE '"url"[[:space:]]*:[[:space:]]*"[^"]+"' | head -n1 | sed -E 's/.*"([^"]+)"$/\1/')"
test -n "$ARCHIVE_URL"
echo "  OK: Fetched DeckPalInstaller.desktop -> install.sh -> manifest (ARCHIVE_URL=${ARCHIVE_URL})"

run_install() {
  local phase="$1"
  local install_dir="${TEST_HOME}/.local/share/deckpal"
  local target="${install_dir}/deckpal"
  local tmp="${install_dir}/deckpal.downloading"
  local tmp_tgz="${install_dir}/deckpal.tar.gz.downloading"
  local tmp_dir="${install_dir}/.extract.$$"

  mkdir -p "$install_dir" "${TEST_HOME}/Desktop"
  if [[ -n "$REMOTE_LOCAL_BIN" ]]; then
    cp "$REMOTE_LOCAL_BIN" "$tmp"
  else
    curl -fsSL --connect-timeout 10 --retry 2 "$ARCHIVE_URL" -o "$tmp_tgz"
    rm -rf "$tmp_dir" && mkdir -p "$tmp_dir"
    tar -xzf "$tmp_tgz" -C "$tmp_dir"
    mv "$tmp_dir/deckpal" "$tmp"
    rm -rf "$tmp_dir" "$tmp_tgz"
  fi
  test -s "$tmp"
  chmod +x "$tmp"
  mv "$tmp" "$target"

  # Run version & first-launch bootstrap (headless)
  local ver
  ver="$(HOME="$TEST_HOME" "$target" version)"
  test -n "$ver"
  echo "  [${phase}] Installed deckpal version=${ver}"

  # Run bootstrap if supported by this binary
  if HOME="$TEST_HOME" "$target" --help 2>&1 | grep -q "uninstall" || HOME="$TEST_HOME" "$target" bootstrap >/dev/null 2>&1; then
    HOME="$TEST_HOME" "$target" bootstrap
    test -x "${install_dir}/bin/deckpal-rootctl"
    test -s "${install_dir}/icon.png"
    test -s "${TEST_HOME}/.local/share/applications/deckpal.desktop"
    test -x "${TEST_HOME}/Desktop/DeckPal.desktop"
    grep -q "Exec=${target}" "${TEST_HOME}/.local/share/applications/deckpal.desktop"
    grep -q "Icon=${install_dir}/icon.png" "${TEST_HOME}/.local/share/applications/deckpal.desktop"
    grep -q "Exec=${target}" "${TEST_HOME}/Desktop/DeckPal.desktop"
    echo "  [${phase}] Verified deckpal-rootctl, icon.png, deckpal.desktop, and Desktop/DeckPal.desktop"
  else
    echo "  [${phase}] NOTE: Remote binary does not include 'bootstrap' subcommand yet; skipping bootstrap check"
  fi
}

echo "[2/5] Phase 1: Fresh install..."
run_install "fresh-install"

echo "[3/5] Phase 2: Uninstall (without Clash service or SUID root)..."
TARGET_BIN="${TEST_HOME}/.local/share/deckpal/deckpal"
mkdir -p "${TEST_HOME}/.config/deckpal" "${TEST_HOME}/.cache/deckpal"
printf '{"test":true}\n' > "${TEST_HOME}/.config/deckpal/preferences.json"
printf 'cache\n' > "${TEST_HOME}/.cache/deckpal/sample.tmp"

HOME="$TEST_HOME" "$TARGET_BIN" uninstall

echo "[4/5] Verifying zero residue after uninstall..."
for p in \
  "${TEST_HOME}/.local/share/deckpal" \
  "${TEST_HOME}/.config/deckpal" \
  "${TEST_HOME}/.cache/deckpal" \
  "${TEST_HOME}/.local/share/applications/deckpal.desktop" \
  "${TEST_HOME}/Desktop/DeckPal.desktop"; do
  if [[ -e "$p" ]]; then
    echo "FAIL: Residue found after uninstall: $p" >&2
    exit 1
  fi
done
echo "  OK: Zero residue verified"

echo "[5/5] Phase 3: Reinstall from clean state..."
run_install "reinstall"

echo "=== PASS: DeckPal Install -> Uninstall -> Reinstall E2E succeeded ==="
REMOTE_EOF

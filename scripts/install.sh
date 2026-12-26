#!/usr/bin/env bash
set -euo pipefail

INSTALL_DIR="$HOME/.local/share/deckpal"
TARGET="$INSTALL_DIR/deckpal"
MANIFEST_URL="https://deckpal.gamedev.tools/releases/update-linux-amd64.json"
TMP_ARCHIVE="$INSTALL_DIR/deckpal.tar.gz.downloading"
TMP_EXTRACT="$INSTALL_DIR/.extract.$$"
RCF="$INSTALL_DIR/.dl.rc"

mkdir -p "$INSTALL_DIR"
rm -f "$RCF" "$TMP_ARCHIVE"
rm -rf "$TMP_EXTRACT"

cleanup() {
  rm -f "$RCF" "$TMP_ARCHIVE"
  rm -rf "$TMP_EXTRACT"
}
trap cleanup EXIT

has_gui() {
  command -v zenity >/dev/null 2>&1 && [[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]]
}

show_error() {
  local msg="$1"
  if has_gui; then
    zenity --error --title="Deck 搭子安装失败" --text="$msg" || true
  else
    echo "ERROR: $msg" >&2
  fi
}

MANIFEST="$(curl -fsSL --connect-timeout 10 --retry 2 "$MANIFEST_URL" 2>/dev/null || true)"
URL="$(printf '%s\n' "$MANIFEST" | grep -oE '"url"[[:space:]]*:[[:space:]]*"[^"]+"' | head -n1 | sed -E 's/.*"([^"]+)"$/\1/')"
VER="$(printf '%s\n' "$MANIFEST" | grep -oE '"version"[[:space:]]*:[[:space:]]*"[^"]+"' | head -n1 | sed -E 's/.*"([^"]+)"$/\1/')"

if [[ -z "$URL" ]]; then
  show_error "获取最新版本信息失败，请检查网络连接后重试。"
  exit 1
fi

LABEL="最新版"
if [[ -n "$VER" ]]; then
  LABEL="v${VER}"
fi

if has_gui; then
  (
    echo "# 正在连接下载服务器..."
    curl -fL --connect-timeout 10 --retry 2 --progress-meter "$URL" -o "$TMP_ARCHIVE" 2>&1
    echo $? > "$RCF"
  ) | awk -v RS="\r|\n" -v label="$LABEL" '
    /^# / { print; fflush(); next }
    NF >= 12 && $1 ~ /^[0-9]+$/ && $2 != "0" {
      spd = $12
      if (spd ~ /^[0-9]+$/) {
        spd = int(spd / 1024) "K"
      }
      printf "# 正在下载 Deck 搭子 %s... %s%% (%s / %s · %s/s)\n%s\n", label, $1, $4, $2, spd, $1
      fflush()
    }
  ' | zenity --progress \
      --percentage=0 \
      --auto-close \
      --no-cancel \
      --title="Deck 搭子安装器" \
      --text="正在准备下载 Deck 搭子 ${LABEL}..." \
      --width=440 || true
  STATUS="$(cat "$RCF" 2>/dev/null || echo 1)"
else
  curl -fL --connect-timeout 10 --retry 2 --progress-bar "$URL" -o "$TMP_ARCHIVE"
  STATUS=$?
fi

if [[ "$STATUS" -ne 0 ]] || [[ ! -s "$TMP_ARCHIVE" ]]; then
  show_error "下载 Deck 搭子 ${LABEL} 失败，请检查网络连接后重试。"
  exit 1
fi

mkdir -p "$TMP_EXTRACT"
if ! tar -xzf "$TMP_ARCHIVE" -C "$TMP_EXTRACT" || [[ ! -s "$TMP_EXTRACT/deckpal" ]]; then
  show_error "解压安装包失败，请重试。"
  exit 1
fi

chmod +x "$TMP_EXTRACT/deckpal"
mv "$TMP_EXTRACT/deckpal" "$TARGET"
pkill -x deckpal 2>/dev/null || true
exec "$TARGET"

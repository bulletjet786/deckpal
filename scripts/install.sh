#!/usr/bin/env bash
set -euo pipefail

INSTALL_DIR="$HOME/.local/share/deckpal"
TARGET="$INSTALL_DIR/deckpal"
TMP="$INSTALL_DIR/deckpal.downloading"
RCF="$INSTALL_DIR/.dl.rc"
URL="https://deckpal.gamedev.tools/releases/latest/deckpal-linux"

mkdir -p "$INSTALL_DIR"
rm -f "$RCF"

cleanup() {
  rm -f "$RCF"
}
trap cleanup EXIT

if command -v zenity >/dev/null 2>&1 && [[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]]; then
  (
    echo "# 正在连接下载服务器..."
    curl -fL --connect-timeout 10 --retry 2 --progress-meter "$URL" -o "$TMP" 2>&1
    echo $? > "$RCF"
  ) | awk -v RS="\r|\n" '
    /^# / { print; fflush(); next }
    NF >= 12 && $1 ~ /^[0-9]+$/ && $2 != "0" {
      spd = $12
      if (spd ~ /^[0-9]+$/) {
        spd = int(spd / 1024) "K"
      }
      printf "# 正在下载最新版 Deck 搭子... %s%% (%s / %s · %s/s)\n%s\n", $1, $4, $2, spd, $1
      fflush()
    }
  ' | zenity --progress \
      --percentage=0 \
      --auto-close \
      --no-cancel \
      --title="Deck 搭子安装器" \
      --text="正在准备下载..." \
      --width=420 || true
  STATUS="$(cat "$RCF" 2>/dev/null || echo 1)"
else
  curl -fL --connect-timeout 10 --retry 2 --progress-bar "$URL" -o "$TMP"
  STATUS=$?
fi

if [[ "$STATUS" -ne 0 ]] || [[ ! -s "$TMP" ]]; then
  rm -f "$TMP"
  if command -v zenity >/dev/null 2>&1 && [[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]]; then
    zenity --error --title="Deck 搭子安装失败" --text="下载最新版 Deck 搭子失败，请检查网络连接后重试。" || true
  fi
  exit 1
fi

chmod +x "$TMP"
mv "$TMP" "$TARGET"
pkill -x deckpal 2>/dev/null || true
exec "$TARGET"

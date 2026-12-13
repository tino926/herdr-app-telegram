#!/usr/bin/env sh
# One-line installer for herdr-app-telegram on macOS and Linux.
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/tino926/herdr-app-telegram/main/scripts/install-herdr-app.sh | sh
set -eu

REPO="tino926/herdr-app-telegram"
BIN_DIR="${HOME}/.local/bin"
MOD_DIR="${HOME}/.config/herdr-app/mods/herdr-telegram"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

ASSET="herdr-app-tg_${OS}_${ARCH}"
TAG="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
if [ -z "$TAG" ]; then
  echo "Failed to resolve latest release tag for ${REPO}" >&2
  exit 1
fi

mkdir -p "$BIN_DIR" "$MOD_DIR"
echo "Downloading ${ASSET} (${TAG})..."
curl -fsSL "https://github.com/${REPO}/releases/download/${TAG}/${ASSET}" -o "${BIN_DIR}/herdr-app-tg"
chmod +x "${BIN_DIR}/herdr-app-tg"

echo "Installing Herdr App mod to ${MOD_DIR}..."
RAW="https://raw.githubusercontent.com/${REPO}/${TAG}/mod/herdr-telegram"
curl -fsSL "${RAW}/mod.json" -o "${MOD_DIR}/mod.json"
curl -fsSL "${RAW}/main.js" -o "${MOD_DIR}/main.js"

echo ""
echo "Installed herdr-app-tg (${TAG}) to ${BIN_DIR}/herdr-app-tg"
echo "Ensure ${BIN_DIR} is on your PATH, then run: herdr-app-tg setup"

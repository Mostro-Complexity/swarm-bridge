#!/usr/bin/env bash
# One-command verified installer for Swarm Bridge on Linux (x86-64).
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/Mostro-Complexity/swarm-bridge/main/scripts/install.sh | bash
#   curl -fsSL https://raw.githubusercontent.com/Mostro-Complexity/swarm-bridge/main/scripts/install.sh | bash -s -- --dry-run
#   curl -fsSL https://raw.githubusercontent.com/Mostro-Complexity/swarm-bridge/main/scripts/install.sh | bash -s -- --version v0.3.0
set -euo pipefail

REPO="${SWARM_BRIDGE_REPO:-Mostro-Complexity/swarm-bridge}"
API="${SWARM_BRIDGE_RELEASE_API:-https://api.github.com/repos/${REPO}}"
VERSION=""
PRERELEASE=0
INSTALL_ARGS=()

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version)
      VERSION="${2:?--version requires a value}"
      shift 2
      ;;
    --prerelease)
      PRERELEASE=1
      shift
      ;;
    -h|--help)
      sed -n '2,6p' "$0"
      exit 0
      ;;
    *)
      INSTALL_ARGS+=("$1")
      shift
      ;;
  esac
done

ARCH="$(uname -m)"
OS="$(uname -s)"
if [[ "$OS" != "Linux" ]]; then
  echo "Error: install.sh is for Linux x86-64 (detected $OS). On Windows, use scripts/install.ps1." >&2
  exit 1
fi
if [[ "$ARCH" != "x86_64" && "$ARCH" != "amd64" ]]; then
  echo "Error: prebuilt binaries currently support x86-64 (amd64) only (detected $ARCH)." >&2
  exit 1
fi

if [[ -z "$VERSION" ]]; then
  if [[ "$PRERELEASE" -eq 1 ]]; then
    URL="${API}/releases?per_page=10"
    VERSION="$(curl -fsSL "$URL" | grep -m1 '"tag_name"' | sed -E 's/.*"tag_name":\s*"([^"]+)".*/\1/')"
  else
    URL="${API}/releases/latest"
    VERSION="$(curl -fsSL "$URL" | grep -m1 '"tag_name"' | sed -E 's/.*"tag_name":\s*"([^"]+)".*/\1/')"
  fi
fi
VERSION="v${VERSION#v}"
if [[ ! "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "Error: could not resolve a valid release tag (got '$VERSION')." >&2
  exit 1
fi

ASSET="swarm-bridge-linux-amd64"
BASE_DL="https://github.com/${REPO}/releases/download/${VERSION}"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

echo "Downloading Swarm Bridge ${VERSION} (${ASSET})..."
curl -fsSL "${BASE_DL}/${ASSET}" -o "${TMP}/${ASSET}"
curl -fsSL "${BASE_DL}/SHA256SUMS.txt" -o "${TMP}/SHA256SUMS.txt"

echo "Verifying SHA-256 checksum..."
(
  cd "$TMP"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum --ignore-missing -c SHA256SUMS.txt
  elif command -v shasum >/dev/null 2>&1; then
    grep " ${ASSET}\$" SHA256SUMS.txt | shasum -a 256 -c -
  else
    echo "Error: neither sha256sum nor shasum found; refusing unverified binary." >&2
    exit 1
  fi
)

chmod +x "${TMP}/${ASSET}"
echo "Running ${ASSET} install ${INSTALL_ARGS[*]:-}..."
"${TMP}/${ASSET}" install "${INSTALL_ARGS[@]}"

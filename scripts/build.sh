#!/usr/bin/env bash
# 构建 Linux 版和内嵌了它的 Windows 版。
# 用法：
#   scripts/build.sh                # 自动检测 git 标签，否则使用源码里的默认版本号
#   VERSION=0.3.0 scripts/build.sh  # 显式注入版本号
set -euo pipefail
cd "$(dirname "$0")/.."

GO=${GO:-go}
command -v "$GO" >/dev/null 2>&1 || GO="$HOME/.local/go/bin/go"

MODULE="github.com/Mostro-Complexity/swarm-bridge"
VERSION="${VERSION:-}"
if [[ -z "$VERSION" ]]; then
  if TAG=$(git describe --tags --exact-match 2>/dev/null); then
    VERSION="${TAG#v}"
  elif TAG=$(git describe --tags --long --match 'v[0-9]*' 2>/dev/null); then
    # A build past a tag (v0.3.1-3-gabc) reports 0.3.1+3.gabc, so the panel does not offer 0.3.1 as an upgrade.
    [[ "$TAG" =~ ^v(.+)-([0-9]+)-(g[0-9a-f]+)$ ]] && VERSION="${BASH_REMATCH[1]}+${BASH_REMATCH[2]}.${BASH_REMATCH[3]}"
  fi
fi

LDFLAGS="-s -w"
if [[ -n "$VERSION" ]]; then
  LDFLAGS="$LDFLAGS -X ${MODULE}/internal/config.Version=${VERSION}"
  echo "Building swarm-bridge version ${VERSION}"
else
  echo "Building swarm-bridge (using default config.Version)"
fi

export CGO_ENABLED=0
mkdir -p dist internal/install/payload

# Windows icon + version info (generated COFF resource; no third-party tools needed).
if command -v python3 >/dev/null 2>&1; then
  NUMERIC="${VERSION%%+*}"
  python3 scripts/gen_winres.py docs/assets/icon.ico "${NUMERIC:-0.0.0}"
fi

for arch in amd64; do
  GOOS=linux GOARCH="$arch" "$GO" build -trimpath -ldflags="$LDFLAGS" -o "dist/swarm-bridge-linux-$arch" ./cmd/swarm-bridge
  cp "dist/swarm-bridge-linux-$arch" internal/install/payload/swarm-bridge-linux
  GOOS=windows GOARCH="$arch" "$GO" build -trimpath -ldflags="$LDFLAGS" -tags embedlinux -o "dist/swarm-bridge-windows-$arch.exe" ./cmd/swarm-bridge
done

ls -lh dist

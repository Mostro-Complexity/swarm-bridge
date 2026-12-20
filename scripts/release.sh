#!/usr/bin/env bash
# 按三位版本号规则（X.Y.Z）计算并打发布标签，推送后由 GitHub Actions 自动构建发布：
#   - 默认（release / patch）：仅递增最后一位（如 0.3.0 -> 0.3.1 -> 0.3.2），发布为正式版
#   - 预发布（test / pre）：   基于下一个最后一位加预发布后缀（如 0.3.1-rc.1），发布为 Pre-release
#   - 手动指定：               scripts/release.sh 0.3.1 或 scripts/release.sh v0.3.1-rc.1
#
# 用法：
#   scripts/release.sh [--push] [release|patch|test|X.Y.Z|X.Y.Z-suffix]
set -euo pipefail
cd "$(dirname "$0")/.."

PUSH=0
MODE="release"
for arg in "$@"; do
  case "$arg" in
    --push) PUSH=1 ;;
    -h|--help)
      sed -n '2,9p' "$0"
      exit 0
      ;;
    *) MODE="$arg" ;;
  esac
done

if [[ -n "$(git status --porcelain)" ]]; then
  echo "Error: working tree is not clean. Commit or stash changes first." >&2
  exit 1
fi

LATEST=$(git tag -l 'v[0-9]*.[0-9]*.[0-9]*' --sort=-v:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -n 1 || true)
if [[ -z "$LATEST" ]]; then
  CUR_X=0; CUR_Y=3; CUR_Z=0
else
  VER="${LATEST#v}"
  IFS='.' read -r CUR_X CUR_Y CUR_Z <<< "$VER"
fi

case "$MODE" in
  release|patch)
    if [[ -z "$LATEST" ]]; then
      NEXT="0.3.1"
    else
      NEXT="${CUR_X}.${CUR_Y}.$((CUR_Z + 1))"
    fi
    ;;
  test|pre)
    BASE_NEXT="${CUR_X}.${CUR_Y}.$((CUR_Z + 1))"
    N=1
    while git rev-parse "v${BASE_NEXT}-rc.${N}" >/dev/null 2>&1; do
      N=$((N + 1))
    done
    NEXT="${BASE_NEXT}-rc.${N}"
    ;;
  *)
    NEXT="${MODE#v}"
    if [[ ! "$NEXT" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
      echo "Error: invalid version '$MODE'. Expected X.Y.Z or X.Y.Z-suffix (e.g. 0.3.1 or 0.3.1-rc.1)." >&2
      exit 1
    fi
    ;;
esac

TAG="v${NEXT}"
KIND="stable release"
if [[ "$NEXT" == *-* ]]; then
  KIND="pre-release (test build)"
fi

if git rev-parse "$TAG" >/dev/null 2>&1; then
  echo "Error: tag $TAG already exists." >&2
  exit 1
fi

echo "Latest stable tag : ${LATEST:-<none>}"
echo "Next tag          : ${TAG} (${KIND})"

git tag -a "$TAG" -m "Release ${TAG}"
echo "Created annotated tag ${TAG}."

if [[ "$PUSH" -eq 1 ]]; then
  git push origin "$TAG"
  echo "Pushed ${TAG} to origin. GitHub Actions will build and publish the ${KIND}."
else
  echo "Run 'git push origin ${TAG}' to trigger the automated GitHub Release workflow."
fi

#!/usr/bin/env bash
# 按三位版本号规则（X.Y.Z）计算并打发布标签，推送后由 GitHub Actions 自动构建发布：
#   - 默认（release）：递增第二位（如 0.2.0 -> 0.3.0），Z 归零，发布为正式版
#   - 测试（test）：   递增第三位（如 0.2.0 -> 0.2.1），Z != 0，发布为预发布（Pre-release）
#   - 手动指定：       scripts/release.sh 0.3.0 或 scripts/release.sh v0.3.1
#
# 用法：
#   scripts/release.sh [--push] [release|test|X.Y.Z]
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

LATEST=$(git tag -l 'v[0-9]*.[0-9]*.[0-9]*' --sort=-v:refname | head -n 1 || true)
if [[ -z "$LATEST" ]]; then
  CUR_X=0; CUR_Y=2; CUR_Z=0
else
  VER="${LATEST#v}"
  IFS='.' read -r CUR_X CUR_Y CUR_Z <<< "$VER"
fi

case "$MODE" in
  release)
    if [[ -z "$LATEST" ]]; then
      NEXT="0.2.0"
    else
      NEXT="${CUR_X}.$((CUR_Y + 1)).0"
    fi
    ;;
  test)
    if [[ -z "$LATEST" ]]; then
      NEXT="0.2.1"
    else
      NEXT="${CUR_X}.${CUR_Y}.$((CUR_Z + 1))"
    fi
    ;;
  *)
    NEXT="${MODE#v}"
    if [[ ! "$NEXT" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
      echo "Error: invalid version '$MODE'. Expected X.Y.Z (e.g. 0.3.0 or 0.3.1)." >&2
      exit 1
    fi
    ;;
esac

TAG="v${NEXT}"
IFS='.' read -r NX NY NZ <<< "$NEXT"
KIND="stable release"
if [[ "$NZ" != "0" ]]; then
  KIND="pre-release (test build)"
fi

if git rev-parse "$TAG" >/dev/null 2>&1; then
  echo "Error: tag $TAG already exists." >&2
  exit 1
fi

echo "Latest tag : ${LATEST:-<none>}"
echo "Next tag   : ${TAG} (${KIND})"

git tag -a "$TAG" -m "Release ${TAG}"
echo "Created annotated tag ${TAG}."

if [[ "$PUSH" -eq 1 ]]; then
  git push origin "$TAG"
  echo "Pushed ${TAG} to origin. GitHub Actions will build and publish the ${KIND}."
else
  echo "Run 'git push origin ${TAG}' to trigger the automated GitHub Release workflow."
fi

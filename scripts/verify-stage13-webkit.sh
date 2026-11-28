#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ -z "${CINESAIL_TEST_BIN:-}" && "${SKIP_BUILD:-0}" != 1 ]]; then
  BUILD_OUTPUT=dist/cinesail-linux-amd64 GOOS=linux GOARCH=amd64 bash scripts/build.sh
fi
binary="${CINESAIL_TEST_BIN:-dist/cinesail-linux-amd64}"
if [[ -z "${CINESAIL_TEST_BIN:-}" && ! -f "$binary" && "$(go env GOHOSTOS)/$(go env GOHOSTARCH)" == linux/amd64 ]]; then
  binary=dist/cinesail
fi
[[ -f "$binary" ]] || { echo "没有找到待测 Linux amd64 程序：$binary" >&2; exit 1; }
mkdir -p dist/stage13-tools
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o dist/stage13-tools/packplugin-linux-amd64 ./tools/packplugin
docker build --platform linux/amd64 -t cinesail-stage13-webkit:local -f tools/stage13/browser.Dockerfile tools/stage13
root="$(pwd -W 2>/dev/null || pwd)"
if command -v cygpath >/dev/null; then binary="$(cygpath -aw "$binary")"; else binary="$(realpath "$binary")"; fi
network="$(docker network create --internal "cinesail-stage13-webkit-$$-$RANDOM")"
trap 'docker network rm "$network" >/dev/null' EXIT
MSYS_NO_PATHCONV=1 docker run --rm --platform linux/amd64 --network "$network" --shm-size 1g \
  --mount "type=bind,source=$root/tools/stage13,target=/repo/tools/stage13,readonly" \
  --mount "type=bind,source=$root/web/src/i18n/locales/zh-CN,target=/repo/web/src/i18n/locales/zh-CN,readonly" \
  --mount "type=bind,source=$root/plugins/examples/player-skip,target=/repo/plugins/examples/player-skip,readonly" \
  --mount "type=bind,source=$root/dist/stage13-tools/packplugin-linux-amd64,target=/packplugin,readonly" \
  --mount "type=bind,source=$binary,target=/candidate,readonly" \
  -w /repo -e CINESAIL_TEST_BIN=/candidate -e CINESAIL_TEST_PACKPLUGIN=/packplugin \
  cinesail-stage13-webkit:local node tools/stage13/browser.mjs webkit

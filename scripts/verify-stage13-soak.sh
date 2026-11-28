#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ $# != 1 || ( $1 != --smoke && $1 != --24h ) ]]; then
  echo '用法：bash scripts/verify-stage13-soak.sh --smoke（短演练）或 --24h（约好连续开机时段后运行）' >&2
  exit 2
fi

tmp=$(cd "${TMPDIR:-/tmp}" && pwd -P)
case "$tmp/" in "$(pwd -P)/"*) echo '请将 TMPDIR 设在项目文件夹之外。' >&2; exit 2;; esac
run=$(mktemp -d "$tmp/cinesail-soak-XXXXXX")
mkdir "$run/suite" "$run/report"
hostdir=$(cd "$run" && (pwd -W 2>/dev/null || pwd -P))
echo "测试程序副本和报告：$hostdir"
echo '只使用隔离的 Linux 容器和自制样片；不会改动电脑的休眠设置。'
if command -v cygpath >/dev/null; then export MSYS2_ARG_CONV_EXCL='*'; fi
if [[ $(docker info --format '{{.OSType}}') != linux ]]; then echo '需要正在运行的 Linux Docker。' >&2; exit 1; fi

version=${VERSION:-0.1.0-local.$(git rev-parse --short HEAD)}
{ cat Dockerfile; printf '\nRUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends python3 && rm -rf /var/lib/apt/lists/*\n'; } |
  docker build --iidfile "$hostdir/image-id" --build-arg "VERSION=$version" -f - .
image=$(cat "$run/image-id")
cp tools/stage13/{soak.py,test_soak.py} "$run/suite/"
docker run --rm --network none --entrypoint /usr/bin/python3 --mount "type=bind,src=$hostdir/suite,dst=/suite,readonly" \
  "$image" -B -m unittest discover -s /suite -p test_soak.py
container=''
cleanup() { if [[ -n $container ]]; then docker rm -fv "$container" >/dev/null 2>&1 || :; fi; }
trap cleanup EXIT
trap 'exit 130' INT TERM
container=$(docker create --network none --cpus 2 --memory 1g --init --entrypoint /usr/bin/python3 \
  --mount "type=bind,src=$hostdir/suite,dst=/suite,readonly" --mount "type=bind,src=$hostdir/report,dst=/report" \
  "$image" -u /suite/soak.py "$1")
docker cp "$container:/usr/local/bin/cinesail" "$hostdir/suite/cinesail"
chmod +x "$run/suite/cinesail"
docker start -a "$container"
code=$(docker inspect --format '{{.State.ExitCode}}' "$container")
exit "$code"

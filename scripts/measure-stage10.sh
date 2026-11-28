#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mode="${1:-}"
case "$mode" in
  scale|startup|multi|low|assets) ;;
  *) echo '用法：bash scripts/measure-stage10.sh scale|startup|multi|low|assets（浏览器测量需通过 CHROME 指定 Chrome 或 Edge 路径）' >&2; exit 2 ;;
esac
if [ "$mode" != scale ] && [ -z "${CHROME:-}" ]; then echo '请设置 CHROME 为浏览器可执行文件路径。' >&2; exit 2; fi
mkdir -p data
run="$(mktemp -d data/stage10-XXXXXX)"
name="cinesail-bench-$(node -p 'crypto.randomUUID()')"
tools="$(cd "$run" && (pwd -W 2>/dev/null || pwd))"
tests="$(cd tools/stage10 && (pwd -W 2>/dev/null || pwd))"
export MSYS_NO_PATHCONV=1
image="${CINESAIL_BENCH_IMAGE:-cinesail-stage10-test:local}"
if ! docker image inspect "$image" >/dev/null 2>&1; then
  if [ -n "${CINESAIL_BENCH_IMAGE:-}" ]; then echo "找不到测试镜像：$image" >&2; exit 1; fi
  docker build -t "$image" - <<'DOCKER'
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg python3 && rm -rf /var/lib/apt/lists/*
DOCKER
fi
if [ "${SKIP_WEB:-0}" != 1 ]; then
  (cd web && { [ -d node_modules ] || npm ci --no-fund --no-audit; } && npm run build)
fi
if [ ! -f internal/webui/dist/index.html ]; then echo '找不到内嵌前端，请先构建。' >&2; exit 1; fi
arch="$(docker version --format '{{.Server.Arch}}')"
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags '-s -w' -o "$run/cinesail" ./cmd/cinesail
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -o "$run/genlibrary" ./tools/genlibrary
docker volume create "$name" >/dev/null
cleanup() {
  docker stop -t 10 "$name" >/dev/null 2>&1 || true
  docker logs "$name" >"$run/server.log" 2>&1 || true
  docker rm "$name" >/dev/null 2>&1 || true
  docker volume rm "$name" >/dev/null 2>&1 || true
}
trap cleanup EXIT
trap 'exit 130' INT TERM
common=(-v "$tools:/tools:ro" -v "$tests:/suite:ro")
affinity=()
if [ -n "${CINESAIL_BENCH_CPUSET:-}" ]; then affinity=(--cpuset-cpus "$CINESAIL_BENCH_CPUSET"); fi
if [ "$mode" = scale ]; then
  docker run --rm "${common[@]}" -v "$name:/work" "$image" /tools/genlibrary --output /work/scale
else
  docker run --rm "${common[@]}" -v "$name:/work" "$image" sh /suite/play-fixtures.sh /work/play
fi
cpu=4; memory=4g
if [ "$mode" = low ]; then cpu=2; memory=1g; fi
docker run -d --name "$name" --cpus "$cpu" --memory "$memory" "${affinity[@]}" "${common[@]}" -v "$name:/media:ro" \
  -p '127.0.0.1::7245' "$image" /tools/cinesail --data /db >/dev/null
url="http://$(docker port "$name" 7245/tcp | head -1)"
for _ in $(seq 1 100); do if curl -sf "$url/api/health" >/dev/null; then break; fi; sleep .1; done
curl -sf "$url/api/health" >/dev/null
export CINESAIL_BENCH_PASSWORD="$(node -p 'crypto.randomUUID()')"
echo "测量 $mode（$cpu 核 / $memory）：结果与服务日志保留在 $run，不使用现有站点。"
if [ "$mode" = scale ]; then
  docker exec -e CINESAIL_BENCH_PASSWORD "$name" python3 /suite/scale.py --setup | tee "$run/results.txt"
  docker logs "$name" 2>&1 | node tools/stage10/request-times.mjs | tee -a "$run/results.txt"
  docker exec "$name" /tools/cinesail backup /tmp/scale.db --data /db >/dev/null
  docker cp "$name:/tmp/scale.db" "$tools/scale.db"
  echo "万文件测试片库的一致备份：$run/scale.db（供独立冷启动复验）"
else
  docker exec -e CINESAIL_BENCH_PASSWORD "$name" python3 /suite/scale.py --play --root /media/play
  node tools/stage10/browser.mjs "$url" "$mode" | tee "$run/results.txt"
  docker exec "$name" sh -ec 'test -z "$(ls -A /db/cache/transcode)"; ! grep -xE "ffmpeg|ffprobe" /proc/[0-9]*/comm'
fi

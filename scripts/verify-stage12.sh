#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ $# -gt 1 || ( $# == 1 && $1 != --check ) ]]; then
  echo '用法：bash scripts/verify-stage12.sh [--check]' >&2; exit 2
fi
if command -v cygpath >/dev/null; then export MSYS2_ARG_CONV_EXCL='*'; fi
if ! docker info >/dev/null 2>&1; then
  echo '未找到正在运行的 Docker。请先启动 Docker Desktop（Linux 容器）或 Linux Docker Engine。' >&2; exit 1
fi

echo '正在本地构建影帆；不下载已发布的影帆镜像，也不使用你的片库。'
docker build -t cinesail:local .
image=$(docker image inspect -f '{{.Id}}' cinesail:local)
media=$(docker volume create --label org.cinesail.purpose=stage12-preview)
container=''
cleanup() {
  if [[ $container ]]; then docker stop "$container" >/dev/null || :; fi
  docker volume rm "$media" >/dev/null || :
}
trap cleanup EXIT
trap 'exit 130' INT TERM

docker run --rm --network none --mount "type=volume,src=$media,dst=/media" \
  --entrypoint /usr/lib/jellyfin-ffmpeg/ffmpeg "$image" -nostdin -hide_banner -loglevel error \
  -f lavfi -i 'testsrc2=size=640x360:rate=24' -f lavfi -i 'sine=frequency=440' -t 20 \
  -c:v libx264 -pix_fmt yuv420p -c:a aac -movflags +faststart '/media/Sails (2026).mp4'
container=$(docker run --rm -d --label org.cinesail.purpose=stage12-preview -p 127.0.0.1::7245 \
  --mount "type=volume,src=$media,dst=/media,readonly" "$image")
for attempt in {1..30}; do
  if docker exec "$container" cinesail health >/dev/null 2>&1; then break; fi
  sleep 1
done
if ! docker exec "$container" cinesail health; then docker logs "$container"; exit 1; fi
address=$(docker port "$container" 7245/tcp)
printf '\n打开 http://%s 。只有本机可访问，没有预设账户。\n' "$address"
echo '创建管理员，首个分类选「电影」，文件夹填 /media。进入首页，播放 Sails；应能看到彩色画面、听到声音。'
echo '这是一次性演练，结束后会删除本次账户、数据和样片。正式部署请照 README 保留数据目录。'
if [[ ${1:-} != --check ]]; then
  printf '体验完在这个终端按回车结束：'; IFS= read -r || :
fi

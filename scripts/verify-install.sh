#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
program=${1:-dist/cinesail-linux-amd64}
if [[ ! -f $program ]]; then printf '先构建 Linux amd64 程序 / Build the Linux amd64 binary first: %s\n' "$program" >&2; exit 1; fi
if command -v cygpath >/dev/null; then program=$(cygpath -am "$program"); export MSYS2_ARG_CONV_EXCL='*'; fi
bases=(debian:trixie-slim ubuntu:24.04)
if [[ ${2:-} ]]; then bases=("$2"); fi
container=''
cleanup() { if [[ $container ]]; then docker rm -f "$container" >/dev/null; fi; }
trap cleanup EXIT
for base in "${bases[@]}"; do
  case $base in debian:trixie-slim|ubuntu:24.04) ;; *) printf 'Unsupported test image: %s\n' "$base" >&2; exit 1 ;; esac
  image=$(docker build -q --platform linux/amd64 --build-arg BASE="$base" - <<'DOCKER'
ARG BASE
FROM ${BASE}
RUN apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -qy --no-install-recommends systemd systemd-sysv dbus curl ca-certificates python3 && rm -rf /var/lib/apt/lists/*
DOCKER
  )
  container=$(docker run -d --platform linux/amd64 --privileged --cgroupns private --tmpfs /run --tmpfs /tmp --stop-signal SIGRTMIN+3 -e container=docker "$image" /sbin/init)
  for _ in {1..30}; do if docker exec "$container" systemctl show --property=Version --value >/dev/null 2>&1; then break; fi; sleep 1; done
  docker exec "$container" touch /run/cinesail-stage12-test
  docker cp "$program" "$container:/root/cinesail"
  docker cp deploy/install.sh "$container:/root/install.sh"
  docker cp deploy/cinesail.service "$container:/root/cinesail.service"
  docker cp scripts/tests/install-lifecycle.sh "$container:/root/verify.sh"
  if ! docker exec "$container" bash /root/verify.sh; then
    docker exec "$container" journalctl --no-pager -u cinesail.service -n 35 >&2 || :; exit 1
  fi
  cleanup; container=''; printf '安装、播放、回滚、卸载均通过 / PASS: %s\n' "$base"
done

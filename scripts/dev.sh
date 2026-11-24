#!/usr/bin/env bash
# 启动开发环境：后端（7245 端口）+ 前端热更新（5173 端口）。
# 在 Git Bash、WSL、Linux、macOS 中都可运行。按 Ctrl+C 同时停止两者。
#
# 开发时请打开前端的地址 http://localhost:5173 ：改动前端源码页面会即时更新，
# 对 /api 的请求会自动转给后端。改动后端（Go）代码后需要重新运行本脚本。
set -euo pipefail
cd "$(dirname "$0")/.."

bin="bin/cinesail-dev"
if [ "$(go env GOHOSTOS)" = "windows" ]; then bin="$bin.exe"; fi

echo "==> 构建后端"
mkdir -p bin
go build -o "$bin" ./cmd/cinesail

if [ ! -d web/node_modules ]; then
  echo "==> 安装前端依赖"
  (cd web && npm ci --no-fund --no-audit)
fi

echo "==> 启动后端 http://localhost:7245"
"$bin" serve --data ./data --log-level debug &
backend=$!

cleanup() {
  kill "$backend" 2>/dev/null || true
  wait "$backend" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

echo "==> 启动前端 http://localhost:5173"
cd web
npm run dev

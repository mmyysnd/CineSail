#!/usr/bin/env bash
# 构建单文件程序（含内嵌前端）。在 Git Bash、WSL、Linux、macOS 中都可运行。
#
# 用法：
#   scripts/build.sh                             为当前系统构建 → dist/cinesail（Windows 上是 cinesail.exe）
#   GOOS=linux GOARCH=arm64 scripts/build.sh     交叉编译 → dist/cinesail-linux-arm64
#   VERSION=0.1.0 scripts/build.sh               指定版本号（默认取自 Git）
#   SKIP_WEB=1 scripts/build.sh                  跳过前端构建，直接使用已有的构建产物
#   BUILD_OUTPUT=/tmp/cinesail scripts/build.sh  指定输出路径（打发布包时使用）
set -euo pipefail
cd "$(dirname "$0")/.."

if [ -z "${VERSION:-}" ]; then
  VERSION="$(git describe --tags --always --dirty 2>/dev/null || true)"
  VERSION="${VERSION#v}"
  # 还没有打过版本标签时，git describe 只给出提交号，补成合法的开发版本号。
  case "$VERSION" in
    "") VERSION="0.0.0-dev" ;;
    [0-9]*.[0-9]*.[0-9]*) ;;
    *) VERSION="0.0.0-dev+$VERSION" ;;
  esac
fi

if [ "${SKIP_WEB:-}" != "1" ]; then
  echo "==> 构建前端"
  (
    cd web
    if [ ! -d node_modules ]; then npm ci --no-fund --no-audit; fi
    npm run build
  )
fi
if [ ! -f internal/webui/dist/index.html ]; then
  echo "错误：没有找到前端构建产物 internal/webui/dist/index.html" >&2
  exit 1
fi

host_os="$(go env GOHOSTOS)"
host_arch="$(go env GOHOSTARCH)"
os="${GOOS:-$host_os}"
arch="${GOARCH:-$host_arch}"
bash scripts/collect-notices.sh "$os" "$arch"

out="dist/cinesail"
if [ "$os" != "$host_os" ] || [ "$arch" != "$host_arch" ]; then
  out="dist/cinesail-$os-$arch"
fi
if [ "$os" = "windows" ]; then out="$out.exe"; fi
out="${BUILD_OUTPUT:-$out}"

echo "==> 构建程序 $VERSION ($os/$arch)"
mkdir -p "$(dirname "$out")"
CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
  -ldflags "-s -w -X github.com/mmyysnd/CineSail/internal/app.Version=$VERSION" \
  -o "$out" ./cmd/cinesail

echo "==> 完成：$out"

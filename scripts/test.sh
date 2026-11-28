#!/usr/bin/env bash
# 运行全部测试：后端静态检查与测试 → 前端类型检查、代码规范、文案检查、单元测试。
# 在 Git Bash、WSL、Linux、macOS 中都可运行。端到端测试不在这里（需要先构建并启动程序）。
set -euo pipefail
cd "$(dirname "$0")/.."

# 与 .github/workflows/ci.yml 保持一致。
STATICCHECK_VERSION="v0.8.2"

echo "==> 后端：格式检查"
unformatted="$(gofmt -l cmd internal tools)"
if [ -n "$unformatted" ]; then
  echo "以下文件需要用 gofmt 格式化：" >&2
  echo "$unformatted" >&2
  exit 1
fi

echo "==> 后端：go vet"
go vet ./...

echo "==> 后端：staticcheck"
go run "honnef.co/go/tools/cmd/staticcheck@$STATICCHECK_VERSION" ./...

echo "==> 后端：测试"
go test ./...

echo "==> 部署：安装参数、发布标签与更新记录"
bash scripts/test-install.sh
node --test scripts/tests/release.test.mjs

cd web
if [ ! -d node_modules ]; then
  echo "==> 前端：安装依赖"
  npm ci --no-fund --no-audit
fi

echo "==> 前端：类型检查"
npm run --silent typecheck

echo "==> 前端：代码规范"
npm run --silent lint
npm run --silent format:check

echo "==> 前端：文案检查"
npm run --silent i18n:check

echo "==> 前端：单元测试"
npm run --silent test

echo "==> 全部通过"

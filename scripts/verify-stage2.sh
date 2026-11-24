#!/usr/bin/env bash
# 每次使用新数据目录验证初始化与账户，不影响原有数据。
set -euo pipefail
cd "$(dirname "$0")/.."
scripts/build.sh
mkdir -p data
verify_data="$(mktemp -d ./data/stage2-XXXXXX)"
program="./dist/cinesail"
if [ -f ./dist/cinesail.exe ]; then program="./dist/cinesail.exe"; fi
echo "验证地址：http://localhost:7246"
echo "本次数据目录：$verify_data"
echo "完成后按 Ctrl+C 停止。再次运行本脚本会使用另一个全新目录。"
exec "$program" --host 127.0.0.1 --port 7246 --data "$verify_data"

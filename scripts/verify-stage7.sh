#!/usr/bin/env bash
# 在独立的数据目录中验证四种播放方式；可用参数与阶段 6 相同。
set -euo pipefail
cd "$(dirname "$0")/.."
export CINESAIL_VERIFY_STAGE=7
exec bash scripts/verify-stage6.sh "$@"

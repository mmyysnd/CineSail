#!/usr/bin/env bash
# 阶段 8 验证：一条命令备好演示片库、管理员账户和一个普通用户，打开就能看管理后台。
# "纪录片"这个分类故意没有建，留给主人在后台亲手新建一次；可用参数与阶段 6 相同：
#
#   bash scripts/verify-stage8.sh            需要登录才能浏览和播放
#   bash scripts/verify-stage8.sh --guest    允许不登录浏览和播放（访客观看）
#
# 可选环境变量：SKIP_BUILD=1 跳过构建；PORT 改端口（默认 7246）；HOST=0.0.0.0 让手机也能打开。
set -euo pipefail
cd "$(dirname "$0")/.."
export CINESAIL_VERIFY_STAGE=8
exec bash scripts/verify-stage6.sh "$@"

#!/usr/bin/env bash
# 阶段 9 验证：一条命令备好演示片库和管理员账户，打开就能看管理后台的“用户”与“设置”。
# 普通用户故意没有建，留给主人在后台亲手新建一次；演示片库里有一部需要视频转码的“旧胶片”。
# 可用参数与阶段 6 相同：
#
#   bash scripts/verify-stage9.sh            需要登录才能浏览和播放（访客观看在后台的用户页里开关）
#   bash scripts/verify-stage9.sh --guest    一开始就允许不登录浏览和播放
#
# 可选环境变量：SKIP_BUILD=1 跳过构建；PORT 改端口（默认 7246）；HOST=0.0.0.0 让手机也能打开。
set -euo pipefail
cd "$(dirname "$0")/.."
export CINESAIL_VERIFY_STAGE=9
exec bash scripts/verify-stage6.sh "$@"

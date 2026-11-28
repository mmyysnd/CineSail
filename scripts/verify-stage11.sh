#!/usr/bin/env bash
# 阶段 11 验证：一条命令备好演示片库、管理员账户和三个打包好的示例插件，打开就能试插件系统。
# 演示片库里另有三部没有简介和海报的电影（等资料插件来补）和一部 demo:// 地址的影片（等解析插件来放）。
# 可用参数与阶段 6 相同：
#
#   bash scripts/verify-stage11.sh            需要登录才能浏览和播放
#   bash scripts/verify-stage11.sh --guest    一开始就允许不登录浏览和播放
#
# 可选环境变量：SKIP_BUILD=1 跳过构建；PORT 改端口（默认 7246）；REMOTE_PORT 改"远端地址"的端口（默认 7247）；
# HOST=0.0.0.0 让手机也能打开。
set -euo pipefail
cd "$(dirname "$0")/.."
export CINESAIL_VERIFY_STAGE=11
exec bash scripts/verify-stage6.sh "$@"

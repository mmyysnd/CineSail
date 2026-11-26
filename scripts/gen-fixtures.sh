#!/usr/bin/env bash
# 用 FFmpeg 测试信号生成素材和演示片库；不需要下载影片。
# 默认生成完整素材；--quick 先生成阶段 3 演示所需的小片段。
# --showcase 只生成看界面用的演示片库（testdata/showcase：虚构的电影、剧集、纪录片与视频，带海报和演员）。
# --playdemo 只生成试播放器用的演示片库（testdata/playdemo：一部带字幕的长电影、两集短剧、一个需要转码的老格式、
#   一个远端 .strm；--remote-base http://地址 指定 .strm 指向哪里，由 scripts/verify-stage6.sh 自动传入）。
# --output /path/to/testdata 可放到独立目录。已有的素材保留，不重复编码。
set -euo pipefail
cd "$(dirname "$0")/.."
go run ./tools/genfixtures "$@"

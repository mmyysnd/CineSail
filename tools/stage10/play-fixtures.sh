#!/bin/sh
set -eu
root="${1:?输出目录}"
mkdir "$root"
temp="$(mktemp -d)"
ffmpeg -nostdin -v error -f lavfi -i 'testsrc2=s=1920x1080:r=24' -f lavfi -i 'sine=frequency=240:sample_rate=48000' \
  -t 8 -c:v libx264 -preset veryfast -threads 3 -g 48 -pix_fmt yuv420p -crf 24 -c:a aac -ac 2 "$temp/direct.mp4"
ffmpeg -nostdin -v error -stream_loop -1 -i "$temp/direct.mp4" -t 630 -c copy -movflags +faststart "$root/Direct.mp4"
ffmpeg -nostdin -v error -i "$root/Direct.mp4" -c copy "$root/Remux.mkv"
ffmpeg -nostdin -v error -i "$temp/direct.mp4" -c:v mpeg4 -q:v 8 -threads 3 -c:a mp3 "$temp/transcode.avi"
ffmpeg -nostdin -v error -stream_loop -1 -i "$temp/transcode.avi" -t 630 -c copy "$root/Transcode.avi"

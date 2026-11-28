#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export LC_ALL=C
shopt -s nullglob
output=internal/webui/dist/licenses
[[ -s $output/frontend.txt ]] || { echo 'Missing frontend license notices; rebuild without SKIP_WEB=1.' >&2; exit 1; }

notices() {
  local label=$1 directory=$2 file found=0
  for file in "$directory"/LICENSE* "$directory"/LICENCE* "$directory"/COPYING* "$directory"/NOTICE* "$directory"/PATENTS; do
    [[ -f $file ]] || continue
    printf '\n## %s — %s\n\n' "$label" "${file##*/}"
    cat "$file"
    printf '\n'
    found=1
  done
  [[ $found == 1 ]] || { echo "Missing license for $label" >&2; return 1; }
}

modules=$(CGO_ENABLED=0 GOOS="$1" GOARCH="$2" go list -deps -f '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}} {{.Module.Version}}|{{.Module.Dir}}{{end}}{{end}}' ./cmd/cinesail | sort -u)
goroot=$(go env GOROOT)
{
  notices "Go $(go env GOVERSION)" "$goroot"
  for directory in "$goroot"/src/vendor/golang.org/x/*; do
    if [[ -f $directory/LICENSE ]]; then notices "Go: golang.org/x/${directory##*/}" "$directory"; fi
  done
  while IFS='|' read -r label directory; do
    if [[ $label ]]; then notices "$label" "$directory"; fi
  done <<< "$modules"
} > "$output/native.txt"
cp LICENSE "$output/CineSail.txt"
cp tools/genpinyin/pinyin-data-LICENSE "$output/pinyin-data-LICENSE.txt"

#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

version="${1:?Usage: bash scripts/package-release.sh VERSION [output-directory]}"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || exit 1
mkdir -p "${2:-dist/release}"
output="$(cd "${2:-dist/release}" && pwd)"
stage="$(mktemp -d)"
trap 'rm -f "$stage/cinesail" "$stage/cinesail.service" "$stage/LICENSE" "$stage/release.tar"; rmdir "$stage"' EXIT
cp LICENSE deploy/cinesail.service "$stage/"
archives=()
skip_web="${SKIP_WEB:-0}"
for arch in amd64 arm64; do
  VERSION="$version" SKIP_WEB="$skip_web" GOOS=linux GOARCH="$arch" BUILD_OUTPUT="$stage/cinesail" bash scripts/build.sh
  skip_web=1
  archive="cinesail-$version-linux-$arch.tar.gz"
  tar -C "$stage" --owner=0 --group=0 --numeric-owner --mode=0755 -cf "$stage/release.tar" cinesail
  tar -C "$stage" --owner=0 --group=0 --numeric-owner --mode=0644 -rf "$stage/release.tar" cinesail.service LICENSE
  tar -C internal/webui/dist --owner=0 --group=0 --numeric-owner --mode='u=rwX,go=rX' -rf "$stage/release.tar" licenses
  gzip -nc "$stage/release.tar" > "$output/$archive"
  archives+=("$archive")
done
cd "$output"
sha256sum "${archives[@]}" > SHA256SUMS
sha256sum -c SHA256SUMS

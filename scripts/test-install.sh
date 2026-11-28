#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
bash -n deploy/install.sh
[[ $(bash deploy/install.sh --help) == *'--package-dir'* ]]
[[ $(bash -s -- --help < deploy/install.sh) == *'--package-dir'* ]]
source deploy/install.sh

reject() {
  if ( "$@" ) >/dev/null 2>&1; then printf 'unexpected success: %s\n' "$*" >&2; exit 1; fi
}
reject parse_options --invalid
reject parse_options --port
reject parse_options --purge
reject parse_options --uninstall --data /srv/data
reject parse_options --uninstall --update
reject parse_options --package-dir /tmp/release
reject parse_options --package-dir /tmp/release --version 1.0.0 --from-source
(parse_options --update --package-dir /tmp/release --version v0.1.0-rc.1; validate_version; [[ $version == 0.1.0-rc.1 ]])
for version in latest 1.0 '0.1.0/other' '-1.0.0' 1.2.0-rc.01 01.2.0; do reject validate_version; done
for version in 1.2.3-nightly--test 1.0.0-x- 0.0.0-rc.0; do validate_version; done
for port in 0 010 65536 -1 bad; do reject validate_port; done
for port in 1 7245 65535; do validate_port; done
for data in / /var/lib /home/user/data /tmp/cinesail /srv/../etc/cinesail; do reject validate_data; done

work=$(mktemp -d); trap 'rm -rf -- "$work"' EXIT
packages="$work/release"; mkdir "$packages" "$work/input"
version=0.1.0-test arch=amd64
archive=cinesail-$version-linux-$arch.tar.gz
printf 'program\n' > "$work/input/cinesail"; cp deploy/cinesail.service "$work/input/"
tar -czf "$packages/$archive" -C "$work/input" cinesail cinesail.service
if ! command -v sha256sum >/dev/null; then sha256sum() { shasum -a 256 "$@"; }; fi
(cd "$packages"; sha256sum "$archive") > "$packages/SHA256SUMS"
release_files
cmp "$work/cinesail" "$work/input/cinesail"; cmp "$work/cinesail.service" deploy/cinesail.service
printf '\n' >> "$packages/$archive"; reject release_files
printf 'Linux installer rules and archive checks: OK\n'

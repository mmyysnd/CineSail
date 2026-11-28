#!/usr/bin/env bash
set -euo pipefail

repo=https://github.com/mmyysnd/CineSail
app=/opt/cinesail
conf=/etc/cinesail
unit=/etc/systemd/system/cinesail.service
link=/usr/local/bin/cinesail
data='' port='' version='' packages='' work=''
action=install source_build=0 skip_ffmpeg=0 purge=0
rollback=0 switched=0 previously_running=0 previously_enabled=0

say() { printf '==> %s\n' "$*" >&2; }
die() { say "$*"; exit 1; }
usage() {
  cat <<'HELP'
CineSail · 影帆 — Linux / systemd
bash install.sh [--update | --uninstall [--purge]] [options]
  --version VERSION   指定发行版本 / Pin a release (e.g. v0.1.0)
  --port PORT         首次安装的端口 / Initial port (7245)
  --data DIRECTORY    首次安装的专用空目录 / Initial empty data directory (/var/lib/cinesail)
  --from-source       从对应标签编译 / Build the selected release from source
  --no-ffmpeg         不安装媒体工具 / Leave FFmpeg untouched
  --package-dir DIR   使用可信本地发布包及 SHA256SUMS，须指定版本 / Trusted local release files; requires --version
  --update            保留配置与数据升级 / Update without replacing configuration or data
  --uninstall         移除服务与程序，保留配置与数据 / Remove the service and program, keep data and settings
  --purge             同时删除安装记录里的数据与配置 / Also erase the recorded data and configuration
HELP
}

parse_options() {
  while (($#)); do
    case $1 in
      --help|-h) usage; exit 0 ;;
      --update|--uninstall) [[ $action == install ]] || die '操作冲突 / Conflicting actions'; action=${1#--} ;;
      --purge) purge=1 ;;
      --from-source) source_build=1 ;;
      --no-ffmpeg) skip_ffmpeg=1 ;;
      --version|--port|--data|--package-dir)
        [[ ${2:-} && $2 != --* ]] || die "缺少参数 / Missing value: $1"
        case $1 in --version) version=${2#v} ;; --port) port=$2 ;; --data) data=$2 ;; --package-dir) packages=$2 ;; esac
        shift ;;
      *) die "未知参数 / Unknown option: $1" ;;
    esac
    shift
  done
  if [[ $action == uninstall ]]; then
    [[ ! $data && ! $port && ! $version && ! $packages && $source_build == 0 && $skip_ffmpeg == 0 ]] || die '卸载只接受 --purge / Uninstall accepts only --purge'
  elif ((purge)); then die '--purge 必须配合 --uninstall / --purge requires --uninstall'; fi
  [[ ! $packages || ( $version && $source_build == 0 ) ]] || die '本地包需要 --version，不可和 --from-source 混用 / Local packages require a version and cannot be combined with source builds'
}

validate_version() {
  local number='(0|[1-9][0-9]*)' part components
  [[ ${#version} -le 128 && $version =~ ^$number\.$number\.$number(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$ ]] || die "发行版本无效 / Invalid release version: $version"
  if [[ $version == *-* ]]; then
    IFS=. read -ra components <<< "${version#*-}"
    for part in "${components[@]}"; do [[ ! $part =~ ^0[0-9]+$ ]] || die "发行版本无效 / Invalid release version: $version"; done
  fi
}

validate_data() {
  local parent mode
  [[ $data == /*/* && $data != *[[:cntrl:]]* && $data != *\"* && $data != *\\* && $(realpath -m -- "$data") == "$data" ]] || die '数据目录必须是无符号链接的绝对路径 / Use a canonical absolute data path without symlinks, quotes or backslashes'
  case $data in /etc/*|/usr/*|/run/*|/sys/*|/proc/*|/dev/*|/boot/*|/home/*|/root/*|/tmp/*|/var/tmp/*|/var/lib|/var/tmp|/opt/cinesail|/opt/cinesail/*) die "不可作为数据目录 / Reserved data path: $data" ;; esac
  parent=$(dirname -- "$data")
  while [[ $parent != / ]]; do
    if [[ -d $parent ]]; then
      mode=$(stat -c %a -- "$parent")
      [[ $(stat -c %u -- "$parent") == 0 ]] && (( (8#$mode & 0022) == 0 )) || die "数据目录的父级需由 root 管理，不可允许其他用户替换目录 / Use a root-owned, non-writable parent: $parent"
    fi
    parent=$(dirname -- "$parent")
  done
}

validate_port() { [[ $port =~ ^[1-9][0-9]{0,4}$ ]] && ((port <= 65535)) || die "端口无效 / Invalid port: $port"; }

check_install_paths() {
  local path mode
  for path in "$app" "$app/ffmpeg" "$conf"; do
    [[ ! -L $path ]] || die "不替换链接 / Refusing symlink: $path"
    if [[ -e $path ]]; then
      mode=$(stat -c %a -- "$path")
      [[ -d $path && $(stat -c %u -- "$path") == 0 ]] && (( (8#$mode & 0022) == 0 )) || die "目标不是受保护的安装目录 / Untrusted installation directory: $path"
    fi
  done
  for path in "$app/cinesail" "$conf/cinesail.env" "$conf/managed-data" "$unit"; do
    [[ ! -L $path ]] || die "不替换链接 / Refusing symlink: $path"
  done
}

fetch() { curl --proto '=https' --proto-redir '=https' --retry 2 --connect-timeout 15 -fsSL "$1" -o "$2"; }
check_file() { [[ $1 =~ ^[0-9a-f]{64}$ ]] && printf '%s  %s\n' "$1" "$2" | sha256sum --check --status; }

package_install() {
  if command -v apt-get >/dev/null; then apt-get -q update && DEBIAN_FRONTEND=noninteractive apt-get -qy --no-install-recommends install "$@"
  elif command -v dnf >/dev/null; then dnf -y install "$@"
  elif command -v zypper >/dev/null; then zypper --non-interactive install "$@"
  elif command -v pacman >/dev/null; then pacman -S --needed --noconfirm "$@"
  else return 1; fi
}

jellyfin_hash() {
  case $1-$arch in
    trixie-amd64) echo 82bd7422530740af738891c54b548eadf9bb572ff875976eddbe231e6f02482b ;;
    trixie-arm64) echo 21e7f67d3fe70b4c757f8c5064f1317e2580a08b3b84460b7a79af0a99c1095f ;;
    bookworm-amd64) echo 75558a2282c6f6f3ce88dd10e87c4b4d3af4736a1a1c812a57c1c57f849b58f6 ;;
    bookworm-arm64) echo de728a7e4cb2a6458b043afbb1c6d59f2df35ab894070c010ba8d51db6349e12 ;;
    noble-amd64) echo 22e3bbb6ca67f4d7badb16ae4a3c677940b97cb76eb273af7d70f6cb2b9b62bf ;;
    noble-arm64) echo feaf81775079ce08fd6c07a478b16562454c61e5ed4fb15e3bff762543d6f337 ;;
    jammy-amd64) echo 48ed3742040dda6ec1d0189a049366a851d4f9ea979a3b02b1ee0ef1758329c6 ;;
    jammy-arm64) echo b3941108d3f4c04b797319067728450a9c8bfb36fdfef93ccbd08d5adf40ab08 ;;
    portable-amd64) echo 1df84d04c4322902dba81c290508cdf3d89524d210b9fe03154bea6c4e3bfbb6 ;;
    portable-arm64) echo 6522585818059cc886363fb1dee86ac9b8579fec3b914337fb92974ef9eb9884 ;;
  esac
}

install_ffmpeg() {
  local release=8.1.3-2 code name bundle tool url
  url=https://github.com/jellyfin/jellyfin-ffmpeg/releases/download/v$release
  case ${ID:-}:${VERSION_ID:-} in
    debian:12) code=bookworm ;; debian:13) code=trixie ;; ubuntu:22.04) code=jammy ;; ubuntu:24.04) code=noble ;; *) code=portable ;;
  esac
  if [[ $code != portable ]]; then
    if [[ $(dpkg-query -W -f='${Status} ${Version}' jellyfin-ffmpeg8 2>/dev/null || true) == "install ok installed $release-$code" ]]; then return; fi
    name=jellyfin-ffmpeg8_${release}-${code}_${arch}.deb
  else
    bundle=linux64; [[ $arch != arm64 ]] || bundle=linuxarm64
    name=jellyfin-ffmpeg_${release}_portable_${bundle}-gpl.tar.xz
  fi
  say "正在安装视频工具 / Installing Jellyfin FFmpeg $release ($code/$arch)"
  if fetch "$url/$name" "$work/$name"; then
    check_file "$(jellyfin_hash "$code")" "$work/$name" || die '视频工具校验不符，未安装 / FFmpeg checksum mismatch; refusing installation'
    if [[ $code == portable ]]; then
      install -d -m 0755 "$app/ffmpeg"
      for tool in ffmpeg ffprobe; do
        tar -xOJf "$work/$name" -- "$tool" > "$work/$tool" || die '便携包损坏 / Invalid portable archive'
        install -m 0755 "$work/$tool" "$app/ffmpeg/$tool"
      done
      if "$app/ffmpeg/ffmpeg" -version >/dev/null && "$app/ffmpeg/ffprobe" -version >/dev/null; then return; fi
      rm -f -- "$app/ffmpeg/ffmpeg" "$app/ffmpeg/ffprobe"
    elif package_install "$work/$name"; then return; fi
  fi
  say '尝试系统自带的 FFmpeg / Trying the distribution FFmpeg'
  if command -v ffmpeg >/dev/null && command -v ffprobe >/dev/null; then return; fi
  package_install ffmpeg || say '未能安装 FFmpeg；仍可直接播放 / FFmpeg unavailable; direct play is still available'
}

release_files() {
  local name="cinesail-$version-linux-$arch.tar.gz" digest member
  if [[ $packages ]]; then
    cp -- "$packages/$name" "$packages/SHA256SUMS" "$work/"
  else
    fetch "$repo/releases/download/v$version/$name" "$work/$name"
    fetch "$repo/releases/download/v$version/SHA256SUMS" "$work/SHA256SUMS"
  fi
  digest=$(awk -v name="$name" '$2 == name || $2 == "*" name {print $1}' "$work/SHA256SUMS")
  check_file "$digest" "$work/$name" || die '发布包校验失败，未替换任何程序 / Release checksum mismatch; program unchanged'
  for member in cinesail cinesail.service; do
    tar -xOzf "$work/$name" -- "$member" > "$work/$member"
    [[ -s $work/$member ]] || die "缺少文件 / Missing release member: $member"
  done
}

build_source() {
  local minimum have asset digest node_arch build_path=$PATH
  say "正在从源码构建 / Building v$version from source"
  command -v python3 >/dev/null || package_install python3
  install -d -m 0755 "$work/toolchain"; install -d -o nobody -m 0700 "$work/build"
  fetch "$repo/archive/refs/tags/v$version.tar.gz" "$work/source.tar.gz"
  chmod 0644 "$work/source.tar.gz"
  runuser -u nobody -- tar -xzf "$work/source.tar.gz" --no-same-owner --strip-components=1 -C "$work/build"
  minimum=$(awk '$1 == "go" {print $2; exit}' "$work/build/go.mod")
  [[ $minimum =~ ^[0-9]+\.[0-9]+(\.[0-9]+)?$ ]] || die '无法读取 Go 版本 / Invalid Go toolchain requirement'
  have=$(go env GOVERSION 2>/dev/null || true); have=${have#go}
  if [[ ! $have || $(printf '%s\n' "$minimum" "$have" | sort -V | head -n 1) != "$minimum" ]]; then
    fetch 'https://go.dev/dl/?mode=json&include=all' "$work/go.json"
    read -r asset digest < <(python3 - "$minimum" "$arch" "$work/go.json" <<'PY'
import json, sys
minimum = tuple(map(int, sys.argv[1].split('.')))
for release in json.load(open(sys.argv[3])):
    if release['stable']:
        version = tuple(map(int, release['version'][2:].split('.')))
        if version[:2] == minimum[:2] and version >= minimum:
            for item in release['files']:
                if (item['os'], item['arch'], item['kind']) == ('linux', sys.argv[2], 'archive'):
                    print(item['filename'], item['sha256']); sys.exit()
PY
    ) || die '未找到对应 Go 工具链 / Matching Go toolchain unavailable'
    fetch "https://go.dev/dl/$asset" "$work/go.tar.gz"
    check_file "$digest" "$work/go.tar.gz" || die 'Go 校验失败 / Go checksum mismatch'
    tar --no-same-owner -xzf "$work/go.tar.gz" -C "$work/toolchain"; build_path="$work/toolchain/go/bin:$build_path"
  fi
  minimum=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["engines"]["node"].removeprefix(">="))' "$work/build/web/package.json")
  [[ $minimum =~ ^[0-9]+$ ]] || die '无法读取 Node.js 版本 / Invalid Node.js requirement'
  have=$(node -p 'process.versions.node.split(".")[0]' 2>/dev/null || true)
  if [[ ! $have ]] || ((have < minimum)) || ! command -v npm >/dev/null; then
    node_arch=$arch; [[ $arch != amd64 ]] || node_arch=x64
    fetch "https://nodejs.org/dist/latest-v$minimum.x/SHASUMS256.txt" "$work/node.sums"
    read -r digest asset < <(awk -v suffix="-linux-$node_arch.tar.gz" 'index($2,suffix) && substr($2,length($2)-length(suffix)+1)==suffix {print $1,$2; exit}' "$work/node.sums") || die '未找到 Node.js / Node.js unavailable'
    local tag=${asset#node-}; tag=${tag%%-linux-*}
    fetch "https://nodejs.org/dist/$tag/$asset" "$work/node.tar.gz"
    check_file "$digest" "$work/node.tar.gz" || die 'Node.js 校验失败 / Node.js checksum mismatch'
    tar --no-same-owner -xzf "$work/node.tar.gz" -C "$work/toolchain"; build_path="$work/toolchain/${asset%.tar.gz}/bin:$build_path"
  fi
  runuser -u nobody -- env -i HOME="$work/build" PATH="$build_path" VERSION="$version" bash "$work/build/scripts/build.sh"
  runuser -u nobody -- cat "$work/build/dist/cinesail" > "$work/cinesail"
  runuser -u nobody -- cat "$work/build/deploy/cinesail.service" > "$work/cinesail.service"
}

managed_data() {
  local identity recorded
  { IFS= read -r recorded; IFS= read -r identity; } < "$conf/managed-data"
  [[ ! $data || $data == "$recorded" ]] || die '已有安装；不会更换数据目录 / Existing data path cannot be replaced'
  data=$recorded; validate_data
  local marker=$data/.cinesail-install-id
  [[ -f $marker && ! -L $marker && $(stat -c %u -- "$marker") == 0 && $(cat -- "$marker") == "$identity" ]] || die "原数据目录已移动或未挂载，未操作 / Original data directory missing or replaced: $data"
}

make_account() {
  local group
  if ! id cinesail >/dev/null 2>&1; then
    getent group cinesail >/dev/null || groupadd --system cinesail
    useradd --system --gid cinesail --no-create-home --home-dir "$data" --shell "$(command -v nologin)" cinesail
  fi
  [[ $(id -u cinesail) != 0 && $(id -gn cinesail) == cinesail ]] && getent passwd cinesail | grep -Eq ':(.*/)(nologin|false)$' || die '已有同名的其他账号 / Existing cinesail account is not a dedicated service user'
  for group in video render; do if getent group "$group" >/dev/null; then usermod -aG "$group" cinesail; fi; done
}

load_config() {
  local values actual_port actual_data
  values=$(systemd-run --quiet --wait --pipe -p User=cinesail -p "EnvironmentFile=$conf/cinesail.env" /bin/sh -c 'printf "%s\n%s\n%s\n" "${CINESAIL_PORT:-7245}" "${CINESAIL_DATA:?}" "${CINESAIL_HOST:-0.0.0.0}"')
  { IFS= read -r actual_port; IFS= read -r actual_data; IFS= read -r host; } <<< "$values"
  [[ $data == "$actual_data" ]] || die '配置中的数据目录与安装记录不符，未操作 / Configured data path differs from the installation record'
  [[ ! $port || $port == "$actual_port" ]] || die "升级不覆盖端口设置，请编辑配置 / Edit $conf/cinesail.env to change ports"
  port=$actual_port; validate_port
}

healthy() {
  local until_time=$((SECONDS + 30)) pid
  while ((SECONDS < until_time)); do
    pid=$(systemctl show cinesail.service -p MainPID --value)
    if [[ $pid != 0 && $(readlink "/proc/$pid/exe") == "$app/cinesail" ]] &&
       runuser -u cinesail -- "$app/cinesail" health --port "$port" --host "$host" >/dev/null 2>&1 &&
       [[ $(systemctl show cinesail.service -p MainPID --value) == "$pid" ]]; then return 0; fi
    sleep 1
  done
  return 1
}

start_managed() { systemctl reset-failed cinesail.service && systemctl start cinesail.service; }

database_step() (
  cd /
  runuser -u cinesail -- bash -s -- "$1" "$data" "$work/database" <<'DATABASE'
set -euo pipefail
operation=$1 directory=$2 snapshot=$3
cd -- "$directory"; umask 077
for lock in cinesail.lock cinesail.maintenance.lock; do
  [[ ! -L $lock && ( ! -e $lock || -f $lock ) ]] || { echo "锁文件异常 / Invalid lock file: $lock" >&2; exit 75; }
done
exec 7<>cinesail.lock 8<>cinesail.maintenance.lock
if ! flock -xn 7 || ! flock -xn 8; then echo '另有服务或维护命令正在使用该目录，未修改数据库 / Data directory busy; database unchanged' >&2; exit 75; fi
if [[ $operation == purge ]]; then
  find . -xdev -depth -mindepth 1 ! -path './.cinesail-install-id' ! -path './cinesail.lock' ! -path './cinesail.maintenance.lock' -delete
  chmod 0500 .
  exit 0
fi
for name in cinesail.db cinesail.db-wal cinesail.db-shm cinesail.db-journal; do
  [[ ! -L $name && ( ! -e $name || -f $name ) ]] || { echo "数据库文件异常 / Invalid database file: $name" >&2; exit 1; }
  if [[ $operation == save ]]; then
    if [[ -f $name ]]; then cp --reflink=auto -- "$name" "$snapshot/$name"; fi
  elif [[ -f $snapshot/$name ]]; then install -m 0600 -T "$snapshot/$name" "$name"
  else rm -f -- "$name"; fi
done
DATABASE
)

undo_install() {
  if ((!switched)); then
    if ((previously_running)); then start_managed && healthy || return 1; fi
    return 0
  fi
  if [[ -f $unit ]]; then systemctl stop cinesail.service || return 1; fi
  database_step restore || return 1
  if [[ -f $work/old-program ]]; then install -m 0755 "$work/old-program" "$app/cinesail" || return 1
  else rm -f -- "$app/cinesail" "$link" || return 1; fi
  if [[ -f $work/old-unit ]]; then install -m 0644 "$work/old-unit" "$unit" || return 1
  else systemctl disable cinesail.service >/dev/null 2>&1 || :; rm -f -- "$unit" || return 1; fi
  systemctl daemon-reload || return 1
  if [[ -f $work/old-unit ]]; then
    if ((previously_enabled)); then systemctl enable cinesail.service || return 1; else systemctl disable cinesail.service || return 1; fi
    if ((previously_running)); then start_managed && healthy || return 1; fi
  fi
}

finish() {
  local status=$?
  trap - EXIT HUP INT TERM
  if ((rollback)); then
    say '安装未成功，正在恢复原程序及数据库 / Installation failed; restoring the previous program and database'
    if ! undo_install; then die "恢复未完成，已保留恢复文件 / Recovery incomplete; files kept at $work"; fi
  fi
  rm -rf -- "$work"; exit "$status"
}

uninstall() {
  if [[ ! -f $conf/managed-data ]]; then
    [[ ! -e $app/cinesail && ! -e $unit && ! -e $conf/cinesail.env ]] || die '未找到安装记录，未删除任何文件 / No installation record; refusing removal'
    say '没有已管理的安装 / Nothing to uninstall'; return
  fi
  if ((purge)); then
    managed_data
    local encoded target
    while read -r encoded; do
      printf -v target '%b' "$encoded"
      [[ $target != "$data" && $target != "$data/"* ]] || die "拒绝清理挂载点；请先处理挂载 / Refusing to purge a mounted directory: $target"
    done < <(awk '{print $5}' /proc/self/mountinfo)
    if [[ -f $unit ]]; then
      systemctl is-active --quiet cinesail.service && previously_running=1
      systemctl stop cinesail.service
    fi
    if database_step purge; then
      rm -- "$data/.cinesail-install-id" "$data/cinesail.lock" "$data/cinesail.maintenance.lock"; rmdir -- "$data"
    else
      local status=$?
      if ((status == 75 && previously_running)); then start_managed; fi
      die '数据未清理完成；已保留服务和配置 / Purge did not complete; service and settings retained'
    fi
  else IFS= read -r data < "$conf/managed-data"; fi
  if [[ -f $unit ]]; then systemctl disable --now cinesail.service; rm -f -- "$unit"; systemctl daemon-reload; fi
  if [[ $(readlink -- "$link" || :) == "$app/cinesail" ]]; then rm -- "$link"; fi
  rm -f -- "$app/cinesail" "$app/ffmpeg/ffmpeg" "$app/ffmpeg/ffprobe"; rmdir "$app/ffmpeg" "$app" 2>/dev/null || :
  if ((purge)); then
    rm -- "$conf/cinesail.env" "$conf/managed-data"; rmdir "$conf" 2>/dev/null || :
    say '已清理数据与配置 / Recorded data and configuration removed'
  else say "数据与配置均已保留 / Data and settings kept: $data, $conf"; fi
}

main() {
  parse_options "$@"
  [[ $(uname -s) == Linux && $EUID == 0 ]] || die '需要 Linux 与 root 权限 / Run as root on Linux'
  [[ -d /run/systemd/system ]] && systemctl show --property=Version --value >/dev/null || die '需要正在运行的 systemd / A running systemd is required'
  case $(uname -m) in x86_64) arch=amd64 ;; aarch64|arm64) arch=arm64 ;; *) die '不支持此架构 / Only amd64 and arm64 are supported' ;; esac
  [[ -r /etc/os-release ]] || die '无法识别发行版 / Missing /etc/os-release'; . /etc/os-release
  exec 9<>/run/cinesail-install.lock; flock -n 9 || die '另一安装任务正在执行 / Another installation is in progress'
  check_install_paths
  if [[ $action == uninstall ]]; then uninstall; return; fi
  if [[ -f $conf/managed-data ]]; then managed_data; load_config
  else
    data=${data:-/var/lib/cinesail}; port=${port:-7245}; validate_data; validate_port; host=0.0.0.0
    [[ ! -e $unit && ! -e $app/cinesail && ! -e $conf/cinesail.env ]] || die '目标已有文件，没有安装记录，未覆盖 / Unmanaged installation found; refusing overwrite'
    [[ ! -e $data || ( -d $data && ! $(find "$data" -mindepth 1 -maxdepth 1 -print -quit) ) ]] || die '请选择专用空目录，不要选择媒体目录 / Select an empty, dedicated data directory (not your media)'
  fi
  [[ ( ! -e $link && ! -L $link ) || $(readlink -- "$link" || :) == "$app/cinesail" ]] || die "已存在其他程序 / Refusing to overwrite $link"
  work=$(mktemp -d /var/tmp/cinesail-install.XXXXXXXX); chmod 0711 "$work"
  trap finish EXIT; trap 'exit 130' INT; trap 'exit 143' HUP TERM
  if [[ ! $version ]]; then
    local latest
    latest=$(curl --proto '=https' --proto-redir '=https' -fsSLI -o /dev/null -w '%{url_effective}' "$repo/releases/latest") || die '无法获取正式版 / No accessible public release; check connectivity or supply trusted local release files'
    [[ $latest == "$repo/releases/tag/v"* ]] || die '没有可用的正式版 / No public release available'
    version=${latest##*/v}
  fi
  validate_version; say "准备安装 / Preparing CineSail $version ($arch)"
  if ((source_build)); then build_source; else release_files; fi
  chmod 0755 "$work/cinesail"
  install -d -m 0755 "$app"; if ((!skip_ffmpeg)); then install_ffmpeg; fi
  make_account
  if [[ ! -f $conf/managed-data ]]; then
    install -d -m 0755 "$conf"; install -d -o cinesail -g cinesail -m 0700 "$data"
    printf 'CINESAIL_PORT=%s\nCINESAIL_DATA="%s"\n' "$port" "$data" > "$work/env"
    install -m 0600 "$work/env" "$conf/cinesail.env"
    cat /proc/sys/kernel/random/uuid > "$work/id"
    install -m 0600 "$work/id" "$data/.cinesail-install-id"
    { printf '%s\n' "$data"; cat "$work/id"; } > "$conf/managed-data"; chmod 0600 "$conf/managed-data"
  fi
  if [[ -f $app/cinesail ]]; then cp -p -- "$app/cinesail" "$work/old-program"; fi
  if [[ -f $unit ]]; then
    cp -p -- "$unit" "$work/old-unit"; systemctl is-active --quiet cinesail.service && previously_running=1
    systemctl is-enabled --quiet cinesail.service && previously_enabled=1
  fi
  rollback=1
  if [[ -f $unit ]]; then systemctl stop cinesail.service; fi
  local probe_host=$host
  case $probe_host in ''|0.0.0.0) probe_host=127.0.0.1 ;; ::) probe_host=::1 ;; esac
  if timeout 2 bash -c 'exec 3<>"/dev/tcp/$1/$2"' bash "$probe_host" "$port" 2>/dev/null; then die "端口已被其他服务占用 / Port already in use: $port"; fi
  install -d -o cinesail -g cinesail -m 0700 "$work/database"
  database_step save; switched=1
  install -m 0755 "$work/cinesail" "$app/.cinesail.new"; mv -Tf -- "$app/.cinesail.new" "$app/cinesail"
  install -m 0644 "$work/cinesail.service" "$unit"; ln -sfnT -- "$app/cinesail" "$link"
  systemctl daemon-reload; systemctl enable cinesail.service; start_managed
  healthy || die '30 秒内未就绪，请检查日志 / Not healthy within 30 seconds; see journalctl -u cinesail'
  rollback=0
  say "服务已就绪 / Ready — $data"
  local address addresses; addresses=$(hostname -I 2>/dev/null || true)
  if [[ $host != 0.0.0.0 && $host != :: ]]; then addresses=$host; fi
  for address in ${addresses:-127.0.0.1}; do [[ $address != *:* ]] || address="[$address]"; printf '  http://%s:%s/    http://%s:%s/console\n' "$address" "$port" "$address" "$port"; done
  cat <<'END'
请先完成初始化再公开地址 / Finish setup before sharing the address.
状态 / Status: systemctl status cinesail
日志 / Logs:   journalctl -u cinesail -f
重启 / Restart: sudo systemctl restart cinesail
升级 / Update: curl -fsSL https://raw.githubusercontent.com/mmyysnd/CineSail/main/deploy/install.sh | sudo bash -s -- --update
卸载 / Remove: curl -fsSL https://raw.githubusercontent.com/mmyysnd/CineSail/main/deploy/install.sh | sudo bash -s -- --uninstall
媒体目录及父级需允许 cinesail 读取或穿过；检查（替换路径） / Check media access (replace the path): sudo -u cinesail ls /path/to/media
END
}

if [[ ! ${BASH_SOURCE[0]:-} || ${BASH_SOURCE[0]} == "$0" ]]; then main "$@"; fi

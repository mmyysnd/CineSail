#!/usr/bin/env bash
# 阶段 6 验证：一条命令备好演示片库、全新的数据目录和管理员账户，打开就能试播放器。
# 除了看界面用的演示片库，另外备了几样专门试播放的内容（见运行后的说明）。
#
#   bash scripts/verify-stage6.sh            需要登录才能浏览和播放
#   bash scripts/verify-stage6.sh --guest    允许不登录浏览和播放（访客观看）
#
# 可选环境变量：SKIP_BUILD=1 跳过构建，直接用已有的 dist 程序；PORT 改端口（默认 7246）；
# HOST=0.0.0.0 让同一网络里的手机也能打开（默认只有本机能访问）；
# REMOTE_PORT 改"远端地址"所用的临时文件服务端口（默认 7247）。
# 每次运行都用一个新的数据目录，不影响已有数据；演示片库只读。
set -euo pipefail
cd "$(dirname "$0")/.."

guest=false
for arg in "$@"; do
  case "$arg" in
    --guest) guest=true ;;
    *) echo "不认识的参数：$arg（可用：--guest）" >&2; exit 2 ;;
  esac
done
port="${PORT:-7246}"
host="${HOST:-127.0.0.1}"
remote_port="${REMOTE_PORT:-7247}"
username="admin"
password="cinesail-demo"
base="http://127.0.0.1:$port"
remote="http://127.0.0.1:$remote_port"

# 端口上已经有一个在运行（多半是上一次验证没有停掉）：先说清楚，免得把请求发给那一个。
if curl --silent --max-time 2 "$base/api/health" >/dev/null 2>&1; then
  echo "端口 $port 上已经有一个 CineSail 在运行，可能是上一次验证留下的。" >&2
  echo "请先到那个窗口按 Ctrl+C 停止它（找不到窗口时，在任务管理器里结束 cinesail 进程），" >&2
  echo "或者换一个端口：PORT=7250 REMOTE_PORT=7251 bash scripts/verify-stage6.sh" >&2
  exit 1
fi

if [ -z "${SKIP_BUILD:-}" ]; then scripts/build.sh; fi
bash scripts/gen-fixtures.sh --showcase
bash scripts/gen-fixtures.sh --playdemo --remote-base "$remote"

program="./dist/cinesail"
if [ -f ./dist/cinesail.exe ]; then program="./dist/cinesail.exe"; fi
mkdir -p data
data_dir="$(mktemp -d ./data/stage6-XXXXXX)"
# Windows 的 Git Bash 里要把路径写成 C:/… 的形式交给程序。
here="$(pwd -W 2>/dev/null || pwd)"
showcase_root="$here/testdata/showcase"
play_root="$here/testdata/playdemo"
cookies="$(mktemp)"

# 临时文件服务：扮演 .strm 指向的"远端地址"。先编译成程序再运行，停止时才能干净地结束它。
remote_program="$data_dir/demoremote"
if [ -f ./dist/cinesail.exe ]; then remote_program="$remote_program.exe"; fi
go build -o "$remote_program" ./tools/demoremote
"$remote_program" --dir "$play_root/remote" --addr "127.0.0.1:$remote_port" &
remote_server=$!

"$program" --host "$host" --port "$port" --data "$data_dir" &
server=$!
cleanup() {
  rm -f "$cookies"
  kill "$server" "$remote_server" 2>/dev/null || true
  wait "$server" "$remote_server" 2>/dev/null || true
}
trap cleanup EXIT
trap 'exit 130' INT TERM

api() {
  curl --fail --silent --show-error --cookie "$cookies" --cookie-jar "$cookies" \
    -H 'X-Requested-With: CineSail' -H 'Content-Type: application/json' "$@"
}

for _ in $(seq 1 60); do
  if curl --fail --silent "$base/api/health" >/dev/null 2>&1; then break; fi
  if ! kill -0 "$server" 2>/dev/null; then echo "服务没有启动成功：端口 $port 可能被占用。" >&2; exit 1; fi
  sleep 0.5
done
if ! kill -0 "$remote_server" 2>/dev/null; then
  echo "临时文件服务没有启动成功：端口 $remote_port 可能被占用，可以用 REMOTE_PORT 换一个。" >&2
  exit 1
fi

# 请求内容一律从标准输入交给 curl：Windows 上写在命令行里的中文会被转成本地编码。
api -X POST "$base/api/setup" --data-binary @- >/dev/null <<JSON
{"language":"zh-CN","theme":"auto","guest":$guest,
 "admin":{"username":"$username","password":"$password"},
 "library":{"name":"电影","kind":"movie","folders":["$showcase_root/movies","$play_root/movies"]}}
JSON
add_library() {
  printf '{"name":"%s","kind":"%s","folders":[%s]}' "$1" "$2" "$3" |
    api -X POST "$base/api/console/libraries" --data-binary @- >/dev/null
}
add_library "剧集" series "\"$showcase_root/series\",\"$play_root/series\""
add_library "纪录片" movie "\"$showcase_root/docs\""
add_library "影像" video "\"$showcase_root/videos\""

echo "正在扫描演示片库……"
for _ in $(seq 1 300); do
  state="$(api "$base/api/console/libraries")"
  case "$state" in
    *'"scanState":"queued"'* | *'"scanState":"scanning"'*) sleep 1 ;;
    *) break ;;
  esac
done
rm -f "$cookies"

echo
echo "验证地址：http://localhost:$port"
echo "管理员账户：$username    密码：$password"
if [ "$guest" = true ]; then
  echo "访客观看：已开启（不登录也能播放；访客不记进度，也没有“继续观看”）"
else
  echo "访客观看：未开启（需要登录）。加上 --guest 重新运行可以看不登录时的样子。"
fi
echo
echo "专门用来试播放的内容（在搜索框里搜片名最快）："
echo "  长夜航行      五分钟的电影，带中文字幕：试起播、拖动、倍速、字幕开关；"
echo "                看一分钟以上再退出，首页会出现“继续观看”，再点进去从上次的位置接着放"
echo "  短途          两集的短剧，每集一分半：试“下一集”、选集面板、片尾自动接下一集"
echo "  旧胶片        浏览器放不了的老格式：这一版还不能转码，会看到说明原因的失败页面"
echo "                （管理员看到“服务器还不能转码”，访客看到“账户没有转码权限”）"
echo "  远方来信      远端地址（.strm）：管理员经本站代理播放，浏览器的网络请求里只有本站地址；"
echo "                访客没有代理权限，浏览器直接连远端（$remote）"
echo "其余影片来自看界面用的演示片库，同样可以播放，只是都很短。"
echo
echo "本次数据目录：$data_dir"
echo "看完后按 Ctrl+C 停止。再次运行会使用另一个全新的数据目录。"
wait "$server"

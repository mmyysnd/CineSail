#!/usr/bin/env bash
# 阶段 5 验证：一条命令备好演示片库、全新的数据目录、管理员账户和几条演示用的收藏与观看记录，
# 打开就能试搜索（导航栏的搜索框、搜索结果页）和"我的"（收藏、观看历史）。
#
#   bash scripts/verify-stage5.sh            需要登录才能浏览
#   bash scripts/verify-stage5.sh --guest    允许不登录浏览（访客观看）
#
# 可选环境变量：SKIP_BUILD=1 跳过构建，直接用已有的 dist 程序；PORT 改端口（默认 7246）；
# HOST=0.0.0.0 让同一网络里的手机也能打开（默认只有本机能访问）。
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
username="admin"
password="cinesail-demo"
base="http://127.0.0.1:$port"

# 端口上已经有一个在运行（多半是上一次验证没有停掉）：先说清楚，免得把请求发给那一个。
if curl --silent --max-time 2 "$base/api/health" >/dev/null 2>&1; then
  echo "端口 $port 上已经有一个 CineSail 在运行，可能是上一次验证留下的。" >&2
  echo "请先到那个窗口按 Ctrl+C 停止它（找不到窗口时，在任务管理器里结束 cinesail 进程），" >&2
  echo "或者换一个端口：PORT=7250 bash scripts/verify-stage5.sh" >&2
  exit 1
fi

if [ -z "${SKIP_BUILD:-}" ]; then scripts/build.sh; fi
bash scripts/gen-fixtures.sh --showcase

program="./dist/cinesail"
if [ -f ./dist/cinesail.exe ]; then program="./dist/cinesail.exe"; fi
mkdir -p data
data_dir="$(mktemp -d ./data/stage5-XXXXXX)"
# Windows 的 Git Bash 里要把路径写成 C:/… 的形式交给程序。
library_root="$(pwd -W 2>/dev/null || pwd)/testdata/showcase"
cookies="$(mktemp)"

"$program" --host "$host" --port "$port" --data "$data_dir" &
server=$!
cleanup() {
  rm -f "$cookies"
  kill "$server" 2>/dev/null || true
  wait "$server" 2>/dev/null || true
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

api -X POST "$base/api/setup" --data-binary @- >/dev/null <<JSON
{"language":"zh-CN","theme":"auto","guest":$guest,
 "admin":{"username":"$username","password":"$password"},
 "library":{"name":"电影","kind":"movie","folders":["$library_root/movies"]}}
JSON
# 请求内容一律从标准输入交给 curl：Windows 上写在命令行里的中文会被转成本地编码。
add_library() {
  printf '{"name":"%s","kind":"%s","folders":["%s"]}' "$1" "$2" "$library_root/$3" |
    api -X POST "$base/api/console/libraries" --data-binary @- >/dev/null
}
add_library "剧集" series series
add_library "纪录片" movie docs
add_library "影像" video videos

echo "正在扫描演示片库……"
for _ in $(seq 1 300); do
  state="$(api "$base/api/console/libraries")"
  case "$state" in
    *'"scanState":"queued"'* | *'"scanState":"scanning"'*) sleep 1 ;;
    *) break ;;
  esac
done
rm -f "$cookies"

# 播放功能还没做，没有地方产生观看记录：放几条演示用的，"我的"里才有内容可看。
go run ./tools/demodata --data "$data_dir" --user "$username"

echo
echo "验证地址：http://localhost:$port"
echo "管理员账户：$username    密码：$password"
if [ "$guest" = true ]; then
  echo "访客观看：已开启（不登录也能浏览和搜索；收藏与观看历史要登录）"
else
  echo "访客观看：未开启（需要登录）。加上 --guest 重新运行可以看不登录时的样子。"
fi
echo
echo "可以试着搜："
echo "  c             一个字母：先出片名拼音以 c 开头的，再出原名以 c 开头的"
echo "  cx            拼音首字母（潮汐）；chaoxi 这样的全拼也可以"
echo "  潮汐          片名的一部分"
echo "  tidal         原名（Tidal Signal）"
echo "  闻筝          演员的名字（结果里的影片会注明“闻筝 出演”）"
echo "  潮夕信号      写错一个字，仍然找得到《潮汐信号》"
echo "  qqqq          没有结果时的样子"
echo "“我的”在右上角头像的菜单里：收藏、观看历史。"
echo
echo "本次数据目录：$data_dir"
echo "看完后按 Ctrl+C 停止。再次运行会使用另一个全新的数据目录。"
wait "$server"

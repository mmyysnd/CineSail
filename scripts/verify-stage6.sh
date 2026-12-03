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
stage="${CINESAIL_VERIFY_STAGE:-6}"
username="admin"
password="cinesail-demo"
base="http://127.0.0.1:$port"
remote="http://${REMOTE_HOST:-127.0.0.1}:$remote_port"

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
if [ "$stage" = 7 ]; then bash scripts/gen-fixtures.sh --matrix --remote-base "$remote"; fi

program="./dist/cinesail"
if [ -f ./dist/cinesail.exe ]; then program="./dist/cinesail.exe"; fi
mkdir -p data
data_dir="$(mktemp -d "./data/stage$stage-XXXXXX")"
# Windows 的 Git Bash 里要把路径写成 C:/… 的形式交给程序。
here="$(pwd -W 2>/dev/null || pwd)"
showcase_root="$here/testdata/showcase"
play_root="$here/testdata/playdemo"
cookies="$(mktemp)"
remote_dir="$play_root/remote"
extra_movies=""
if [ "$stage" = 11 ]; then source scripts/stage11-prepare.sh; fi

# 临时文件服务：扮演 .strm 指向的"远端地址"。先编译成程序再运行，停止时才能干净地结束它。
remote_program="$data_dir/demoremote"
if [ -f ./dist/cinesail.exe ]; then remote_program="$remote_program.exe"; fi
go build -o "$remote_program" ./tools/demoremote
"$remote_program" --dir "$remote_dir" --addr "$host:$remote_port" &
remote_server=$!

"$program" --host "$host" --port "$port" --data "$data_dir" --cache "$data_dir/cache" &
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

ready=false
for _ in $(seq 1 60); do
  if ! kill -0 "$server" 2>/dev/null; then echo "服务没有启动成功：端口 $port 可能被占用。" >&2; exit 1; fi
  if [ -f "$data_dir/cinesail.db" ] && curl --fail --silent --max-time 2 "$base/api/health" >/dev/null 2>&1; then ready=true; break; fi
  sleep 0.5
done
if [ "$ready" != true ] || ! kill -0 "$server" 2>/dev/null; then echo '未能确认本次演练服务已就绪，未发送初始化请求。' >&2; exit 1; fi
if ! kill -0 "$remote_server" 2>/dev/null; then
  echo "临时文件服务没有启动成功：端口 $remote_port 可能被占用，可以用 REMOTE_PORT 换一个。" >&2
  exit 1
fi

# 请求内容一律从标准输入交给 curl：Windows 上写在命令行里的中文会被转成本地编码。
api -X POST "$base/api/setup" --data-binary @- >/dev/null <<JSON
{"language":"zh-CN","theme":"auto","guest":$guest,
 "admin":{"username":"$username","password":"$password"},
 "library":{"name":"电影","kind":"movie","folders":["$showcase_root/movies","$play_root/movies"$extra_movies]}}
JSON
add_library() {
  printf '{"name":"%s","kind":"%s","folders":[%s]}' "$1" "$2" "$3" |
    api -X POST "$base/api/console/libraries" --data-binary @- >/dev/null
}
add_library "剧集" series "\"$showcase_root/series\",\"$play_root/series\""
# 阶段 8 把"纪录片"留给主人在后台亲手新建，好看一遍新建、扫描、出现在前台导航的全过程。
if [ "$stage" != 8 ]; then add_library "纪录片" movie "\"$showcase_root/docs\""; fi
add_library "影像" video "\"$showcase_root/videos\""
if [ "$stage" = 7 ]; then add_library "播放实验" video "\"$play_root/matrix\""; fi
if [ "$stage" = 10 ]; then
  demo_root="$(mktemp -d "$here/data/stage10-media-XXXXXX")"
  mkdir "$demo_root/online"
  cp "$play_root/movies/长夜航行 (2024)/长夜航行 (2024).mp4" "$demo_root/online/归航.mp4"
  printf '{"name":"恢复演练","kind":"video","folders":["%s/online"],"watch":false}' "$demo_root" |
    api -X POST "$base/api/console/libraries" --data-binary @- >/dev/null
fi

echo "正在扫描演示片库……"
for _ in $(seq 1 300); do
  state="$(api "$base/api/console/libraries")"
  case "$state" in
    *'"scanState":"queued"'* | *'"scanState":"scanning"'*) sleep 1 ;;
    *) break ;;
  esac
done
rm -f "$cookies"

# 阶段 8：再备一个普通用户，用来试"普通用户进不了管理后台"（用户管理页要到下一个阶段才有）。
viewer="viewer"
if [ "$stage" = 8 ]; then
  go run ./tools/demodata --data "$data_dir" --add-user "$viewer" --display "Viewer" --password "$password" >/dev/null
fi

echo
echo "验证地址：http://localhost:$port"
echo "管理员账户：$username    密码：$password"
if [ "$stage" = 8 ]; then echo "普通用户：  $viewer   密码：$password"; fi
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
echo "  旧胶片        浏览器放不了的 AVI：管理员应看到视频转码；访客未获授权时会看到原因"
echo "  远方来信      远端地址（.strm）：管理员经本站代理播放，浏览器的网络请求里只有本站地址；"
echo "                访客没有代理权限，浏览器直接连远端（$remote）"
echo "其余影片来自看界面用的演示片库，同样可以播放，只是都很短。"
if [ "$stage" = 7 ]; then
  echo "打开“播放实验”：每部片的实际方式会在播放器顶部显示。建议按顺序试："
  echo "  h264-aac.mp4 → 直接播放；h264-aac.mkv → 重新封装；h264-dts → 仅音频转码；mpeg4-mp3 → 视频转码。"
  echo "  multi-audio 切换音轨；subs-text 切换内嵌和外挂字幕；subs-pgs 选择图形字幕后应转为视频转码。"
  echo "  4k-high 切到 480p；gop2 和 gop10 各播放十分钟，拖到未缓冲的位置，对照画面上的时间码。"
  echo "  搜电影“双轨航线”：播放后暂停在 9 秒，切换标准版和剧场版，位置与暂停状态应保持。"
  echo "  HEVC 和 AC-3 的方式取决于浏览器支持；remote-HLS 是远端播放列表，管理员使用站内代理。"
  echo "  用手机验证：将 HOST=0.0.0.0 和 REMOTE_HOST=这台电脑的局域网IP 加在启动命令前。"
fi
if [ "$stage" = 8 ]; then
  echo
  echo "管理后台怎么试："
  echo "  1. 在地址栏打开 http://localhost:$port/console ：没登录时出现的是后台自己的登录页，用管理员账户登录。"
  echo "     （前台任何地方都没有去后台的入口，只能自己输入这个地址。）"
  echo "  2. 概览页：片库统计、服务器状态（CPU、内存、上行，每 3 秒更新一次）、媒体扫描、自动维护、最近活动、最近入库。"
  echo "  3. 另开一个浏览器窗口播放影片（搜“长夜航行”；搜“旧胶片”会用到视频转码），回到概览看“正在播放”。"
  echo "     点会话右边的 × 可以终止这次播放：另一个窗口里的播放器会在十秒内停下，并说明是管理员结束的。"
  echo "  4. “自动维护”每一行右边的三角按钮是立即执行，执行完会在这一行显示结果。"
  echo "  5. 媒体分类页：点“新建分类”，名称填“纪录片”，内容形态选“电影”，文件夹填下面这一行（也可以点“浏览”逐层找到它）："
  echo "       $showcase_root/docs"
  echo "     点“添加并扫描”后卡片上会出现扫描进度；完成后回到前台，导航里多出“纪录片”。"
  echo "  6. 拖动卡片右上角的把手调整顺序，再看前台导航的顺序是否跟着变。"
  echo "  7. 点一张分类卡片：可以改名、增减文件夹、开关扫描选项、立即扫描、移除分类（只删记录，不动磁盘上的文件）。"
  echo "  8. 普通用户进不了后台：先退出，用 $viewer 登录前台，再打开 /console，会停在后台登录页并提示没有管理权限。"
  echo "  9. 把浏览器窗口拉窄看平板和手机上的布局；用手机看时把 HOST=0.0.0.0 加在启动命令前，"
  echo "     再用手机打开 http://这台电脑的局域网IP:$port/console 。"
fi
if [ "$stage" = 9 ]; then
  echo
  echo "用户与设置怎么试（先在地址栏打开 http://localhost:$port/console ，用管理员账户登录）："
  echo "  1. 左侧导航多了“用户”和“设置”。先进“用户”，点右上角“新建用户”："
  echo "     用户名填 lin，初始密码填 lin-password；“播放设置”保持默认——“视频转码”和“远端媒体代理转发”是关着的，"
  echo "     所以码率上限是灰色的（可以点开“视频转码”看上面两项跟着打开，再把它关掉）；"
  echo "     “可见分类”选“指定分类”，只勾“电影”；点“创建用户”。"
  echo "  2. 开一个无痕窗口，打开 http://localhost:$port ，用 lin 登录：导航里只有“电影”，搜不到剧集里的“短途”。"
  echo "     搜“旧胶片”并播放：这部片需要视频转码，会看到“当前账户没有这项权限”的说明（普通用户看不到排查提示）。"
  echo "     回到管理员的窗口播放同一部片：管理员的播放设置默认全部开启，可以正常播放。"
  echo "  3. 回到后台的“用户”，点 lin 这一行：把“视频转码”打开并保存，无痕窗口里点“重试”就能播放了；"
  echo "     再把可见分类改成“全部分类”，无痕窗口刷新后导航里出现其余分类。"
  echo "  4. 还是 lin 的抽屉：点“重置密码”，会出现一个只显示一次的临时密码；无痕窗口会立刻被登出，"
  echo "     用临时密码登录后必须先设置新密码。再试“停用账户”（保存后对方登不上）和“删除用户”。"
  echo "  5. 点管理员自己这一行：角色不能改，也没有停用、删除、重置密码——系统至少要留一位可用的管理员。"
  echo "  6. 用户页最上面的“访客观看”：打开后，在没有登录的窗口里刷新，不登录也能浏览和播放；"
  echo "     关掉（会先问一句）之后再刷新，又回到登录页。“访客播放设置”决定访客能用哪些播放方式、看哪些分类。"
  echo "  7. 进“设置”：五个模块各管各的，改了哪个模块，哪个模块底部才出现“撤销 / 保存更改”；“转码”模块已独立到“播放设置”页。"
  echo "     把站点名称改掉并保存，浏览器标签页上的标题立刻跟着变，不用重启。"
  echo "     端口、缓存目录是灰色的只读项；“网络”里的“当前连接识别为”写着这次访问被识别成的地址和协议。"
  echo "     下拉框点开是圆角的浮层；“登录有效期”“观看历史保留”选“自定义”后可以直接填天数，"
  echo "     “远端代理并发”“保留份数”直接填数字；“播放设置”页的“同时转码上限”同样有“自定义”。"
  echo "  8. “备份与维护”里点“开始备份”，几秒后显示“上次备份 刚刚”，“查看全部”里能看到备份文件。"
  echo "  9. “关于”里点“检查更新”：只有这一下会联网（访问 GitHub）。仓库还没有发布正式版本时会如实这样写；"
  echo "     断网时点它，会提示无法连接到更新服务器。"
  echo " 10. 回到“概览”的最近活动：能看到新建用户、重置密码、访客观看开关、设置已更新这些记录（里面没有密码）。"
  echo " 11. 把浏览器窗口拉窄看平板和手机上的布局；用手机看时把 HOST=0.0.0.0 加在启动命令前，"
  echo "     再用手机打开 http://这台电脑的局域网IP:$port/console 。"
fi
if [ "$stage" = 11 ]; then source scripts/stage11-howto.sh; fi
echo
echo "本次数据目录：$data_dir"
if [ "$stage" = 10 ]; then
  echo "掉盘演练只动演示副本，不用拔真实硬盘："
  echo "  1. 打开 http://localhost:$port ，在“恢复演练”里播放《归航》，记一下位置。"
  echo "  2. 在文件管理器里打开 $demo_root ，把 online 改名为 offline。"
  echo "  3. 留在播放页，等它提示‘暂时读不到影片文件’，再把 offline 改回 online。"
  echo "     播放页最多约半分钟会自动接着放，无需重扫；/console 的最近活动能看到这次故障。"
fi
echo "看完后按 Ctrl+C 停止。再次运行会使用另一个全新的数据目录。"
wait "$server"

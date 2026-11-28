# 阶段 13 · 浏览器与真机播放复验

## 三种浏览器的完整功能测试

在项目根目录用 Git Bash 或 Linux Bash 执行。需要 Go、Node.js、FFmpeg 和 Docker。先跑完一条，再跑下一条；特别是长片和计时测试，不要与万级片库、多人并发等测量同机并跑。

```bash
bash scripts/verify-stage13.sh chromium firefox
bash scripts/verify-stage13-webkit.sh
```

每个浏览器从新的临时站点开始。除账户和后台操作外，还真的解码影片、拖动播放条、离开再从继续观看进入、重试缺失的片源。390 像素测的是按钮和播放流程能不能用，不是多宽度视觉审查。结束时检查媒体文件内容是否改变。

第二条命令使用 Ubuntu + 官方 Playwright WebKit 和媒体解码组件，启动时不连接外网、不挂载自己的媒体或数据目录。它不能替代 Mac 或 iPhone 上的 Safari。Windows 版 Playwright WebKit 在这台电脑上虽然报告能播 H.264，实际不能解码，也不能播放转封装 HLS；不能用它确认视频播放通过。若已有 Linux amd64 成品，可用 `SKIP_BUILD=1 bash scripts/verify-stage13-webkit.sh`，或用 `CINESAIL_TEST_BIN` 指定程序的绝对路径。

## 给手机、平板和 Safari 的操作单

1. 手机、平板、Mac 与电脑连同一个**可信的局域网**。在电脑上查自己的局域网 IP。把下一条命令里的 `192.168.1.20` 换成它：`HOST=0.0.0.0 REMOTE_HOST=192.168.1.20 bash scripts/verify-stage7.sh --guest`。按提示等待扫描结束。不要配置公网端口转发，不要在个人片库上演练。
2. 每台设备打开 `http://电脑的局域网IP:7246`。搜「长夜航行」，点播放，拖过一分钟后暂停、继续。用终端给的测试管理员账号登录，再做一次；返回首页应出现「继续观看」，再点应接着刚才的位置播。访客不会留下这条记录。
3. 在「播放实验」中看 `h264-aac.mp4`（直接播放）、`h264-aac.mkv`（重新封装）、`mpeg4-mp3.avi`（视频转码）。留意起播快慢、拖到没有缓冲的位置后是否在 5 秒内恢复、声音是否对得上画面。视频转码这项用管理员账号；按默认访客权限看到「没有这项权限」才是正确结果。
4. 手机试横竖屏、进入和退出全屏、锁屏再解锁、画中画、触摸拖动；平板同样浏览分类、打开详情和播放，确认横竖屏下能操作。暂停三分钟再继续。逐台记下系统、浏览器、素材、显示的播放方式和异常，不把缩窄电脑窗口当成真机。
5. Mac Safari 另试 `hevc10-aac.mkv`、`remote-HLS`、`gop2.mkv`、`gop10.mkv`；后两部各播放十分钟，对照画面时间码和声音，再拖往片尾。`multi-audio.mkv` 切第二条音轨；`subs-text.mkv` 切换内嵌 / 外挂字幕，确认文字正常；`subs-pgs.mkv` 选图形字幕；`4k-high.mkv` 切到 480p。切换前后应在同一位置。搜「短途」，把第一集拖到片尾，等十秒看是否自动接第二集。其他格式与权限的预期见 [播放验收矩阵](07-playback.md#11-验收矩阵)。
6. 完成后在开演练的终端按 Ctrl+C。测试账户只用于这次本机演练，**不要在正式站复用**。

## 复跑桌面格式矩阵

先在一个终端运行 `bash scripts/verify-stage7.sh --guest`；以下命令用第二个终端。前面的功能测试把指定版本 Playwright 放在 `dist/stage13-tools`（已有独立安装时，把 `PLAYWRIGHT_CORE` 指向它）。`chrome` 用已安装的 Google Chrome，`firefox` 用对应版本的 Playwright Firefox。

```bash
export PLAYWRIGHT_CORE="$(node -p "require.resolve('./dist/stage13-tools/node_modules/playwright-core')")"
read -rs -p '输入临时测试站打印的管理员密码：' CINESAIL_QA_PASSWORD; echo; export CINESAIL_QA_PASSWORD
node tools/stage13/playback-matrix.mjs http://127.0.0.1:7246 chrome formats
node tools/stage13/playback-matrix.mjs http://127.0.0.1:7246 firefox formats
```

`formats` 核对全权限与受限访客、内嵌和 GBK 外挂字幕的实际文字、图形字幕、音轨、画质、版本、远端直连 / 代理、选集面板和片尾自动接续。`long` 对两条关键帧素材各连续播放 10 分钟并检查拖动；`pause` 对四种播放方式各暂停 3 分钟再确认继续出帧；`startup` 对每种方式测 5 次，从点击到可见画面取中位数；`close` 检查关闭页面后该会话的 FFmpeg 与目录是否在 15 秒内消失，需要把 `CINESAIL_MATRIX_CACHE` 设为**本次演练**的缓存目录。也可以只测命名的一部，例如 `node tools/stage13/playback-matrix.mjs http://127.0.0.1:7246 chrome long gop10.mkv`。这些长项不在普通单元测试里运行。

想一次验完暂停与回收，可以给 `close` 加上环境变量 `CINESAIL_MATRIX_PAUSE_BEFORE_CLOSE=1`：每一部暂停三分钟，确认继续出帧后才关页，验证回收后才开下一部。

回收检查只统计本机临时站点启动的 FFmpeg 子进程，不会结束任何进程。Windows 按监听端口找到服务进程，Linux / macOS 默认用 `lsof`，也可以设置 `CINESAIL_MATRIX_PID` 指明临时服务的进程号。`startup` 的小片段不代替 1080p 软件转码性能测量；后者用 `bash scripts/measure-stage10.sh startup`。

## 2026-11-28 记录与边界

- 独立临时站的 Windows Chromium、Windows Firefox、Linux WebKit 的完整功能结果见阶段 13 验收记录。Windows 本机的 Google Chrome 158、Firefox 159 另外用生成的「播放实验」片库跑过格式矩阵，不靠返回码判断播放，而是检查画面帧连续前进。Chrome 对 HEVC 10 位重新封装；Firefox 先报告能解码但实际失败，全权限时自动切视频转码，受限访客看到无权限提示。两者都验证过音轨、字幕文字与烧录、画质和版本位置、远端 MP4/HLS 代理与直连、以及下一集自动接续。
- 初次 10 分钟走查：Firefox 的 2 秒 / 10 秒关键帧两片各播放超 600 秒，中途均无等待事件；拖至第 688 秒后分别约 0.84 / 0.81 秒继续。Chrome 同样完成，两片中途各有 1 次等待；拖动后分别约 0.66 / 0.45 秒继续。两浏览器把转封装暂停三分钟后都能恢复；Firefox 另验证了四种模式各暂停三分钟再继续。
- 在候选程序上复测 Chrome 的两条素材：2 秒 / 10 秒关键帧分别向前播放 601.24 / 600.31 秒，开始观察后至拖动前均为 **零等待事件**；从第 688 秒继续出帧耗时 473 / 501 毫秒。此轮不是独占整台电脑的基准，不用它推算设备容量。
- 在最终 Windows 候选程序上，Chrome 和 Firefox 都对直接播放、重新封装、仅音频转码、视频转码各实际暂停三分钟，恢复后确认画面重新向前播放。单独串行测关页后的释放：按上述四种方式，Chrome 分别 **1.30 / 1.28 / 1.26 / 1.27 秒**，Firefox **1.21 / 1.35 / 1.54 / 2.38 秒**，均小于 15 秒。判据为该会话的目录消失，且操作系统中**该临时站进程**名下没有 FFmpeg；所记时间包括查询系统进程的开销。演练停止前也没有 ffprobe 或遗留工作目录。
- 多场媒体负载同机重叠时，有过桌面增补用例超时，不能用这种环境判断单路性能，也不记作全部实机项目通过。浏览器自动测试不证明人耳听到的音画同步；Mac Safari、iPhone、Android 手机和平板仍须按上面的操作单亲验。

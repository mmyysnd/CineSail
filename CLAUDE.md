# CineSail · 影帆

轻量、美观、播放体验优先的自托管在线视频网站。单个 Go 程序 + 内嵌 Vue 前端 + SQLite + FFmpeg，部署在 Linux 服务器上（Docker 或源码安装）。

> 本文件是每个新会话的入口。动手之前先读完本文件，再按「开工流程」读对应文档。

## 与项目主人协作

- 项目主人没有编程和建站经验。**始终用中文交流**，用平实的话解释做了什么、为什么、怎么验证，不堆术语。
- 需要主人决定的事情，只问真正属于产品取舍的问题，并给出推荐选项；技术细节自行按规范决定。
- 任何会**明显改变使用体验或功能范围**的调整，必须明确告诉主人，并同步更新 `docs/00-overview.md` 的「调整记录」。
- 提交（commit）在每个阶段验收通过后进行；**推送（push）、发布镜像、打 tag 只在主人明确要求时进行**。

## 文档地图

| 文档 | 内容 |
|---|---|
| [docs/00-overview.md](docs/00-overview.md) | 产品定义、功能范围、取舍与调整记录（需求基线） |
| [docs/01-architecture.md](docs/01-architecture.md) | 技术栈、总体架构、目录结构、工程约定 |
| [docs/02-frontend-design.md](docs/02-frontend-design.md) | 前端设计规范（从 `ui-reference/` 提取的视觉与交互基准） |
| [docs/03-frontend-engineering.md](docs/03-frontend-engineering.md) | 前端工程结构、页面清单、状态闭环、多语言与主题实现 |
| [docs/04-data-model.md](docs/04-data-model.md) | 数据库表结构与数据目录 |
| [docs/05-api.md](docs/05-api.md) | HTTP API 约定与接口清单 |
| [docs/06-media-library.md](docs/06-media-library.md) | 媒体分类、扫描与识别规则（命名、多版本、字幕、NFO、图片、.strm） |
| [docs/07-playback.md](docs/07-playback.md) | 播放决策、直接播放、转封装与转码、远端代理、字幕 |
| [docs/08-operations.md](docs/08-operations.md) | 账户与安全、资源管理、自动维护、故障处理 |
| [docs/09-deployment.md](docs/09-deployment.md) | Docker / GHCR / 安装脚本 / 反向代理 / 发布流程 / README 要求 |
| [docs/10-testing.md](docs/10-testing.md) | 测试策略、测试素材、各阶段验收方式 |
| [docs/plugin-spec.md](docs/plugin-spec.md) | 《CineSail 插件开发规范与接口协议》 |
| [docs/roadmap.md](docs/roadmap.md) | **分阶段实施计划与进度**（每个会话从这里领任务） |

`ui-reference/` 是已定稿的纯前端交互原型，是视觉风格、布局比例和交互质感的**最高基准**。它只读：不要修改，不要把它的代码结构当作正式实现的约束。预览方式：`node ui-reference/serve.mjs` → http://localhost:4173 （后台在 `/console`）。

## 开工流程（每个新会话）

1. 读 `docs/roadmap.md`，找到状态为「进行中」或第一个「未开始」的阶段，确认它的前置阶段已完成。
2. 读该阶段「必读文档」列出的章节；涉及界面时同时打开 `ui-reference/` 对应页面和源码对照。
3. 只做该阶段范围内的事。发现规范有缺漏或矛盾时：先按「总体原则」做出合理决定，把决定写回对应文档，再实现；属于产品取舍的，停下来问主人。
4. 完成后逐条对照该阶段「验收标准」自测，运行全部测试。
5. 收尾：更新 `docs/roadmap.md` 的阶段状态与「完成记录」；让文档与实现保持一致；更新 `CHANGELOG.md`；向主人汇报并给出亲自验证的步骤。

## 不可违反的规则

1. **界面文案是最终上线文案**。不出现开发说明、占位文字、内部思考、"TODO"、"示例数据"。所有可见文字走多语言模块，中文和英文同时提供。
2. **前台不展示任何管理入口**。后台只在 `/console`，管理员登录后可用。
3. **初始化完成后永久关闭初始化入口**，不提供任何重新打开的界面或接口。
4. **网站从不写入、移动、删除媒体文件夹里的任何文件**（包括 `.strm`、NFO、图片）。所有生成物只写数据目录。
5. **代理只转发服务端已知的地址**（来自 `.strm` 或插件解析结果），绝不接受浏览器传来的任意地址。
6. 视觉实现以 `ui-reference/` 为准：颜色、圆角、间距、动效时长直接取原型的 CSS 变量和数值，不凭感觉重写。
7. 所有颜色、圆角、间距、动效都通过 CSS 变量使用，不在组件里写死颜色值。
8. 依赖从简：新增第三方依赖前先确认标准库或现有依赖做不到，并记录在 `docs/01-architecture.md` 的依赖清单里。
9. 代码保持跨平台可编译运行（Windows / macOS / Linux），正式支持的部署目标是 Linux amd64 与 arm64。

## 常用命令

在项目根目录、Git Bash（或 WSL）里运行：

```
scripts/dev.sh        # 启动开发环境：后端 http://localhost:7245 + 前端热更新 http://localhost:5173（开发时打开后者）
scripts/test.sh       # 运行全部测试：Go 静态检查与测试 → 安装器和发布规则 → 前端类型、lint、格式、文案、单元测试
scripts/build.sh      # 构建单文件程序（含内嵌前端）→ dist/cinesail（Windows 上是 dist/cinesail.exe）
bash scripts/verify-stage2.sh # 构建后用全新数据目录启动阶段 2 验证，地址 http://localhost:7246
bash scripts/verify-stage4.sh # 一条命令看前台：构建、备好演示片库与管理员账户（admin / cinesail-demo），地址 http://localhost:7246；加 --guest 看不登录时的样子，SKIP_BUILD=1 跳过构建
bash scripts/verify-stage5.sh # 同上，另给管理员放几条演示用的收藏与观看记录，用来试搜索和“我的”；启动后会列出可以试的搜索词
bash scripts/verify-stage6.sh # 同上，另备几样专门试播放器的内容（带字幕的长电影、两集短剧、需要转码的老格式、远端 .strm）；启动后会列出怎么试。另占用 7247 端口扮演"远端地址"
bash scripts/verify-stage7.sh --guest # 同上，增加“播放实验”分类：带时间码的四种播放方式、内嵌与图形字幕、双音轨、长 GOP 与远端 HLS；用手机试可设置 HOST=0.0.0.0、REMOTE_HOST=电脑的局域网 IP
bash scripts/verify-stage8.sh # 看管理后台（地址栏输入 /console）：内容同 verify-stage6.sh，但“纪录片”分类留给主人在后台亲手新建，另备一个普通用户（viewer / cinesail-demo）用来试“普通用户进不了后台”；启动后会列出怎么试，用手机看可设置 HOST=0.0.0.0
bash scripts/verify-stage9.sh # 看后台的“用户”与“设置”：内容同 verify-stage6.sh，四个分类都建好，普通用户留给主人在后台亲手新建；启动后会列出怎么试（新建受限用户、重置密码、访客开关、各项设置、立即备份、检查更新），用手机看可设置 HOST=0.0.0.0
bash scripts/gen-fixtures.sh # 生成完整测试媒体和演示片库；加 --quick 只生成演示所需素材；加 --showcase 只生成看界面用的演示片库（testdata/showcase）；加 --playdemo 只生成试播放器用的片库（testdata/playdemo）
bash scripts/verify-stage10.sh # 用演示副本试掉盘与自动续播，终端会打印可以安全改名的测试文件夹；不需要拔真实硬盘
bash scripts/verify-stage11.sh # 试插件：内容同 verify-stage6.sh，另备三部没有简介和海报的电影、一部 demo:// 地址的影片，并把三个示例插件打好包（终端会打印所在文件夹）；启动后会列出怎么试
bash scripts/verify-stage12.sh # 用 Docker 在本机试部署：临时片库、空白站点、自动分配本机端口；向导目录填 /media。按回车清理，只查启动加 --check；正式部署见 README.md
bash scripts/verify-stage13.sh chromium firefox # 用全新站点和合成片库验收前后台、真实播放与窄屏操作；不做多宽度视觉审核
bash scripts/verify-stage13-webkit.sh # Linux Docker 内用带视频解码的 WebKit 跑同一套用例；不是 Safari 真机
bash scripts/verify-stage13-soak.sh --smoke # 约一分钟的长测演习；与主人约好连续开机时段后才用 --24h
bash scripts/verify-install.sh dist/cinesail-linux-amd64 # 在隔离的 Debian 13 / Ubuntu 24.04 容器中演练安装、升级失败回滚及卸载；需要支持 Linux 特权容器的 Docker
bash scripts/package-release.sh 0.0.0-local.1 # 构建并校验两个 Linux 架构的本地安装包 → dist/release，不发布
go run ./tools/packplugin --out <输出的 .csplugin 文件> <插件文件夹> # 校验一个插件文件夹并压成插件包（verify-stage11.sh 会自动调用）
bash scripts/gen-library.sh --movies 6000 --episodes 4000 # 生成一万文件的规模测试片库
go run ./tools/scanreport --kind movie --path testdata/library/movies # 只读识别电影清单；剧集用 series，普通视频用 video
go run ./tools/genpinyin --src <放着 pinyin-data 两个文件的目录> # 重新生成搜索用的汉字拼音表（平时不需要；要补多音字时改 tools/genpinyin/polyphones.txt 后运行）
go run ./tools/demodata --data <验证用的数据目录> --user admin # 往验证用的数据目录里放演示用的收藏与观看记录（播放功能做好之前看“我的”用；verify-stage5.sh 会自动调用）
go run ./tools/demodata --data <验证用的数据目录> --add-user viewer --password <密码> # 在验证用的数据目录里建一个普通用户（后台的用户管理页做好之前用；verify-stage8.sh 会自动调用）

GOOS=linux GOARCH=amd64 scripts/build.sh   # 交叉编译 → dist/cinesail-linux-amd64
GOOS=linux GOARCH=arm64 scripts/build.sh   # 交叉编译 → dist/cinesail-linux-arm64
SKIP_WEB=1 scripts/build.sh                # 跳过前端构建，直接用已有产物
VERSION=0.1.0 scripts/build.sh             # 指定版本号（默认取自 Git）

dist/cinesail.exe                # 启动服务（等同于 serve），默认 http://localhost:7245
dist/cinesail.exe version        # 打印版本、插件接口版本、FFmpeg 版本
dist/cinesail.exe health         # 检查本机服务是否正常（正常时退出码 0）
dist/cinesail.exe plugin validate plugins/examples/player-skip # 安装前校验一个插件文件夹或插件包
dist/cinesail.exe reset-password admin --data ./data # 隐藏输入新密码，撤销旧登录，可在服务运行时执行
dist/cinesail.exe backup --data ./data # 在线备份数据库，输出备份文件路径
dist/cinesail.exe restore <备份文件> --data ./data # 停止服务后恢复，保留被替换的旧库

cd web && npm run format         # 自动整理前端代码格式（format:check 不通过时用）
cd web && npm run i18n:check     # 文案检查：中英文语言包的键、参数是否一致（已包含在 scripts/test.sh 里）
```

`ui-reference/` 不在 Git 仓库里（主人决定不公开），只存在于主人的电脑上。

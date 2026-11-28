# 01 · 架构与工程约定

## 1. 一句话架构

**一个 Go 程序**，内嵌前端页面，用 **SQLite** 存数据，需要时调用 **FFmpeg** 处理视频，用内嵌的 JavaScript 沙箱运行**插件**。没有其他常驻进程，没有外部数据库、缓存或消息队列。

```
浏览器（Vue 单页应用 + Artplayer）
        │  HTTP：/api/*  JSON 接口      /api/stream/*  视频流      其余路径 → 前端页面
        ▼
┌──────────────────────── cinesail（单个进程） ────────────────────────┐
│  HTTP 层：真实 IP 识别 · 会话 · 权限 · 压缩 · 静态资源                 │
│  ───────────────────────────────────────────────────────────────── │
│  账户与权限   媒体库与扫描   播放决策与会话   搜索   图片   设置         │
│  任务调度（自动维护）   活动日志   系统状态   插件宿主（JS 沙箱）       │
│  ───────────────────────────────────────────────────────────────── │
│  SQLite（数据目录）        缓存目录（转码分段、缩略图）                 │
└───────────┬─────────────────────────────┬──────────────────────────┘
            │ 只读                         │ 按需启动、空闲即停
        媒体文件夹                     ffmpeg / ffprobe 子进程
```

## 2. 技术栈

| 层 | 选择 | 为什么 |
|---|---|---|
| 后端语言 | **Go**（当前稳定版 1.27） | 编译成单个文件、无运行时依赖；空闲内存几十 MB；交叉编译 amd64 / arm64 简单；标准库自带成熟的 HTTP 服务 |
| HTTP | 标准库 `net/http`（含方法与路径模式路由） | 不需要框架 |
| 数据库 | **SQLite**，驱动 `modernc.org/sqlite`（纯 Go） | 零运维、单文件、便于备份；纯 Go 驱动不需要 C 编译器，交叉编译与静态链接无障碍 |
| 视频处理 | **FFmpeg / ffprobe** 子进程（要求 ≥ 6.1，推荐 jellyfin-ffmpeg 8.x） | 事实标准。jellyfin-ffmpeg 自带硬件加速驱动与色调映射补丁，并提供 amd64 / arm64 的 deb 包和便携包 |
| 流媒体协议 | 直接播放用 HTTP Range；转封装 / 转码用 **HLS（fMP4 分段）** | 所有现代浏览器可播（Safari 原生，其余经 hls.js） |
| 前端框架 | **Vue 3.5 + TypeScript + Vite 8**，Vue Router，Pinia | 模板接近 HTML，结构清晰，生态成熟。不使用仍在候选发布阶段的 Vue 3.6 Vapor 模式 |
| 样式 | **原生 CSS + CSS 变量**，直接沿用原型的设计令牌 | 主题切换就是换一组变量；不引入 Tailwind 或组件库，避免与原型质感偏离 |
| 播放器 | **Artplayer 5.3.x** + **hls.js** | 需求指定 Artplayer；hls.js 负责非 Safari 浏览器的 HLS |
| 插件运行时 | **goja**（纯 Go 的 JavaScript 引擎）+ 浏览器端 ES 模块 | 插件是一个与 CPU 架构无关的 zip 包；JS 是最多人（和 AI）会写的语言；纯 Go 不破坏单文件部署。详见 `plugin-spec.md` |
| 文件监听 | `github.com/fsnotify/fsnotify` | Linux inotify 的标准封装 |
| 密码散列 | `golang.org/x/crypto/argon2`（Argon2id） | 当前推荐算法 |
| 图片缩放 | 标准库 `image/*`（双线性缩放；片库内可回退原图，登录页海报墙只给小图） | 纯 Go，无需 libvips |

**版本原则**：阶段 0 建立工程时取各依赖当时的最新稳定版，写入 `go.mod` 与 `package.json` 并提交锁文件；之后只在有明确理由时升级。

### 依赖清单（新增依赖必须登记在此）

后端：`modernc.org/sqlite`、`github.com/dop251/goja`、`github.com/fsnotify/fsnotify`、`golang.org/x/crypto`、`golang.org/x/sys`（操作系统文件锁与内存检测）、`golang.org/x/term`（隐藏命令行密码输入）、`github.com/andybalholm/brotli`（文本 br 压缩）、`golang.org/x/image`、`golang.org/x/text`（语言标签与 Unicode 归一化；阶段 5 的搜索用它做兼容分解，标准库没有 Unicode 归一化）。

前端运行时：`vue`、`vue-router`、`pinia`、`artplayer`、`hls.js`。
前端开发时：`vite`、`@vitejs/plugin-vue`、`typescript`、`vue-tsc`、`vitest`、`@playwright/test`、`eslint` 及其 Vue / TypeScript 插件、`prettier`。

#### 实际使用的版本

阶段 0（2026-11-24）建立工程时取的版本。精确版本以 `go.mod` 与 `web/package.json` 为准（都写成固定版本，并提交了 `web/package-lock.json`）；后续阶段首次引入某个依赖时在此补记。

| 类别 | 依赖 | 版本 |
|---|---|---|
| 工具链 | Go | 1.27 |
| 工具链 | Node.js（构建前端用，不随程序分发） | 最低 24、CI 用 24、Docker 构建用 26 LTS |
| 浏览器验收工具（可选） | `playwright-core`（操作独立浏览器验证关键流程、HTTPS 登录与真实解码，不随站点安装） | 阶段 12、13 验收用 1.65.1 |
| 后端（阶段 2） | `modernc.org/sqlite` | v1.63.0 |
| 后端（阶段 2） | `golang.org/x/crypto` | v0.59.0 |
| 后端（阶段 2） | `golang.org/x/sys` | v0.50.0 |
| 后端（阶段 2） | `golang.org/x/term` | v0.48.0 |
| 后端（阶段 2） | `github.com/andybalholm/brotli` | v1.3.0 |
| 后端（阶段 3） | `github.com/fsnotify/fsnotify` | v1.10.1 |
| 后端（阶段 5） | `golang.org/x/text` | v0.44.0 |
| 后端开发时 | `honnef.co/go/tools/cmd/staticcheck`（用 `go run …@版本` 调用，不写进 `go.mod`） | v0.8.2 |
| 前端运行时 | `vue` | 3.5.46 |
| 前端运行时 | `vue-router` | 5.5.1 |
| 前端运行时 | `pinia` | 4.1.0 |
| 前端运行时 | `artplayer` | 5.3.0（播放器内核，单独分包） |
| 前端运行时 | `hls.js` | 1.7.4（仅在需要 MSE 播放 HLS 时加载；原生播放器与 Artplayer 本身不能在这些浏览器里解析 HLS） |
| 前端开发时 | `vite` | 8.3.8 |
| 前端开发时 | `@vitejs/plugin-vue` | 6.0.11 |
| 前端开发时 | `typescript` | 6.0.3 |
| 前端开发时 | `vue-tsc` | 3.3.14 |
| 前端开发时 | `vitest` | 5.1.1 |
| 前端开发时 | `eslint` | 10.15.0 |
| 前端开发时 | `eslint-plugin-vue` | 10.12.1 |
| 前端开发时 | `typescript-eslint` | 8.74.0 |
| 前端开发时 | `@vue/eslint-config-prettier`（让 ESLint 与 Prettier 的规则不打架） | 10.2.0 |
| 前端开发时 | `prettier` | 3.10.1 |
| 前端开发时 | `@types/node`（`vite.config.ts` 的类型，与 Node 24 对应） | 24.12.0 |

说明：

- **TypeScript 用 6.0 而不是最新的 7.0**：代码规范检查工具 `typescript-eslint` 8.74 只支持到 TypeScript 6.0。等它支持 7.x 后再升级。
- `@playwright/test` 等后续依赖在用到它们的阶段再引入并补记版本。
- `go.mod` 让 `go vet ./...`、`go test ./...` 跳过前端依赖 `web/node_modules/`、运行数据 `data/` 和构建产物 `dist/`；不遍历正在被播放器回收的临时目录，也不测试安装演练保存的旧源码。
- 阶段 2 新增依赖的原因：标准库不提供 SQLite 驱动、Argon2id、跨平台操作系统文件锁与终端隐藏输入，也不提供 Brotli 编码器；其余路由、日志、JSON、随机数、gzip 均使用标准库。没有新增前端依赖。
- 阶段 3 使用 `fsnotify` 实现 Linux、Windows、macOS 的目录事件监听：标准库没有可跨平台使用的文件事件接口。图片缩放使用标准库双线性采样，未引入 `x/image`；只有通过片库权限检查的图片接口可回退到原文件。

不使用：ORM、Web 框架、UI 组件库、CSS 框架、状态机库、日期库（用 `Intl`）、图标库（沿用原型的图标集）。

> goja 的备选是 Grafana 维护的分支 sobek（接口基本兼容）。若阶段 11 发现 goja 缺少必需的语言特性，可以换用，并更新本节。
>
> 阶段 11 落实：goja 够用，没有换，也没有为插件系统新增别的依赖（压缩包、XML、哈希都用标准库）。插件宿主在 `internal/plugin`；定时任务的周期计算挪到了不依赖其他内部包的 `internal/schedule`，供自动维护与插件任务共用；`tools/packplugin` 是把插件文件夹压成插件包的小工具（验证脚本用）。

## 3. 目录结构

```
CineSail/
├─ CLAUDE.md                 会话入口
├─ README.md                 面向使用者：简介、部署、更新、备份
├─ CHANGELOG.md  LICENSE
├─ go.mod  go.sum
├─ cmd/cinesail/main.go      程序入口与子命令
├─ internal/
│  ├─ app/                   组装依赖、启动、优雅退出
│  ├─ config/                启动参数（环境变量与命令行）
│  ├─ db/                    连接、迁移、事务助手；migrations/*.sql
│  ├─ settings/              站点设置：读写、内存缓存、变更通知
│  ├─ auth/                  用户、密码、会话、播放设置、登录限流
│  ├─ setup/                 一次性初始化事务、只读目录浏览与检查
│  ├─ library/               分类、条目查询、进度与收藏
│  ├─ scanner/               遍历、差异比对、命名识别、NFO、本地图片、文件监听
│  ├─ media/                 ffprobe 封装、媒体信息模型、截图
│  ├─ playback/              浏览器能力判定、播放决策、播放会话、直出与代理、字幕
│  ├─ transcode/             ffmpeg 进程管理、硬件加速探测、参数构建、分段缓存
│  ├─ images/                图片缩放与磁盘缓存
│  ├─ search/                内存索引与模糊匹配
│  ├─ plugin/                插件宿主：包校验、清单、运行时、宿主 API、扩展点调度
│  ├─ tasks/                 调度器与自动维护任务
│  ├─ sysinfo/               CPU、内存、网络统计
│  ├─ activity/              活动日志
│  ├─ httpx/                 路由、中间件、错误格式、SPA 静态服务
│  ├─ api/                   HTTP 处理器，按领域分文件
│  └─ webui/                 embed.go + dist/（前端构建产物，不入库）
├─ web/                      前端源码（结构见 03-frontend-engineering.md）
├─ plugins/
│  ├─ examples/              示例插件（同时是插件宿主的测试素材）
│  └─ types/                 插件接口的 TypeScript 类型定义
├─ tools/                    开发期工具（如识别结果清单 scanreport），不进入正式程序
├─ deploy/                   Dockerfile、docker-compose.yml、install.sh、systemd 单元、反代示例
├─ scripts/                  dev / test / build / 生成测试素材
├─ testdata/                 命名用例、NFO 样本、目录树夹具
├─ docs/                     技术文档
├─ ui-reference/             设计原型（只读；只保留在主人的电脑上，不进入 Git 仓库）
└─ .github/workflows/        ci.yml、release.yml
```

### 包的依赖方向

```
api → (auth, library, playback, plugin, tasks, settings, search, images, activity, sysinfo)
playback → transcode, media, library, auth, plugin
scanner → media, library, plugin
所有领域包 → db, settings
```

- `api` 只做三件事：解析与校验参数、检查权限、调用领域包并把结果转成 JSON。业务规则不写在 `api` 里。
- 领域包之间通过小接口解耦，不出现循环依赖。`db` 不依赖任何领域包。
- `internal/` 之外不放业务代码。

### 条目可见性的单一入口

"谁能看到哪些分类里的内容"只在一个地方决定：`internal/library` 的 `Viewer`。

- 每个请求在 `api` 层用 `Server.viewer(r)` 取一次访问者：登录用户用自己的播放设置，未登录用访客设置；管理员看得到全部分类。
- `Viewer` 带着可见分类的列表，并生成唯一的一段查询条件（文件仍在，且所属分类可见）。**所有返回条目的查询**——首页、分类列表、详情、分集、相关推荐、图片、人物头像、收藏与已看的写入、搜索（预览、结果页、"大家在搜"、点击上报）、收藏列表与观看历史，以及之后的播放——都必须接收 `Viewer` 并使用这段条件，不得自己另写可见性判断，也不得绕过它直接按 id 取条目。
- 不可见与不存在不作区分：一律 `404 not_found`，不泄露"这个条目存在但你看不到"。
- `Viewer` 的零值不含任何可见分类，查询一律查不到内容：忘记初始化只会少给，不会多给。
- 装配卡片的公共出口（`cards`）对传入的 id 再过一遍这段条件，上游查询即使有疏漏也不会把不可见的条目带出去。
- 搜索索引（`internal/search`）在内存里按媒体分类分片，自己不认识访问者：每次搜索只把 `Viewer` 里可见的分类交给它，命中的条目再经 `cards` 装配。演员的作品数也只算访问者看得到的条目，一部都看不到的演员不返回。规则见 `05-api.md` 第 6 节。拼音搜索用的读音表（`internal/search/pinyin.dat` 约 41 KB，加 `pinyin_gen.go` 里的音节表与多音字表）是生成后提交进仓库、编进程序的数据，不是运行时依赖：由 `tools/genpinyin` 从 pinyin-data 项目（MIT 许可，许可文本在 `tools/genpinyin/pinyin-data-LICENSE`）生成，多音字的补充清单在 `tools/genpinyin/polyphones.txt`。没有为此引入拼音库——需要的只是"字 → 读音"一张表，自己带上更小，也不多一个依赖。
- 不登录也能读到的内容（目前只有登录页海报墙）用"所有人"这个访问者：`PublicViewer` 只包含访客设置和每一个普通账户都看得到的分类，查询照样使用上面那段条件。

新增任何返回条目或其图片的接口时，照此接入，并在 `internal/api/browse_test.go` 的隔离测试里补上这条路径（海报墙的边界在 `internal/api/wall_test.go`）。

## 4. 进程模型与并发

- 一个进程，监听一个 HTTP 端口。
- 后台工作由 goroutine 完成：扫描器（每个分类同一时间最多一次扫描）、任务调度器、文件监听、播放会话看护、插件调用。
- **FFmpeg 子进程只在有人播放需要转封装或转码的内容、或需要探测与截图时存在**。空闲时进程数为 1。
- 所有后台工作都响应 `context` 取消。收到 SIGTERM / SIGINT 后：停止接收新请求 → 结束播放会话并终止 ffmpeg → 等待进行中的数据库写入 → 退出，总时限 10 秒。

### SQLite 使用约定

- 打开时设置：`journal_mode=WAL`、`synchronous=NORMAL`、`foreign_keys=ON`、`busy_timeout=5000`、`temp_store=MEMORY`。
- 两个连接池：**写连接 1 个**，**读连接默认 4 个**；页缓存预算分别为 8 MiB 和每个读连接 6 MiB，总计 32 MiB。借写连接与获取写锁有 5 秒等待上限，不给已经开始的事务强加 5 秒执行时间。在线备份从读连接取得一致快照，不占写连接。
- 扫描入库使用批量事务（每 200 条或每 2 秒提交一次），不长时间占用写连接。
- 迁移文件 `internal/db/migrations/0001_init.sql`、`0002_xxx.sql`…… 内嵌进程序，启动时按序号执行并记录在 `schema_migrations` 表。**已发布的迁移文件不得修改**，只能追加。迁移前自动备份一次数据库（见 `08-operations.md`）。
- 已有库启动时先只读检查版本并运行 `PRAGMA quick_check`；备份与恢复执行完整的 `PRAGMA integrity_check`。损坏、比程序新、或缺失却留有旧库痕迹时拒绝启动，不退回初始化。写事务采用 immediate 锁，初始化与账户保护规则在事务内复查。

## 5. 配置

### 5.1 启动参数（部署时决定，不在网页上修改）

| 环境变量 | 命令行 | 默认值 | 说明 |
|---|---|---|---|
| `CINESAIL_PORT` | `--port` | `7245` | 监听端口 |
| `CINESAIL_HOST` | `--host` | `0.0.0.0` | 监听地址 |
| `CINESAIL_DATA` | `--data` | `./data`（Docker 镜像内为 `/data`；安装脚本为 `/var/lib/cinesail`） | 数据目录 |
| `CINESAIL_CACHE` | `--cache` | `<数据目录>/cache` | 缓存目录，可指向更快或更大的磁盘 |
| `CINESAIL_FFMPEG` | `--ffmpeg` | 自动查找 | `ffmpeg` 所在目录或可执行文件路径；`ffprobe` 在同一目录 |
| `CINESAIL_LOG_LEVEL` | `--log-level` | `info` | `debug` / `info` / `warn` / `error` |
| `TZ` | — | 系统时区 | 决定定时任务的"每天 04:00"是哪个时区 |
| `CINESAIL_PLUGIN_DEV` | — | 不设置 | 仅用于插件开发：指向一个存放未打包插件的目录，见 `plugin-spec.md` 第 15 节。正式环境不要设置 |

FFmpeg 自动查找顺序：`CINESAIL_FFMPEG` → `/usr/lib/jellyfin-ffmpeg/` → 程序同目录 → `PATH`。找不到时程序仍然启动，直接播放可用，需要 FFmpeg 的功能给出明确提示，并在后台「关于」里显示"未找到 FFmpeg"。

### 5.2 运行时设置（在后台修改，立即生效，无需重启）

全部存在数据库 `settings` 表里，键与默认值见 `04-data-model.md` 第 3 节。`settings` 包在内存中缓存一份，修改后发出变更通知，相关模块（调度器、转码管理器、HTTP 层）订阅并即时应用。

### 5.3 子命令

```
cinesail                        等同于 cinesail serve
cinesail serve                  启动服务
cinesail version                打印版本、插件接口版本、FFmpeg 版本
cinesail health                 请求本机的 /api/health，正常时退出码为 0（供容器健康检查使用）
cinesail reset-password <用户名> 交互式重设密码（忘记管理员密码时的唯一找回方式）
cinesail backup [目标路径]       立即备份数据库
cinesail restore <备份文件>      用备份文件替换数据库（要求服务未在运行）
cinesail plugin validate <包>   校验插件包
```

## 6. HTTP 层约定

- 路径分配：`/api/*` 接口；`/api/stream/*` 媒体流；`/plugins/<id>/web/*` 插件前端资源；其余路径交给前端（见下）。
- 前端静态资源内嵌在程序里。带内容哈希的文件（`/assets/*`）返回 `Cache-Control: public, max-age=31536000, immutable`；`index.html` 返回 `no-cache`。找不到对应文件的非 `/api` 路径一律返回 `index.html`，由前端路由处理（包括 404 页）。两个例外：`/assets/` 下不存在的文件返回 404（否则浏览器会把页面当成脚本或样式来解析）；未定义的 `/api/*` 路径返回统一错误格式的 404（`not_found`），不落到前端页面。以点开头的文件不对外提供。
- 文本类响应支持 gzip 与 br；视频流与图片不压缩。
- 中间件顺序：恢复 panic → 请求日志 → 真实 IP 与协议识别 → 压缩 → 会话识别 → 路由 → 权限检查。
- **真实 IP 与协议**：只有当直连对端地址落在「受信任的反向代理」列表内时，才采用 `X-Forwarded-For`（从右向左取第一个不受信任的地址）和 `X-Forwarded-Proto`；否则忽略这些头，使用直连地址，协议按 `http`。得到的协议决定 Cookie 是否带 `Secure`。
- 所有对外链接使用相对路径，不依赖 `Host` 头拼接绝对地址。
- 安全响应头：`X-Content-Type-Options: nosniff`、`Referrer-Policy: same-origin`、`X-Frame-Options: SAMEORIGIN`、`Content-Security-Policy`（`default-src 'self'`；`img-src 'self' data: blob:`；`media-src 'self' blob: https: http:`；`connect-src 'self' https: http:`；`style-src 'self' 'unsafe-inline'`；`script-src 'self'`）。`media-src` 与 `connect-src` 放开是因为"浏览器直连远端媒体"需要。
- 首屏主题的内联脚本额外按内嵌 `index.html` 中精确内容的 SHA-256 放行；不启用脚本的 `unsafe-inline`。文本响应按 `Accept-Encoding` 的权重协商 br / gzip，设置 `Vary`；图片、视频、Range 与事件流不压缩。

## 7. 日志

- 使用标准库 `log/slog`，输出到标准输出，文本格式，一行一条；Docker 与 systemd 负责收集和轮转。
- 级别：`info` 记录启动、扫描起止、播放开始与方式、任务执行、插件安装与启停；`warn` 记录可自动恢复的问题；`error` 记录需要关注的失败。
- **不得记录**：密码、会话令牌、远端媒体地址中的查询参数、插件配置里标记为机密的字段。
- 管理员可见的"最近活动"是独立的活动日志（存数据库，带多语言文案键），不是进程日志。

## 8. 工程约定

### 8.1 Go

- `gofmt` + `go vet` + `staticcheck` 全部通过。
- 错误向上传递时用 `fmt.Errorf("做什么: %w", err)` 包装；面向用户的错误使用 `httpx` 里的错误类型，带稳定的错误码（见 `05-api.md`）。
- 接收 `context.Context` 作为第一个参数；不在结构体里存 context。
- 时间一律用 UTC 存储（Unix 秒，整数），展示时由前端按浏览器时区格式化。
- 文件路径用 `path/filepath`；不假设路径分隔符；不假设大小写敏感性。
- 表驱动测试；文件系统相关测试用 `t.TempDir()`。
- 导出标识符写注释；注释解释"为什么"，不复述代码。

### 8.2 TypeScript / Vue

- `strict` 模式；不使用 `any`（确需时写明原因）。
- 组件用 `<script setup lang="ts">`；一个文件一个组件；组件文件名大驼峰。
- 接口类型集中在 `web/src/api/types.ts`，与 `05-api.md` 一致。
- 组件里不写死颜色、圆角、阴影、时长，统一引用 CSS 变量。
- 所有可见文字通过 `t('key')`；新增文案必须同时提供中文和英文。

### 8.3 Git

- 主分支 `main`。提交信息用中文或英文均可，格式 `范围: 做了什么`（如 `scanner: 支持多集文件识别`）。
- 不提交：构建产物、`node_modules`、数据目录、缓存、测试生成的媒体文件、任何密钥。
- 阶段验收通过后提交；推送与发布只在主人要求时进行。

### 8.4 版本号

- 程序版本遵循语义化版本，1.0 之前为 `0.x.y`。版本号在构建时通过 `-ldflags` 注入。
- 插件接口版本是独立的整数（当前 `1`），规则见 `plugin-spec.md`。

## 9. 性能与资源目标

这些是验收时要测量的目标（参考机器：4 核 x86、4 GB 内存、机械硬盘；低配参考：2 核 ARM、1 GB 内存）。

| 指标 | 目标 |
|---|---|
| 空闲内存（1 万条目的片库，无人访问） | ≤ 80 MB |
| 空闲 CPU | ≈ 0%（无轮询式忙等） |
| 冷启动到可访问 | ≤ 2 秒 |
| 首页接口响应（1 万条目） | ≤ 100 ms |
| 搜索下拉响应 | ≤ 50 ms（1 万条目的片库有自动测试守着，见 `10-testing.md`） |
| 直接播放起播（本地文件，局域网） | ≤ 1 秒 |
| 转封装起播 | ≤ 3 秒 |
| 视频转码起播（软件编码 1080p，参考机器） | ≤ 6 秒 |
| 增量扫描（1 万个文件，无变化） | ≤ 30 秒 |
| 前台首屏脚本体积（gzip 后，不含播放器） | ≤ 120 KB |
| Docker 镜像体积（压缩后） | ≤ 200 MB（主要是 FFmpeg） |

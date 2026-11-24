# 03 · 前端工程规范

视觉与交互以 `02-frontend-design.md` 为准；本文规定前端代码怎么组织、每个页面接哪些数据、有哪些状态。

## 1. 工程结构

```
web/
├─ index.html                 含主题预设的内联脚本、favicon、theme-color
├─ package.json  vite.config.ts  tsconfig.json  eslint.config.js
├─ public/                    不经构建处理的静态文件（尽量为空）
├─ src/
│  ├─ main.ts                 创建应用、安装路由与状态、启动
│  ├─ App.vue                 根组件：按路由选择前台外壳 / 后台外壳 / 无外壳（播放、登录、向导）
│  ├─ styles/
│  │  ├─ tokens.css           设计令牌与主题变量（自原型 tokens.css 移植）
│  │  ├─ base.css             重置、排版、焦点、滚动条、选区
│  │  └─ components.css       全局基础类：btn / ibtn / glass / pop / menu / input / switch / seg / chip / tag / sk / ph / noart / empty
│  ├─ theme/                  主题注册表、切换（含 View Transitions）、跟随系统
│  ├─ i18n/
│  │  ├─ index.ts             t()、语言注册表、切换、按需加载
│  │  └─ locales/
│  │     ├─ zh-CN/{common,front,player,console}.ts
│  │     └─ en/{common,front,player,console}.ts
│  ├─ api/
│  │  ├─ client.ts            fetch 封装：错误归一化、401 处理、取消
│  │  ├─ types.ts             接口类型（与 05-api.md 一致）
│  │  └─ *.ts                 按领域分的调用函数：auth / library / items / search / me / playback / console*
│  ├─ stores/                 Pinia：site（站点信息与分类）、auth（当前用户）、prefs（主题、语言、播放器偏好）
│  ├─ router/                 路由表与守卫
│  ├─ components/
│  │  ├─ base/                Icon、Logo、Btn、Popover、Menu、Switch、Seg、Chip、Tag、Field、Drawer、Toast、Confirm
│  │  ├─ media/               Poster、WideCard、RankedCard、Scroller、MediaGrid、Art（图片容器 + 缺图兜底）、Skeleton*、EmptyState、ErrorState
│  │  └─ shell/               NavBar、SearchBox、SearchPopover、MobileSheet、LangMenu、ThemeToggle、UserMenu
│  ├─ views/
│  │  ├─ front/               Home、Library、Detail、Search、Me、NotFound
│  │  ├─ auth/                Login、Register、Setup、PosterWall
│  │  ├─ player/              PlayerView、artplayer 封装、TopBar、EpisodePanel、ErrorLayer、ResumeChip
│  │  └─ console/             ConsoleShell、Overview、Libraries、Users、Plugins、Settings、ConsoleLogin、各抽屉
│  ├─ composables/            useAsync、useInfiniteList、usePopover、useHotkeys、useScrollNav、useOnline、useCapabilities
│  ├─ plugins-host/           浏览器端插件加载与接口（见 plugin-spec.md 第 9 节）
│  └─ utils/                  format（时长、体积、码率、日期）、debounce、高亮
└─ tests/                     单元测试（vitest）与端到端测试（playwright）
```

构建产物输出到 `internal/webui/dist/`（由 Go 内嵌）。`vite.config.ts` 中开发服务器把 `/api` 与 `/plugins` 代理到后端 `http://localhost:7245`。

### 代码分割

| 包 | 内容 | 加载时机 |
|---|---|---|
| 主包 | 外壳、首页、分类、详情、搜索、我的、基础组件 | 首屏 |
| `player` | Artplayer、hls.js、播放页 | 首次进入播放页（在详情页空闲时预取） |
| `console` | 后台全部页面与 `console` 语言包 | 首次进入 `/console` |
| `auth` | 登录、注册、向导、海报墙 | 进入对应页面 |
| 语言包 | 每种语言每个命名空间一个文件 | 按当前语言加载 |

前台访问者永远不会下载后台代码。

## 2. 路由

使用 HTML5 History 模式（真实路径）。

| 路径 | 页面 | 外壳 | 访问条件 |
|---|---|---|---|
| `/` | 首页 | 前台 | 可浏览者 |
| `/lib/:id` | 分类页（查询参数：`genre`、`uhd`、`sort`） | 前台 | 可浏览者，且该分类对其可见 |
| `/item/:id` | 详情页（电影、剧集、普通视频；季与分集的 id 跳转到所属剧集并定位） | 前台 | 同上 |
| `/search` | 搜索结果（`q`、`type`、`sort`） | 前台 | 可浏览者 |
| `/me/favorites`、`/me/history` | 我的 | 前台 | 可浏览者（未登录显示引导） |
| `/play/:id` | 播放（`id` 为电影、分集或普通视频；可选 `v` 指定版本、`t` 指定起始秒） | 无 | 可浏览者 |
| `/login`、`/register` | 登录、注册 | 无 | 未登录；注册需已开放 |
| `/setup` | 初始化向导 | 无 | 仅在尚未初始化时 |
| `/console` | 概览 | 后台 | 管理员 |
| `/console/libraries`、`/console/users`、`/console/plugins`、`/console/settings` | 后台各页 | 后台 | 管理员 |
| `/console/login` | 控制台登录 | 无 | — |
| 其他 | 找不到页面 | 前台 | — |

**"可浏览者"** = 已登录用户，或在允许访客观看时的未登录访问者。

### 路由守卫（按顺序）

1. 启动时请求一次 `GET /api/bootstrap`（站点信息、是否已初始化、访客开关、当前用户、可见分类、语言与主题默认值）。完成前显示全屏的标志加载态。
2. 未初始化：除 `/setup` 外的任何路径都跳转 `/setup`。已初始化：访问 `/setup` 跳转 `/`。
3. `/console/*`：未登录或非管理员 → `/console/login`（保留目标路径）。
4. 前台页面：访客关闭且未登录 → `/login?next=原路径`。
5. 已登录访问 `/login`、`/register` → 跳转 `next` 或 `/`。
6. 任意接口返回 401（会话过期）→ 清除本地用户状态，按第 3、4 条处理，并提示原因。

`next` 参数只接受以 `/` 开头的站内路径。

## 3. 数据获取

- 不引入数据请求库。用一个小的组合函数 `useAsync(fn)` 统一产出 `{ data, loading, error, reload }`，页面据此渲染 加载 / 内容 / 空 / 错误 四态。
- `useInfiniteList` 负责分页列表：首屏骨架、触底加载、追加骨架、到底标记、出错重试。
- 路由离开时取消未完成的请求（`AbortController`）。
- 轻量缓存：`site` 状态保存分类列表与站点信息；首页各行数据在内存中保留 60 秒，返回首页时先显示旧数据再静默刷新，避免每次回首页都闪骨架。
- 改变服务端状态的操作（收藏、标记已看）采用乐观更新，失败时回滚并提示。
- 后台概览的实时数据通过轮询获取：页面可见时每 3 秒请求一次 `GET /api/console/overview/live`；页面不可见时暂停。扫描进度同理。

### API 客户端约定

- 所有请求走 `api/client.ts`：自动带 `X-Requested-With: CineSail`，JSON 编解码，把服务端错误 `{ error: { code, message } }` 转成 `ApiError`（含 `code`、`status`）。
- 界面提示根据 `code` 取多语言文案（`errors.<code>`），取不到时用通用文案。**不直接展示服务端的 `message`**（它是给日志看的英文）。
- 网络错误（请求未到达）统一为 `code = "network"`。

## 4. 多语言

- 自行实现的轻量模块（约百行），不引入第三方库。
- **语言注册表** `i18n/index.ts`：

  ```ts
  export const languages = [
    { id: 'zh-CN', name: '简体中文', hint: 'Chinese (Simplified)', load: () => import('./locales/zh-CN') },
    { id: 'en',    name: 'English',  hint: 'English',              load: () => import('./locales/en') },
  ]
  ```

  **新增语言 = 新增一个目录 + 在注册表加一行**，语言菜单自动出现新语言。
- 文案按命名空间分文件：`common`（通用、导航、类别、操作、错误）、`front`（前台各页）、`player`、`console`。键为扁平的点分字符串（`detail.resume`），值支持 `{name}` 插值。
- 中文是基准语言：`zh-CN` 的键集合导出为 TypeScript 类型，其他语言必须实现同样的键（缺键时类型检查失败）。运行时取不到键时回退到中文，再回退到键名。
- 复数：英文用 `Intl.PluralRules`，键写作 `search.count.one` / `search.count.other`；中文只需 `other`。
- 当前语言是一个响应式状态，切换后所有界面即时更新，不刷新页面；同时更新 `<html lang>`。
- 语言选择顺序：本地保存的选择（键 `cs_lang`）→ 浏览器语言能匹配的已注册语言 → 站点默认语言。
- 服务端内容（标题、简介）不翻译，按元数据原样显示。类型名称等来自元数据的词也按原样显示。
- 日期、数字、时长、文件大小用 `Intl` 按当前语言格式化，集中在 `utils/format.ts`。
- 插件自带的文案由插件提供，通过插件接口合并（见 `plugin-spec.md`）。
- 活动日志等由服务端产生的消息以"文案键 + 参数"的形式下发，由前端翻译。

## 5. 主题

- `theme/index.ts` 维护主题注册表 `[{ id: 'dark', … }, { id: 'light', … }]`、当前选择（`dark` / `light` / `auto`）、实际生效的主题。
- `setTheme(id, event?)`：有点击事件且浏览器支持 View Transitions 时，把点击坐标写入 `--vx` / `--vy` 后以圆形展开切换；否则直接切换。
- `auto` 时监听 `prefers-color-scheme` 变化。
- `index.html` 内联脚本在首帧前设置 `data-theme`（读取 `cs_theme`；没有则 `dark`，待 bootstrap 返回站点默认值后再校正，校正不做动画）。
- 新增主题：在 `tokens.css` 增加一个 `[data-theme="xxx"]` 变量块，并在注册表登记。

## 6. 本地存储

统一前缀 `cs_`，只存偏好，不存任何敏感信息。

| 键 | 内容 |
|---|---|
| `cs_theme` | `dark` / `light` / `auto` |
| `cs_lang` | 语言 id |
| `cs_player` | `{ volume, muted, rate, subtitleLang, audioLang, quality }` |
| `cs_lib_<id>` | 该分类的筛选与排序 |

登录状态只存在于 HttpOnly Cookie 中，前端脚本接触不到。

## 7. 页面与数据对照

| 页面 | 接口 | 关键状态 |
|---|---|---|
| 首页 | `GET /api/home` | 骨架；片库为空；部分行为空则不显示；出错可重试 |
| 分类页 | `GET /api/libraries/:id`、`GET /api/libraries/:id/items` | 骨架网格；分类为空；筛选无结果；无限加载；出错 |
| 详情页 | `GET /api/items/:id`（含季、版本、演员）、`GET /api/items/:id/episodes?season=`、`GET /api/items/:id/related` | 骨架；不存在或无权限 → 404；分集加载中 |
| 搜索下拉 | `GET /api/search/suggest?q=`、`GET /api/search/trending` | 加载、无结果 |
| 搜索页 | `GET /api/search?q=&type=&sort=` | 未输入；无结果；无限加载 |
| 我的 | `GET /api/me/favorites`、`GET /api/me/history` | 未登录引导；空列表 |
| 播放 | `POST /api/playback/start` 等 | 见第 8 节 |
| 登录 / 注册 | `POST /api/auth/login`、`/register` | 字段级错误；尝试过多 |
| 向导 | `POST /api/setup/check-path`、`POST /api/setup` | 路径校验；提交中；已初始化 |
| 后台各页 | `/api/console/*` | 见 `02-frontend-design.md` 第 10 节 |

## 8. 播放页实现要点

流程（详细的服务端行为见 `07-playback.md`）：

1. 进入 `/play/:id` → 显示加载层 → 收集浏览器能力（`useCapabilities`，结果在会话内缓存）。
2. `POST /api/playback/start`，带上能力、本地保存的偏好（音轨语言、字幕语言、画质）、起始位置。
3. 按返回的 `stream.type` 创建 Artplayer：
   - `file`：直接把地址交给 `<video>`；
   - `hls`：Safari / iOS 用原生 HLS，其他浏览器用 hls.js（通过 Artplayer 的 `customType`）。
4. 就绪后跳到续播位置，显示续播提示。
5. 每 10 秒以及暂停、拖动、切换可见性、离开页面时上报进度（离开时用 `navigator.sendBeacon`）。
6. 切换音轨、画质、内嵌图形字幕：调用 `POST /api/playback/:sid/switch` 取得新流地址，保持当前位置重新加载。切换文本字幕只切换字幕轨，不重建播放。
7. **自动降级**：`<video>` 报解码或格式错误时，自动以 `failedMode` 重新请求一次 `start`（让服务端选择下一级播放方式）；仍失败则显示失败层。
8. 片尾：剧集有下一集时显示"即将播放下一集"倒计时（10 秒，可取消）；结束时上报"已看完"。
9. 离开页面：销毁 Artplayer 与 hls.js，调用 `POST /api/playback/:sid/stop`。

`useCapabilities` 探测内容：容器（mp4、webm、原生 HLS、MSE）；视频编码（H.264、HEVC、AV1、VP9，区分 8 位与 10 位、是否支持 HDR 与杜比视界）；音频编码（AAC、MP3、Opus、FLAC、AC-3、E-AC-3）；最大分辨率（取屏幕与 `MediaCapabilities` 的结果）。使用 `video.canPlayType`、`MediaSource.isTypeSupported`、`navigator.mediaCapabilities.decodingInfo`。

播放器封装成一个组件 `CsPlayer`，对外只暴露 `source`、`subtitles`、`tracks` 等属性与事件；Artplayer 的实例只在这个组件和浏览器端插件接口里可见。

## 9. 表单与反馈

- 字段校验在失焦与提交时进行；错误显示在字段下方（12px，`--bad`）。
- 提交按钮在请求期间显示加载态并禁用。
- 抽屉内有未保存修改时，关闭前确认。
- 危险操作使用 `Confirm` 组件，确认按钮为 `danger` 样式并写明动作。
- 成功与失败都用 Toast 反馈；失败时不清空表单。
- 密码强度条：4 段，按长度与字符种类计分（少于 8 位为 0 段）。

## 10. 性能要求

- 图片：所有海报、剧照、背景图通过图片接口按需取对应宽度（`?w=`），并使用 `srcset`；首屏之外的图片 `loading="lazy"`，`decoding="async"`。
- 大图轮播只预加载当前与下一张背景图。
- 网格与长列表：使用 `content-visibility: auto` 与分页加载；不引入虚拟滚动库。
- 搜索输入防抖 150ms，并取消过期请求。
- 动画只使用 `transform` 与 `opacity`；`backdrop-filter` 只用在浮层上，不用在滚动列表的每个子项上。
- 首屏脚本体积目标见 `01-architecture.md` 第 9 节；用 `vite build` 的体积报告检查。

## 11. 质量门槛

- `vue-tsc --noEmit`、`eslint`、`prettier --check` 全部通过。
- 单元测试覆盖：`i18n`、`utils/format`、搜索高亮、路由守卫、`useAsync` / `useInfiniteList`、播放方式标签的文案生成。
- 端到端测试覆盖关键路径（见 `10-testing.md`）。
- 构建时检查：`en` 与 `zh-CN` 的键完全一致；源码里不出现未经 `t()` 的中文或英文界面字符串（用 ESLint 规则检查模板中的裸文本）。

## 12. 开发期工具（不进入正式构建）

- `/dev/gallery`：仅在开发模式下存在的组件陈列页，展示全部基础组件在两套主题下的各种状态，用于与原型对照。通过 `import.meta.env.DEV` 条件注册路由，生产构建中不存在。
- 开发模式下可以用 `?mock=1` 启用本地模拟数据（阶段 1 在后端尚未就绪时使用），模拟层同样不进入生产构建。

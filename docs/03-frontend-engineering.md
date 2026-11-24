# 03 · 前端工程规范

视觉与交互以 `02-frontend-design.md` 为准；本文规定前端代码怎么组织、每个页面接哪些数据、有哪些状态。

## 1. 工程结构

```
web/
├─ index.html                 含主题预设的内联脚本、favicon、theme-color
├─ package.json  vite.config.ts  tsconfig.json  eslint.config.js
├─ public/                    不经构建处理的静态文件（尽量为空）
├─ scripts/check-i18n.mjs     文案检查：各语言的键与参数是否一致（npm run i18n:check）
├─ src/
│  ├─ main.ts                 创建应用、安装路由与状态、启动
│  ├─ App.vue                 根组件：按路由选择前台外壳 / 后台外壳 / 无外壳（播放、登录、向导）
│  ├─ styles/
│  │  ├─ tokens.css           设计令牌与主题变量（自原型 tokens.css 移植）
│  │  ├─ base.css             重置、排版、焦点、滚动条、选区
│  │  └─ components.css       全局基础类：btn / ibtn / glass / pop / menu / field / input / switch / seg / chip / tag / avatar / sk / ph / noart / empty / page / row / scroller / card / scrim / banner
│  ├─ theme/                  主题注册表、切换（含 View Transitions）、跟随系统
│  ├─ i18n/
│  │  ├─ index.ts             t()、tn()、语言注册表、切换、按需加载
│  │  ├─ types.ts             语言包的类型：其他语言必须实现基准语言的全部键
│  │  └─ locales/
│  │     ├─ zh-CN/{common,front,player,console}.ts
│  │     └─ en/{common,front,player,console}.ts
│  ├─ api/
│  │  ├─ client.ts            fetch 封装：错误归一化、401 处理、取消
│  │  ├─ types.ts             接口类型（与 05-api.md 一致）
│  │  └─ *.ts                 按领域分的调用函数：auth / library / items / search / me / playback / console*
│  ├─ stores/                 Pinia：site（站点信息、可见分类、已接通的入口）、auth（当前用户）、shell（外壳的界面状态）、prefs（播放器偏好，阶段 6 加入）
│  ├─ router/                 路由表与守卫
│  ├─ components/
│  │  ├─ base/                Icon（图标表在 icons.ts）、Logo、Btn、IconBtn、Popover、MenuItem、Dropdown、Field、TextInput、SelectInput、Switch、Seg、Chip、Tag、Banner、Drawer、Confirm、ToastHost（调用入口 toast.ts）
│  │  ├─ media/               Poster、WideCard、RankedCard、Scroller、MediaGrid、Art（图片容器 + 缺图兜底）、Skeleton*、EmptyState、ErrorState
│  │  ├─ shell/               FrontShell、NavBar、SearchBox、SearchPopover、MobileSheet、LangMenu、ThemeToggle、UserMenu
│  │  └─ auth/                AuthFrame（海报墙 + 玻璃卡片的页面框架）、AccountForm（登录、注册、修改密码共用的表单）、PasswordField（带强度条的新密码字段）、FolderBrowser（文件夹选择器）
│  ├─ views/
│  │  ├─ front/               Home、Library、Detail、Search、Me、NotFound
│  │  ├─ auth/                Login、Register、Password、Setup
│  │  ├─ player/              PlayerView、artplayer 封装、TopBar、EpisodePanel、ErrorLayer、ResumeChip
│  │  └─ console/             ConsoleShell、Overview、Libraries、Users、Plugins、Settings、ConsoleLogin、各抽屉
│  ├─ composables/            useAsync、useInfiniteList、usePopover、useModal、useHotkeys、useScrollNav、useOnline、useCapabilities
│  ├─ dev/                    开发期工具：组件陈列页、模拟数据、陈列页自己的文案（见第 12 节，不进入正式构建）
│  ├─ plugins-host/           浏览器端插件加载与接口（见 plugin-spec.md 第 9 节）
│  └─ utils/                  format（时长、体积、码率、日期）、storage（本地偏好读写）、debounce、高亮
└─ tests/                     单元测试（vitest）与端到端测试（playwright）
```

上面是完整形态；各目录里的文件随所属阶段陆续加入（例如 RankedCard、MediaGrid、SearchPopover 属于首页、分类页与搜索的阶段）。

**样式放在哪里**：沿用原型的类名。跨组件通用的类全部在 `styles/components.css`；只属于某一个部件的样式（对话框、抽屉、轻提示、导航栏、手机菜单、搜索框，以及登录 / 初始化的页面框架、向导、文件夹选择器）写在该组件文件里，随所在的包按需加载。颜色、圆角、间距、动效一律引用 `tokens.css` 里的变量；原型里直接写出的颜色值（遮罩、开关圆钮、进度条等）也都在 `tokens.css` 里起了名字。

只在一个地方用到的尺寸（宽、高、内边距、间隔）照原型直接写数值，**不为它们另起变量**——变量只留给设计令牌。全局动画名（`rise`、`sk-sweep` 等）定义在 `components.css`，组件里不得再定义同名的 `@keyframes`：后加载的会覆盖全局的那一份。

**主题与语言的状态**由 `theme/`、`i18n/` 两个模块自己持有并导出（`theme`、`themeChoice`、`lang`），不经过 Pinia：它们在界面挂载之前就要生效，组件直接引用即可。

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
| `/me/password` | 修改密码 | 无 | 已登录；临时密码账户强制停留在此 |
| `/setup` | 初始化向导 | 无 | 仅在尚未初始化时 |
| `/console` | 概览 | 后台 | 管理员 |
| `/console/libraries`、`/console/users`、`/console/plugins`、`/console/settings` | 后台各页 | 后台 | 管理员 |
| `/console/login` | 控制台登录 | 无 | — |
| 其他 | 找不到页面（地址保持不变） | 前台 | — |
| `/dev/gallery` | 组件陈列页（只在开发模式下存在，见第 12 节） | 前台 | — |

**"可浏览者"** = 已登录用户，或在允许访客观看时的未登录访问者。

### 路由守卫（按顺序）

1. 启动时请求一次 `GET /api/bootstrap`（站点信息、是否已初始化、访客开关、当前用户、可见分类、语言与主题默认值）。完成前显示全屏的标志加载态。
2. 未初始化：除 `/setup` 外的任何路径都跳转 `/setup`。已初始化：访问 `/setup` 跳转 `/`。
3. `/console/*`：未登录或非管理员 → `/console/login`（保留目标路径）。
4. 前台页面：访客关闭且未登录 → `/login?next=原路径`。
5. 已登录访问 `/login`、`/register` → 跳转 `next` 或 `/`。
6. 任意接口返回 401（会话过期）→ 清除本地用户状态，按第 3、4 条处理，并提示原因。

`next` 参数只接受以 `/` 开头的站内路径；拒绝 `//`、反斜线、控制字符及其编码形式，也拒绝登录、注册、初始化地址，避免站外跳转或守卫循环。临时密码账户优先进入 `/me/password`，改密完成后重新读取启动状态。

阶段 2 的初始化、登录、改密提交成功后，如果启动数据重新加载失败，保留操作已成功的状态，只重试 `GET /api/bootstrap`，不重复提交。访问后台及其导航入口在阶段 8 随后台页面接通；阶段 2 的前台不显示分类、搜索、收藏和历史入口。

### 滚动位置与页面过渡

- 后退、前进时回到离开时的位置；同一页面只变查询参数时不滚动；进入新页面时直接回到顶部（不做滚动动画）。
- 每进入一个页面，主体淡入并上移 8px（透明度 0.42s `--ease`，位移 0.5s `--ease-out`），由前台外壳统一完成。

### 入口与页面同步出现

外壳里的入口只在对应功能接通后才显示，界面上不留点了没反应的东西：`site` 状态里的 `features`（`search`、`account`、`library`、`personal`）由各阶段在页面完成时打开——搜索框随搜索页（阶段 5），登录按钮与头像菜单随账户（阶段 2，已打开），导航栏与手机菜单里的分类项随分类页（`library`，阶段 4），"我的收藏""观看历史"随"我的"页面（`personal`，阶段 4）。分类项的内容来自 `site.libraries`，没有分类时只显示"首页"。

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
    { id: 'zh-CN', name: '简体中文', hint: 'Chinese (Simplified)' },
    { id: 'en', name: 'English', hint: 'English' },
  ] as const
  ```

  **新增语言 = 在 `locales/` 下新增一个同名目录 + 在注册表加一行**，语言菜单自动出现新语言。语言包文件由构建工具按目录自动发现（`import.meta.glob`），每种语言每个命名空间各自成为一个按需加载的文件，注册表里不用写加载函数。
- 文案按命名空间分文件：`common`（通用、导航、类别、操作、错误）、`front`（前台各页）、`player`、`console`。键为扁平的点分字符串（`detail.resume`），值支持 `{name}` 插值。
- 中文是基准语言：`zh-CN` 的键集合导出为 TypeScript 类型，其他语言必须实现同样的键（缺键时类型检查失败）。运行时取不到键时回退到中文，再回退到键名。
- 取文案用 `t(key, params?)`，键必须是语言包里存在的键（写错时类型检查失败）。界面启动时先加载好当前语言的 `common` 与 `front` 再显示，避免先闪一下键名；`player`、`console` 在进入对应页面前用 `ensureNamespace()` 加载。
- 复数：用 `tn(key, n)`，按 `Intl.PluralRules` 选用形式。键写作 `n.seasons.one` / `n.seasons.other`，调用时只写 `n.seasons`；中文只需 `other`，其他语言可以额外提供 `one` 等形式。
- 时长按设计原型的写法输出（"1 小时 52 分钟" / "1 h 52 min"），用文案键 `dur.hm`、`dur.m` 实现，不用 `Intl` 的单位格式（它的英文缩写与设计不一致）。
- **文案检查** `npm run i18n:check`（已接入 `scripts/test.sh` 与持续集成）：各语言的命名空间文件一一对应、键集合一致、`{参数}` 一致、没有空文案、语言目录与注册表一一对应。开发期陈列页的文案（`src/dev/locales/`）同样接受检查。
- 额外文案（插件、开发工具）通过 `addMessages(语言, 文案)` 合并，不能改写内置的键。
- 当前语言是一个响应式状态，切换后所有界面即时更新，不刷新页面；同时更新 `<html lang>`。
- 语言选择顺序：本地保存的选择（键 `cs_lang`）→ 浏览器语言能匹配的已注册语言 → 站点默认语言。
- 服务端内容（标题、简介）不翻译，按元数据原样显示。类型名称等来自元数据的词也按原样显示。
- 日期、数字、时长、文件大小用 `Intl` 按当前语言格式化，集中在 `utils/format.ts`。
- 插件自带的文案由插件提供，通过插件接口合并（见 `plugin-spec.md`）。
- 活动日志等由服务端产生的消息以"文案键 + 参数"的形式下发，由前端翻译。

## 5. 主题

- `theme/index.ts` 维护主题注册表 `[{ id: 'dark', … }, { id: 'light', … }]`、当前选择 `themeChoice`（`dark` / `light` / `auto`）、实际生效的主题 `theme`。
- `setTheme(id, event?)`：有点击事件且浏览器支持 View Transitions 时，把点击坐标写入 `--vx` / `--vy` 后以圆形展开切换；否则直接切换。用键盘触发时从按钮中心展开；系统设置了"减少动态效果"时不做展开。
- 导航栏的主题按钮在深色与浅色之间一键切换（与原型一致）；`auto`（跟随系统）来自站点默认值，或访问者从未自己选过时的初始状态。
- 切换后同步更新 `<meta name="theme-color">`，颜色取自当前主题的 `--bg`。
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

- 字段校验在失焦与提交时进行；错误显示在字段下方（12px，`--bad`）。失焦时只检查已经填了内容的字段，空着的留到提交时再提示；已经提示出错的字段在修改时即时重新检查，改对了提示立刻收起。提交没通过时，焦点落到第一个出错的输入框。
- 服务端返回的错误能对应到某个字段的（用户名已被使用、当前密码不正确等），显示在该字段下方，不再重复一条总的提示；对应不到字段的（用户名或密码错误、尝试过于频繁等）显示在表单顶部的提示条里。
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

全部放在 `src/dev/`，只通过 `import.meta.env.DEV` 条件引用（`main.ts` 里动态加载、路由表里条件注册），正式构建时这个条件恒为假，整个目录不会进入产物。`scripts/build.sh` 之后可以在 `internal/webui/dist/` 里搜索 `dev/gallery`、`cs_mock` 确认。

- `/dev/gallery`：组件陈列页，展示令牌（颜色、字号、圆角）、全部图标、每个基础组件的各种状态（默认、禁用、处理中、出错；悬停与聚焦用鼠标和 Tab 键实际操作来看），用于与原型对照。页面顶部有一组开关：外观（含"跟随系统"）、语言、导航栏压在大图上、显示媒体分类 / 搜索框 / 账户入口、已登录、管理员身份。陈列页自己的文案在 `src/dev/locales/<语言>/gallery.ts`，不进入正式语言包。
- `?mock=1`：启用本地模拟数据（本次浏览器会话内保持，`?mock=0` 关闭）。打开后站点信息、登录用户、首页各行由 `src/dev/mock.ts` 填充；海报是运行时生成的渐变图，其中特意留了一张没有图的和一张地址打不开的，用来看缺图兜底。模拟数据里的链接指向尚未实现的页面时，会到"找不到页面"。

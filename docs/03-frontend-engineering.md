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
│  ├─ stores/                 Pinia：site（站点信息、可见分类、已接通的入口）、auth（当前用户）、shell（外壳的界面状态）、home（首页内容的短时缓存）、prefs（播放器偏好，阶段 6 加入）
│  ├─ router/                 路由表与守卫
│  ├─ components/
│  │  ├─ base/                Icon（图标表在 icons.ts）、Logo、Btn、IconBtn、Popover、MenuItem、Dropdown、Field、TextInput、SelectInput、Switch、Seg、Chip、Tag、Banner、Drawer、Confirm、ToastHost（调用入口 toast.ts）、Marked（把搜索命中的字标出来）
│  │  ├─ media/               Poster、WideCard、RankedCard、Scroller、MediaGrid、Art（图片容器 + 缺图兜底）、HeroCarousel、ItemMeta（信息行与规格标签）、FavButton、EpisodeList、MediaInfo（版本与音轨字幕）、CastStrip、PersonAvatar、Skeleton*、EmptyState、ErrorState
│  │  ├─ shell/               FrontShell、NavBar、SearchBox（桌面的搜索框与浮层）、SearchLayer（手机的全屏搜索层）、SearchPopover（两者共用的预览内容）、MobileSheet、LangMenu、ThemeToggle、UserMenu
│  │  └─ auth/                AuthFrame（海报墙 + 玻璃卡片的页面框架）、AccountForm（登录、注册、修改密码共用的表单）、PasswordField（带强度条的新密码字段）、FolderBrowser（文件夹选择器）
│  ├─ views/
│  │  ├─ front/               Home、Library、Detail、Search、Me、NotFound
│  │  ├─ auth/                Login、Register、Password、Setup
│  │  ├─ player/              PlayerView、artplayer 封装、TopBar、EpisodePanel、ErrorLayer、ResumeChip
│  │  └─ console/             ConsoleShell、Overview、Libraries、Users、Plugins、Settings、ConsoleLogin、各抽屉
│  ├─ composables/            useAsync、useInfiniteList、useAutoMore（滚到底自动加载下一页）、useItemActions（收藏与已看）、useSearchSuggest（搜索预览，连同最近搜索与"大家在搜"）、usePopover、useModal、useHotkeys、useScrollNav、useOnline、useCapabilities
│  ├─ dev/                    开发期工具：组件陈列页、模拟数据、陈列页自己的文案（见第 12 节，不进入正式构建）
│  ├─ plugins-host/           浏览器端插件加载与接口（见 plugin-spec.md 第 9 节）
│  └─ utils/                  format（时长、体积、码率、编码与音轨字幕的写法）、image（图片宽度档位与 srcset）、libraryFilter（分类页筛选条件的读写）、storage（本地偏好读写）、highlight（照接口给的位置把搜索命中的文字切成几段）、recentSearches（最近搜索的本地记录）
└─ tests/                     单元测试（vitest）与端到端测试（playwright）
```

上面是完整形态；各目录里的文件随所属阶段陆续加入（例如 RankedCard、MediaGrid、SearchPopover 属于首页、分类页与搜索的阶段）。

**样式放在哪里**：沿用原型的类名。跨组件通用的类全部在 `styles/components.css`；只属于某一个部件的样式（对话框、抽屉、轻提示、导航栏、手机菜单、搜索框与搜索预览、手机搜索层，以及登录 / 初始化的页面框架、向导、文件夹选择器）写在该组件文件里，随所在的包按需加载。一个类一旦被第二个页面用到就挪进 `components.css`：筛选条（`.fbar`、`.chips`、`.fb-right`）、"加载更多失败"那一行（`.more-fail`）和演员（`.cast`、`.person`）在阶段 5 从分类页、详情页挪了过去，因为搜索结果页也用。颜色、圆角、间距、动效一律引用 `tokens.css` 里的变量；原型里直接写出的颜色值（遮罩、开关圆钮、进度条等）也都在 `tokens.css` 里起了名字。

只在一个地方用到的尺寸（宽、高、内边距、间隔）照原型直接写数值，**不为它们另起变量**——变量只留给设计令牌。全局动画名（`rise`、`sk-sweep` 等）定义在 `components.css`，组件里不得再定义同名的 `@keyframes`：后加载的会覆盖全局的那一份。

**样式的先后顺序**：`main.ts` 最先引入三份全局样式（`tokens.css` → `base.css` → `components.css`），然后才引入任何组件。样式按引入顺序进页面，同等优先级的规则后面的盖前面的；组件里的样式要能盖住全局的基础类（例如导航栏里"只在手机上显示"的菜单按钮，在桌面上要盖得住 `.ibtn` 的 `display`）。全局样式排在组件后面时，开发环境和正式构建都会出错：那个按钮在桌面上会变成一个看不见却能用键盘聚焦、还占着 44px 位置的按钮（阶段 4 核对时发现并修正）。**不要把全局样式的引入挪到组件之后**，也不要靠提高选择器优先级去绕过它。

**主题与语言的状态**由 `theme/`、`i18n/` 两个模块自己持有并导出（`theme`、`themeChoice`、`lang`），不经过 Pinia：它们在界面挂载之前就要生效，组件直接引用即可。

构建产物输出到 `internal/webui/dist/`（由 Go 内嵌）。`vite.config.ts` 中开发服务器把 `/api` 与 `/plugins` 代理到后端 `http://127.0.0.1:7245`，并**保留浏览器看到的主机名**（`changeOrigin: false`）：服务端会核对写操作的来源与主机名是否一致（`05-api.md` 1.1），代理把主机名改成后端的，开发环境里登录、收藏等所有写操作都会被当成跨站请求拒绝（阶段 4 发现并修正）。

### 代码分割

| 包 | 内容 | 加载时机 |
|---|---|---|
| 主包 | 外壳、首页、分类、详情、搜索、我的、基础组件 | 首屏 |
| `player` | Artplayer、播放页；hls.js 独立按需加载 | 进入播放页；只有非原生 HLS 播放才加载 hls.js |
| `console` | 后台全部页面与 `console` 语言包 | 首次进入 `/console` |
| `auth` | 登录、注册、向导、海报墙 | 进入对应页面 |
| 语言包 | 每种语言每个命名空间一个文件 | 按当前语言加载 |

前台访问者永远不会下载后台代码。

后台分包的做法（阶段 8）：后台的页面都从 `views/console/index.ts` 这一个入口引出，路由里用动态 `import()` 引用它，所以后台的全部页面、样式（`styles/console.css`，由这个入口引入）与 `console` 语言包各自成为独立的文件，只在访问 `/console` 或 `/console/login` 时请求。后台的样式都写在 `.console`（页面）、`.dr-g`（抽屉里的分组）、`.c-login`（登录）之下，不会影响前台；后台打开期间 `<html>` 带 `in-console` 类名，用来换页面底色。后台里弹出的抽屉与对话框用的是前台同一套基础组件。

## 2. 路由

使用 HTML5 History 模式（真实路径）。

| 路径 | 页面 | 外壳 | 访问条件 |
|---|---|---|---|
| `/` | 首页 | 前台 | 可浏览者 |
| `/lib/:id` | 分类页（查询参数：`genre`、`uhd`、`sort`） | 前台 | 可浏览者，且该分类对其可见 |
| `/item/:id` | 详情页（电影、剧集、普通视频；季与分集的 id 跳转到所属剧集并定位；剧集可带 `season=N` 与 `#ep-<分集 id>`） | 前台 | 同上 |
| `/search` | 搜索结果（`q`、`type`、`sort`；与默认值相同的不写进地址） | 前台 | 可浏览者 |
| `/me/favorites`、`/me/history` | 我的（同一个页面组件，两个页签各一个地址） | 前台 | 可浏览者（未登录显示登录引导，登录后回到原来的页签） |
| `/play/:id` | 播放（`id` 为电影、分集或普通视频；可选 `v` 指定版本、`t` 指定起始秒） | 无 | 可浏览者 |
| `/login`、`/register` | 登录、注册 | 无 | 未登录；注册需已开放 |
| `/me/password` | 修改密码 | 无 | 已登录；临时密码账户强制停留在此 |
| `/setup` | 初始化向导 | 无 | 仅在尚未初始化时 |
| `/console` | 概览 | 后台 | 管理员 |
| `/console/libraries`、`/console/users`、`/console/plugins`、`/console/settings` | 后台各页（阶段 8 有 `/console/libraries`，阶段 9 加入 `/console/users` 与 `/console/settings`；`/console/plugins` 随阶段 11 加入，在那之前 `/console` 下不认识的地址都回到概览）。`/console/libraries?new=1` 直接打开新建分类的抽屉 | 后台 | 管理员 |
| `/console/login` | 控制台登录 | 无 | — |
| 其他 | 找不到页面（地址保持不变） | 前台 | — |
| `/dev/gallery` | 组件陈列页（只在开发模式下存在，见第 12 节） | 前台 | — |

**"可浏览者"** = 已登录用户，或在允许访客观看时的未登录访问者。

### 路由守卫（按顺序）

1. 启动时请求一次 `GET /api/bootstrap`（站点信息、是否已初始化、访客开关、当前用户、可见分类、语言与主题默认值）。完成前显示全屏的标志加载态。
2. 未初始化：除 `/setup` 外的任何路径都跳转 `/setup`。已初始化：访问 `/setup` 跳转 `/`。
3. `/console/*`：未登录或非管理员 → `/console/login?next=原路径`。这里的 `next` 只接受 `/console` 之下的地址（且不是登录页自己），其余一律回到 `/console`。管理员登录后带着临时密码的，先去 `/me/password`。
4. 前台页面：访客关闭且未登录 → `/login?next=原路径`。
5. 已登录访问 `/login`、`/register` → 跳转 `next` 或 `/`。
6. 任意接口返回 401（会话过期）→ 清除本地用户状态，按第 3、4 条处理，并提示原因。后台接口（`/api/console/*`）返回 `403 forbidden` 说明正在用后台的账户已经不是管理员：重新读取身份，回到控制台登录。前台接口的 `forbidden` 不走这条，由各页面自己处理。

`next` 参数只接受以 `/` 开头的站内路径；拒绝 `//`、反斜线、控制字符及其编码形式，也拒绝登录、注册、初始化地址，避免站外跳转或守卫循环。临时密码账户优先进入 `/me/password`，改密完成后重新读取启动状态。

阶段 2 的初始化、登录、改密提交成功后，如果启动数据重新加载失败，保留操作已成功的状态，只重试 `GET /api/bootstrap`，不重复提交。后台在阶段 8 接通，但**前台始终没有去后台的入口**（只能在地址栏输入 `/console`）；仅有的两处例外都只给管理员：初始化完成页的"打开管理后台"按钮，和片库为空时首页给管理员的一行文字说明（纯文字，不是链接）。阶段 2 的前台不显示分类、搜索、收藏和历史入口。

### 滚动位置与页面过渡

- 后退、前进时回到离开时的位置；同一页面只变查询参数时不滚动；进入新页面时直接回到顶部（不做滚动动画）。
- 每进入一个页面，主体淡入并上移 8px（透明度 0.42s `--ease`，位移 0.5s `--ease-out`），由前台外壳统一完成。

### 入口与页面同步出现

外壳里的入口只在对应功能接通后才显示，界面上不留点了没反应的东西：`site` 状态里的 `features`（`search`、`account`、`library`、`personal`）由各阶段在页面完成时打开——搜索框与手机上的搜索图标随搜索页（`search`，阶段 5，已打开），登录按钮与头像菜单随账户（阶段 2，已打开），导航栏与手机菜单里的分类项随分类页（`library`，阶段 4，已打开），"我的收藏""观看历史"随"我的"页面（`personal`，阶段 5，已打开；只对登录用户显示）。分类项的内容来自 `site.libraries`，没有分类时只显示"首页"。

页面里的入口同理：播放按钮随播放器（阶段 6）；详情页的演员在 `features.search` 打开后才是链接（阶段 5 起点一位演员进入 `/search?q=<姓名>`，见 `02-frontend-design.md` 7.5）；收藏与"已看"按钮只在有登录用户时渲染。

导航里哪个分类标成选中：分类页按地址判断；详情页把条目所属的分类写进 `shell.activeLibrary`（离开时清掉），导航据此标出"电影""剧集"等，与原型一致。

## 3. 数据获取

- 不引入数据请求库。用一个小的组合函数 `useAsync(fn)` 统一产出 `{ data, loading, error, reload }`，页面据此渲染 加载 / 内容 / 空 / 错误 四态。后发的请求总是赢：再次 `reload` 会取消上一次，晚到的旧结果不采用。
- `useInfiniteList` 负责分页列表：首屏骨架、触底加载、追加骨架、到底标记、出错重试。条件变了调用 `reset()` 从头再来（旧请求随即取消）；第一页失败整块显示错误状态，后面某一页失败只在底部给出重试、已有内容保留；某一页回来是空的就当作到底，避免总数与内容对不上时没完没了地请求；内容来得快（140ms 内）且有旧内容垫着时不换成骨架。
- 路由离开时取消未完成的请求（`AbortController`）：这两个组合函数在所属组件卸载时自动取消；页面里自己发的请求在 `onBeforeUnmount` 里取消。
- 轻量缓存：`site` 状态保存分类列表与站点信息；首页内容放在 `home` 状态里，在内存中保留 60 秒，返回首页时先显示旧数据再静默刷新，避免每次回首页都闪骨架。换了账户或可见分类变了，这份缓存立即作废。
- 改变服务端状态的操作（收藏、标记已看）采用乐观更新，失败时回滚并提示，集中在 `useItemActions`：同一个条目的请求没回来时再点不重复提交；改动同时同步到首页缓存里的同一个条目。
- 分类页的筛选条件以地址参数为唯一依据（解析与写回在 `utils/libraryFilter.ts`）：换条件用 `router.replace`，不往历史里加记录；没带参数进入时取 `cs_lib_<id>` 里上次的选择并写回地址。认不出的参数值按默认处理，不报错。
- 详情页的季同样以地址参数 `season` 为依据：只认纯数字（没写时是空字符串，直接转成数字会变成 0，正好撞上特别篇的季号），认不出时显示第一个正片季。取过的季留在内存里，来回切换不重复请求。
- 后台概览的实时数据通过轮询获取：页面可见时每 3 秒请求一次 `GET /api/console/overview/live`；页面不可见时暂停。扫描进度同理。实时数据里出现"扫描结束""任务执行完""分类数量变了"时，概览再取一次 `GET /api/console/overview` 更新统计、最近活动与最近入库。媒体分类页有扫描在进行时每 3 秒取一次列表，都空闲时每 15 秒一次。用户页每 30 秒取一次列表（只为"当前在线"与"最近活动"），新建、保存、删除之后立即再取一次；设置页不轮询，只在保存了硬件加速的设置后每 2 秒看一次检测结果，最多一分钟。插件页每 15 秒取一次列表，打开的插件抽屉每 5 秒取一次详情（为了定时任务的状态）；活动列表页不轮询，每次取 50 条，点"加载更多"接着取。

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
- 浏览器端插件宿主在 `web/src/plugins-host/`（阶段 11）：只在进入播放页时按 `Bootstrap.plugins` 加载，同一个入口地址只加载一次；每个插件的 `activate` 与每个回调都单独包在错误隔离里，出错只在控制台留一条警告。插件加的控件、设置项、浮层的名称前面自动加上 `csp-<插件标识>-`，本地存储的键前面加上 `cs_plugin:<插件标识>:`，互不干扰。换一个条目播放或离开播放页时，上一个播放器上的东西全部清理。后台的插件页与活动页在后台分包里，文案在 `console` 语言包；"在线搜索字幕"面板在播放器分包里。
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
| `cs_recent_searches:<用户 id>` | 最近搜索，最多 8 条；访客用 `0`。每个账户各记各的，只在这台设备上 |

登录状态只存在于 HttpOnly Cookie 中，前端脚本接触不到。

## 7. 页面与数据对照

| 页面 | 接口 | 关键状态 |
|---|---|---|
| 首页 | `GET /api/home` | 骨架；片库为空；部分行为空则不显示；出错可重试 |
| 分类页 | `GET /api/libraries/:id`、`GET /api/libraries/:id/items` | 骨架网格；分类为空；筛选无结果；无限加载；出错 |
| 详情页 | `GET /api/items/:id`（含季、版本、演员）、`GET /api/items/:id/episodes?season=`、`GET /api/items/:id/related` | 骨架；不存在或无权限 → 404；分集加载中 |
| 搜索下拉、手机搜索层 | `GET /api/search/suggest?q=`、`GET /api/search/trending`、`POST /api/search/hit` | 未输入（最近搜索、大家在搜）；等得久了才出骨架；无结果；没取到 |
| 搜索页 | `GET /api/search?q=&type=&sort=`、`GET /api/search/trending`、`POST /api/search/hit` | 未输入；骨架；无结果；无限加载；出错可重试 |
| 我的 | `GET /api/me/favorites`、`GET /api/me/history`、`DELETE /api/me/history/:itemId`、`DELETE /api/me/history` | 未登录引导；骨架；空列表；无限加载；出错可重试 |
| 播放 | `POST /api/playback/start` 等 | 见第 8 节 |
| 登录 / 注册 | `POST /api/auth/login`、`/register` | 字段级错误；尝试过多 |
| 向导 | `POST /api/setup/check-path`、`POST /api/setup` | 路径校验；提交中；已初始化 |
| 后台概览 | `GET /api/console/overview`、`GET /api/console/overview/live`、`DELETE /api/console/playback/:sid`、`POST /api/console/tasks/:name/run`、`POST /api/console/scan`、`POST /api/console/libraries/:id/scan` | 骨架；出错可重试；各模块各自的空状态；终止播放要确认 |
| 后台媒体分类 | `GET /api/console/libraries`、`POST` / `PUT` / `DELETE /api/console/libraries[/:id]`、`PUT /api/console/libraries/order`、`POST /api/console/libraries/:id/scan`、`GET /api/console/fs`、`POST /api/console/fs/check` | 骨架；出错可重试；字段级错误；未保存修改的确认；移除确认；排序保存失败时回到原顺序 |
| 控制台登录 | `POST /api/auth/login` | 字段级错误；尝试过多；不是管理员的提示 |
| 后台用户 | `GET /api/console/users`、`POST` / `PUT` / `DELETE /api/console/users[/:id]`、`POST /api/console/users/:id/reset-password`、`GET` / `PUT /api/console/guest` | 骨架；出错可重试；字段级错误；未保存修改的确认；关闭访客、重置密码、删除用户各有确认；临时密码只显示一次；每 30 秒刷新在线状态 |
| 后台设置 | `GET` / `PATCH /api/console/settings`、`GET /api/console/about`、`POST /api/console/update-check`、`GET` / `POST /api/console/backups` | 骨架；出错可重试；每个模块各自的"撤销 / 保存更改"；字段级错误；离开前有未保存修改的确认；硬件检测进行中；备份进行中；检查更新进行中与连不上的提示 |
| 后台插件 | `/api/console/plugins*` | 见 `02-frontend-design.md` 第 10 节（阶段 11） |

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
7. **自动降级**：解码或格式错误通过同一会话的 `switch` 携带 `failedMode`，在当前位置最多尝试两次。明确的权限、并发或处理错误直接说明原因；原生播放器拿不到 HTTP 错误正文时，查询该会话的 `status`。
8. 片尾：剧集有下一集时显示"即将播放下一集"倒计时（10 秒，可取消）；结束时上报"已看完"。
9. 离开页面：销毁 Artplayer 与 hls.js，调用 `POST /api/playback/:sid/stop`。

`useCapabilities` 探测内容：容器（mp4、webm、原生 HLS、MSE）；视频编码（H.264、HEVC、AV1、VP9，区分 8 位与 10 位、是否支持 HDR 与杜比视界）；音频编码（AAC、MP3、Opus、FLAC、AC-3、E-AC-3）；最大分辨率（取屏幕与 `MediaCapabilities` 的结果）。使用 `video.canPlayType`、`MediaSource.isTypeSupported`、`navigator.mediaCapabilities.decodingInfo`。

**阶段 6–7 的落实情况**

- 文件：`components/player/CsPlayer.vue`（Artplayer 的封装）、`views/player/PlayerView.vue`（会话、进度、失败处理、顶部栏、续播提示与下一集倒计时）、`views/player/ErrorLayer.vue`、`views/player/EpisodePanel.vue`、`styles/player.css`、`api/playback.ts`、`composables/useCapabilities.ts`、`stores/prefs.ts`、`utils/playback.ts`。顶部栏和续播提示内容很少，直接写在 `PlayerView` 里，没有单独拆文件。
- 播放器代码（含 Artplayer）单独成一个分包，进入 `/play/:id` 时才加载，不在首屏脚本里。
- 阶段 7：音轨、画质、版本按片源和权限提供。切换时保留当前位置和暂停状态。文本字幕单独加载；等内嵌字幕时视频照放，切出页面时取消等待。图形字幕在服务端烧录，没有权限时关闭这条字幕并提示。
- 自动降级最多 2 次；断网（或浏览器报网络错误）时显示"网络中断"的失败层，网络恢复后自动从停下的位置接着放。
- 进度上报返回 404（服务器重启过，或暂停太久会话被回收）时，在原位置悄悄重建会话，画面不中断。
- 换集（下一集、选集面板）用 `router.replace`，同一个播放器实例换流，全屏不退出；返回时回到进入播放器之前的页面，直接打开播放地址的则去详情页。
- 播放入口：详情页的"播放 / 继续播放"（剧集写"继续播放 S1 E3"，下面是进度条与剩余时间；选了版本时带 `?v=`）、首页大图的播放按钮、"继续观看"行的宽卡、分集列表的每一行、"我的 → 观看历史"的每一条。访客同样能看到播放按钮（访客不记进度）。
- 阶段 9：失败层给管理员多显示一行排查提示（`ErrorLayer.vue` 按 `auth.isAdmin` 决定显示与否，文案由 `utils/playback.ts` 的 `adminHintKey` 按错误代码给出，对照表见 `07-playback.md` 第 9 节）。提示是纯文字，不带链接。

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

- 图片：所有海报、剧照、背景图通过图片接口按需取对应宽度（`?w=`），并使用 `srcset`；首屏之外的图片 `loading="lazy"`，`decoding="async"`。宽度档位与各个位置的 `sizes` 写法集中在 `utils/image.ts`，与样式里的尺寸一一对应；改了卡片或海报的尺寸要同步改那里。图片容器在图片到达前后尺寸相同（按比例占位），加载完成只是淡入，不引起布局跳动。
- 大图轮播只预加载当前与下一张背景图。
- 网格与长列表：使用 `content-visibility: auto` 与分页加载；不引入虚拟滚动库。分类页网格的每一格按量到的卡片高度预留位置（`contain-intrinsic-block-size`），滚动条长度才准；格子四周留一圈与外边距相抵的内边距，卡片悬停时上浮、放大的部分和投影才不会被裁掉。
- 搜索输入防抖 150ms，并取消过期请求；预览关着的时候不发请求。等结果时原来的内容留着，超过 400ms 才换成骨架。"大家在搜"在内存里留 60 秒。这些都在 `useSearchSuggest` 里，不另设防抖工具函数。
- 动画只使用 `transform` 与 `opacity`；`backdrop-filter` 只用在浮层上，不用在滚动列表的每个子项上。
- 首屏脚本体积目标见 `01-architecture.md` 第 9 节；用 `vite build` 的体积报告检查。

## 11. 质量门槛

- `vue-tsc --noEmit`、`eslint`、`prettier --check` 全部通过。
- 单元测试覆盖：`i18n`、`utils/format`（含观看历史的按天分组标题）、`utils/image`、`utils/libraryFilter`、搜索高亮的切分（`utils/highlight`）、最近搜索（`utils/recentSearches`）、搜索预览的时序与键盘选择（`useSearchSuggest`）、路由守卫、`useAsync` / `useInfiniteList`、播放方式标签的文案生成。
- 端到端测试覆盖关键路径（见 `10-testing.md`）。
- 构建时检查：`en` 与 `zh-CN` 的键完全一致；源码里不出现未经 `t()` 的中文或英文界面字符串（用 ESLint 规则检查模板中的裸文本）。

## 12. 开发期工具（不进入正式构建）

全部放在 `src/dev/`，只通过 `import.meta.env.DEV` 条件引用（`main.ts` 里动态加载、路由表里条件注册），正式构建时这个条件恒为假，整个目录不会进入产物。`scripts/build.sh` 之后可以在 `internal/webui/dist/` 里搜索 `dev/gallery`、`cs_mock` 确认。

- `/dev/gallery`：组件陈列页，展示令牌（颜色、字号、圆角）、全部图标、每个基础组件的各种状态（默认、禁用、处理中、出错；悬停与聚焦用鼠标和 Tab 键实际操作来看），以及图片容器的四种样子（加载中、已加载、没有图、地址打不开）和三种卡片行（宽卡带进度、海报卡、带名次的 Top 10），用于与原型对照。页面顶部有一组开关：外观（含"跟随系统"）、语言、导航栏压在大图上、显示媒体分类 / 搜索框 / 账户入口、已登录、管理员身份。陈列页自己的文案在 `src/dev/locales/<语言>/gallery.ts`，不进入正式语言包。
- `?mock=1`：启用本地模拟数据（本次浏览器会话内保持，`?mock=0` 关闭），不需要后端和片库就能看到首页、分类页、详情页、搜索与"我的"的各种形态。分两层：
  - `src/dev/mock.ts` 提供数据并填充站点信息与登录用户：四个分类、一批条目（电影分类有 152 部，分类页会连着加载三次：60 → 120 → 152）。海报是运行时生成的渐变图，其中特意留了没有图的和一张地址打不开的，用来看缺图兜底。
  - `src/dev/mockApi.ts` 接管 `fetch`：浏览用到的接口（`/api/home`、`/api/libraries/:id` 及其 `items`、`/api/items/:id` 及其 `episodes`、`related`）、登录页海报墙的 `/api/wall`、收藏与已看三个写入接口，以及阶段 5 的搜索四个接口（`suggest`、`search`、`trending`、`hit`）和"我的"四个接口（收藏列表、观看历史、移除一条、清空）由它按 `05-api.md` 的形状回答，类型直接用 `api/types.ts`，所以接口类型一改，这里对不上就过不了类型检查；没有列出的接口照常发给服务端。每个回答故意晚 260ms，好看清加载中的样子；收藏、已看与观看历史只记在内存里，刷新后复原；没登录时不带个人状态、"我的"与写入接口回 `401`，与真实接口一致。模拟的搜索只按字面匹配标题与演员（开头、包含、按顺序出现三档；演员命中减半并带 `via`），命中的位置也只做最简单的不分大小写比较；不认拼音、不看原名、不做容错——够看界面的各种状态；完整的规则由服务端的测试覆盖，这里不重做一遍。
  - 特意留的几种情况：带特别篇的剧（202）、没有分集标题的剧（204）、有 8 季的剧（205，看季选择放不下时怎样改成下拉）、一部电影两个版本（101）、还没读到媒体信息的远端片源（102）与本地文件（103）、没有缩略图的分集、没有简介的视频、演员有头像与没头像的各一些。
  - 模拟数据里还有真实接口要到后面阶段才给的东西（首页的"继续观看"行、分布在好几天里的观看记录）：这是为了提前看卡片和观看历史按天分组的样子，正式页面不依赖它。

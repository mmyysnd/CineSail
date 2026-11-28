# 05 · API 约定与接口清单

## 1. 通用约定

- 所有接口位于 `/api` 下，请求与响应均为 JSON（`Content-Type: application/json; charset=utf-8`），媒体流、图片与文件上传除外。
- 字段名使用小驼峰。时间为 Unix 秒。时长为毫秒（字段名以 `Ms` 结尾）。码率为 bit/s（设置项里的上限除外，单位写在字段名里）。
- 资源 id 为整数。播放会话 id 为随机字符串。
- 列表分页：请求 `?offset=0&limit=60`（`limit` 最大 200）；响应 `{ "items": [...], "total": 123 }`。
- 成功：`200`（有内容）或 `204`（无内容）。创建资源返回 `200` 与新资源。
- 接口不做版本前缀。接口只做向后兼容的修改；前端与后端同包发布，不存在版本错配。

### 1.1 认证

- 登录后服务端下发 Cookie `cs_session`：`HttpOnly`、`SameSite=Lax`、`Path=/`；请求协议为 HTTPS（见 `01-architecture.md` 第 6 节）时带 `Secure`。"保持登录"时带过期时间，否则为会话 Cookie。
- 所有会改变状态的请求（`POST` / `PUT` / `PATCH` / `DELETE`）必须带请求头 `X-Requested-With: CineSail`，且 `Origin`（若存在）必须与本站对外协议、主机和端口一致，否则返回 `403 csrf`。仅离开播放器时发往本次会话 `progress` / `stop` 的 `sendBeacon` 免自定义头，仍校验来源和归属。
- 访问级别：

  | 级别 | 含义 |
  |---|---|
  | 公开 | 无需登录 |
  | 浏览 | 已登录用户；或访客观看开启时的未登录访问者 |
  | 用户 | 已登录用户 |
  | 管理员 | 角色为管理员的已登录用户 |

- 未达到级别：未登录返回 `401 unauthorized`；已登录但权限不足返回 `403 forbidden`。
- 条目级隔离：访问者不可见的分类及其条目，一律按不存在处理，返回 `404 not_found`。

### 1.2 错误格式

```json
{ "error": { "code": "invalid_credentials", "message": "invalid username or password", "fields": { "password": "too_short" } } }
```

- `code`：稳定的机器可读代码，前端据此取多语言文案。
- `message`：英文说明，仅用于日志与调试，**不展示给用户**。
- `fields`：可选，字段级错误（字段名 → 错误代码）。
- `detail`：可选，对象，给前端的补充信息。目前用到的：播放错误 `transcode_required` 带 `detail.need`（见 `07-playback.md`）；`forbidden` 带 `detail.reason = "must_change_password"`（见 `08-operations.md` 1.4）。

| HTTP | code | 含义 |
|---|---|---|
| 400 | `bad_request` / `validation` | 参数错误 / 字段校验失败（带 `fields`） |
| 401 | `unauthorized` / `invalid_credentials` / `account_disabled` | 未登录或会话失效 / 用户名或密码错误 / 账户已停用 |
| 403 | `forbidden` / `csrf` / `setup_closed` / `registration_closed` | |
| 404 | `not_found` | 不存在或不可见 |
| 409 | `conflict` / `username_taken` / `last_admin` / `scan_running` | |
| 410 | `session_terminated` | 播放会话被管理员终止（只对它原来的所有者返回，见第 9 节） |
| 413 | `too_large` | 上传过大 |
| 429 | `rate_limited` | 尝试过于频繁（带 `Retry-After`） |
| 500 | `internal` | 未预期的错误 |
| 503 | `ffmpeg_missing` / `busy` | |

播放相关的错误代码见 `07-playback.md` 第 9 节。

数据库锁或写连接队列等待超时返回 `503 busy`，`detail.reason = "database_busy"`。界面对可安全重复的请求自动再试一次；不重放创建、重置密码、备份等可能已经生效的操作，也不把转码或代理名额不足当作数据库繁忙。

## 2. 公共数据结构

```ts
type Kind = 'movie' | 'series' | 'video'
type ItemType = 'movie' | 'series' | 'season' | 'episode' | 'video'

interface LibraryRef { id: number; name: string; kind: Kind }

/** 列表里的条目（卡片） */
interface ItemCard {
  id: number
  type: ItemType
  libraryId: number
  title: string
  year?: number
  rating?: number
  runtimeMs?: number
  seasonCount?: number          // 剧集：还有分集的正片季数，特别篇（第 0 季）不计
  episodeCount?: number         // 剧集、季：其下的分集数
  genres?: string[]             // 最多 3 个，按来源里的先后顺序；第一个是主要类型，卡片上只显示它
  badges: Badge[]               // 规格标签，按默认版本算；剧集取第一集（特别篇排在最后）的默认版本
  art: Art
  series?: { id: number; title: string; season: number; episode: number; episodeTitle?: string }  // 季与分集：所属剧集（季的 episode 为 0）
  user?: UserState              // 仅登录用户；访客的响应里没有这个字段
}

type Badge = 'dv' | 'hdr10' | 'hdr10plus' | 'hlg' | '4k' | 'hd' | 'atmos' | '5.1' | '7.1'

interface Art {                  // 值为图片接口地址（不含宽度参数），无图则缺省
  poster?: string
  backdrop?: string
  thumb?: string
}

interface UserState {
  favorite: boolean
  played: boolean               // 剧集与季：其下可见的分集全部看完才为 true
  positionMs: number
  durationMs: number
  lastPlayedAt?: number
}

interface Person { id: number; name: string; role?: string; image?: string }
```

图片地址形如 `/api/images/items/123/poster?v=4`，前端追加 `&w=<宽度>`。`v` 是不透明的版本标识，图片变了它就变，前端原样使用、不解析。

季与分集卡片的图片：自己没有海报时 `poster` 用所属剧集的海报；`backdrop` 用所属剧集的背景图；分集没有缩略图而剧集有背景图时，`thumb` 仍给出分集自己的缩略图地址，由图片接口回退到剧集背景图（见第 8 节）。

## 3. 启动与初始化

| 方法与路径 | 级别 | 说明 |
|---|---|---|
| `GET /api/health` | 公开 | `{ "status": "ok" }`，供容器健康检查 |
| `GET /api/bootstrap` | 公开 | 前端启动所需的一切，见下 |
| `POST /api/setup/check-path` | 公开（仅未初始化） | `{ path }` → `{ exists, readable, isDir, sample: { videos, folders } }` |
| `GET /api/setup/browse?path=` | 公开（仅未初始化） | 列出子目录，供向导选择文件夹：`{ path, parent, dirs: [{ name, path }] }` |
| `POST /api/setup` | 公开（仅未初始化） | 完成初始化并登录为管理员 |

```ts
// GET /api/bootstrap
interface Bootstrap {
  setupDone: boolean
  site: { name: string; language: string; theme: 'auto' | 'dark' | 'light'; version: string }
  access: { guest: boolean; registration: boolean }
  user: null | { id: number; username: string; displayName: string; role: 'admin' | 'user'; mustChangePassword: boolean }
  canBrowse: boolean                 // 当前访问者是否可浏览
  libraries: LibraryRef[]            // 当前访问者可见的分类，按排序；不可浏览时为空
  plugins: { id: string; version: string; entry: string; scopes: string[] }[]   // 需要在浏览器加载的插件
}

// POST /api/setup
interface SetupRequest {
  language: string
  theme: 'auto' | 'dark' | 'light'
  admin: { username: string; password: string }
  library?: { name: string; kind: Kind; folders: string[] }   // 可省略（"稍后再说"）
  guest: boolean
}
```

`/api/setup*` 在初始化完成后永久返回 `403 setup_closed`。`POST /api/setup` 在一个数据库事务里完成"检查未初始化 → 创建管理员 → 写入设置 → 标记完成"，并发请求只有一个成功。

阶段 2 的 `POST /api/setup` 成功响应为 `{ setupDone: true, user: Bootstrap['user'] }`，同时下发管理员会话 Cookie；会话也在初始化事务里写入。事务提交后即使浏览器断开，仍刷新当前进程的设置缓存。

路径必须是服务器上的绝对路径，最长 4096 字节。`check-path` 只统计当前目录前 200 个子项，不递归、不读文件内容；不存在、不可读或不是目录时返回相应布尔值。`browse` 只列目录，最多 1000 个；空 `path` 在 Windows 返回服务器盘符，在 Linux / macOS 从 `/` 开始，根目录的 `parent` 为空。初始化分类名称 1–80 字符、文件夹 1–32 个，不允许重复目录，也不允许与数据或缓存目录相互包含，以落实媒体只读规则。

## 4. 账户

| 方法与路径 | 级别 | 说明 |
|---|---|---|
| `POST /api/auth/login` | 公开 | `{ username, password, remember }` → `{ user }` |
| `POST /api/auth/logout` | 用户 | 结束当前会话 |
| `POST /api/auth/register` | 公开（需开放注册） | `{ username, displayName, password }` → `{ user }`，并登录 |
| `POST /api/auth/password` | 用户 | `{ current, next }`；成功后其他设备的会话全部失效 |

校验：用户名 3–32 位，仅字母、数字、`.`、`_`、`-`，不区分大小写唯一；密码至少 8 位，最长 128 位；显示名称 1–40 字符。

密码长度按 Unicode 字符数计算，首尾空格是密码的一部分；用户名、显示名称与路径才去除首尾空白。JSON 请求体统一上限为 1 MiB（含空白与分块传输，超出为 `413 too_large`），不接受未知字段、多段 JSON 或错误类型。播放心跳的 `text/plain` 信标同样受限。插件包走专用的上传接口，上限 20 MB（10.4）。

登录失败统一返回 `invalid_credentials`，不区分"用户不存在"与"密码错误"。

## 5. 浏览

| 方法与路径 | 级别 | 说明 |
|---|---|---|
| `GET /api/home` | 浏览 | 首页数据 |
| `GET /api/libraries/:id` | 浏览 | 分类信息与可用筛选项 |
| `GET /api/libraries/:id/items` | 浏览 | 分类内条目（分页） |
| `GET /api/items/:id` | 浏览 | 条目详情 |
| `GET /api/items/:id/episodes?season=N` | 浏览 | 某季的分集：`{ items: Episode[] }` |
| `GET /api/items/:id/related` | 浏览 | 相关推荐：`{ items: ItemCard[] }`，最多 12 个 |

本节全部接口都经过同一个可见性入口（`internal/library` 的 `Viewer`，见 `01-architecture.md` 第 3 节「条目可见性的单一入口」）：分类或条目对当前访问者不可见，与不存在一样返回 `404 not_found`；路径里的 id 写法不对（非正整数）同样是 `404`。查询参数写法不对返回 `400 bad_request`。

```ts
// GET /api/home
interface Home {
  hero: HeroItem[]                    // 最多 6 个：有背景图的近期内容与高分内容交替取、去掉重复；只取电影与剧集
  rows: HomeRow[]                     // 已按展示顺序排好；空行不返回
}
interface HeroItem extends ItemCard { overview?: string; resume?: { itemId: number; label?: string } }
interface HomeRow {
  key: string                         // resume / recent / library:<id> / top
  kind: 'resume' | 'recent' | 'library' | 'top'
  style: 'poster' | 'wide' | 'ranked'
  library?: LibraryRef                // kind = library 时
  items: ItemCard[]                   // 每行最多 20 个；top 为 10 个
}

// GET /api/libraries/:id
interface LibraryInfo extends LibraryRef {
  total: number                       // 分类里的顶层条目数（电影、剧集或普通视频；季与分集不计）
  genres: { name: string; count: number }[]   // 按条目数从多到少，相同的按名称；普通视频分类为一级子文件夹
  hasUhd: boolean                     // 有没有 4K 内容；没有时前端不显示 4K 筛选
}

// GET /api/libraries/:id/items
//   ?genre=剧情 &uhd=1 &sort=added|year|rating|name &order=asc|desc &offset= &limit=
//   默认：sort=added, order=desc；name 默认 asc
```

分类内条目的规则：

- 只返回顶层条目（电影分类是电影，剧集分类是剧集，普通视频分类是视频）。
- `genre` 按名称精确匹配，最长 100 字符；不存在的类型返回空列表而不是错误。`uhd` 只接受 `1` 或 `0`；剧集只要有一集是 4K 就算。
- 排序：`added` 入库时间（剧集按最新一集）、`year` 年份、`rating` 评分、`name` 排序标题。没有年份、评分的条目始终排在最后，不随 `order` 变化；相同的再按入库时间从新到旧。
- `limit` 默认 60、最大 200（超过按 200 处理）；`offset` 超过总数时返回空的 `items` 与正确的 `total`。

首页规则：

- 行的顺序：`resume` → `recent` → 各个电影、剧集分类（按分类排序）→ `top` → 各个普通视频分类。
- `resume`（仅登录用户；随播放进度在阶段 6 接入，在那之前不返回）：有未看完进度的电影、普通视频；每部剧集只出现一次——有未看完的分集则取最近观看的那一集，否则取最近看完一集之后的下一集。按最近观看时间倒序，最多 20 个。`HeroItem.resume` 同样在阶段 6 接入。
- `recent`：全部可见分类中最近入库的电影与剧集（剧集按最新一集的入库时间），最多 20 个。
- `library:<id>`：该分类最近入库的 20 个。普通视频分类 `style = wide`，并排在 `top` 之后。
- `top`：全部可见电影与剧集中评分最高的 10 个（要求有评分），`style = ranked`；不足 5 个时不返回。

```ts
// GET /api/items/:id
interface ItemDetail extends ItemCard {
  originalTitle?: string
  overview?: string
  tagline?: string
  contentRating?: string
  premiered?: string
  studios?: string[]
  genres: string[]                    // 全部，顺序同卡片
  cast: Person[]                      // 演员，最多 30
  directors: Person[]                 // 不带 role
  seasons?: { number: number; title: string; episodeCount: number; art: Art }[]   // 剧集：只列还有分集的季，特别篇（number = 0）排在最后；title 是资料里的季名（没有资料时是 "Season N"），界面按季号显示"第 N 季"
  versions?: Version[]                // 电影、分集、普通视频：默认版本在前；分段影片按段号
  resume?: { itemId: number; positionMs: number; durationMs: number; label?: string }  // 播放按钮指向哪里（阶段 6 接入）
  next?: { itemId: number }           // 分集：下一集（阶段 6 接入）
  path?: string                       // 仅管理员可见
}

interface Version {
  id: number                          // media_files.id
  label: string                       // "4K HDR"、"1080p"、文件名标注
  partNumber?: number                  // 分段影片；界面据此翻译为“第 N 段” / “Part N”
  isDefault: boolean
  remote: boolean                     // .strm 指向网络地址
  probed: boolean                     // 远端片源首次播放前为 false，下列技术字段缺省
  container?: string
  sizeBytes?: number                  // .strm 指向本机文件时是目标文件的大小；指向网络地址时缺省
  durationMs?: number
  bitrate?: number
  video?: { codec: string; width: number; height: number; hdr: string; bitDepth?: number; fps?: number }
  audio: AudioTrack[]
  subtitles: SubtitleTrack[]          // 内嵌与外挂合并：内嵌在前，ref 为 e:<流序号>；外挂在后，ref 为 x:<编号>
}
interface AudioTrack { index: number; codec: string; channels: number; language?: string; title?: string; isDefault: boolean; atmos?: boolean }
interface SubtitleTrack { ref: string; language?: string; title?: string; format: string; text: boolean; isDefault: boolean; forced: boolean; external: boolean }

// GET /api/items/:id/episodes?season=1
interface Episode {
  id: number; season: number; episode: number; episodeEnd?: number
  title: string; overview?: string; runtimeMs?: number; premiered?: string
  art: Art; user?: UserState
}
```

详情、分集与相关推荐的规则：

- 季与分集的 id 也可以查详情：响应的 `type` 是 `season` / `episode`，`series` 指向所属剧集。它们没有自己的页面，前端据此转到剧集详情并停在对应的季（集）上。
- 响应里不出现文件路径；`path` 只对管理员给出。
- `episodes`：`:id` 必须是剧集，否则 `404`。`season` 是季号（`0` 是特别篇），缺省时取第一个正片季（没有正片季时取特别篇）；不存在的季返回空列表。分集按集号排序。没有标题的分集 `title` 为空字符串，前端只显示"第 N 集"。
- `related`：同一种形态（电影对电影、剧集对剧集、视频对视频）、类型有重合的可见条目；重合多的在前，其次按评分、入库时间。没有类型的条目、季与分集返回空列表。

## 6. 搜索

| 方法与路径 | 级别 | 说明 |
|---|---|---|
| `GET /api/search/suggest?q=` | 浏览 | 下拉预览 |
| `GET /api/search?q=&type=&sort=&offset=&limit=` | 浏览 | 结果页 |
| `GET /api/search/trending` | 浏览 | "大家在搜"：`{ items: string[] }`，最多 8 个标题 |
| `POST /api/search/hit` | 浏览 | `{ itemId }`，从搜索结果点进条目时上报；返回 `204` |

本节全部接口与第 5 节一样经过同一个可见性入口（`Viewer`）：只在访问者看得到的分类里匹配，看不到的条目不出现在结果里，也不计入任何数量。

```ts
/** 文字里被查询命中的一段：[起, 止)，按 UTF-16 编码单元计（也就是浏览器里字符串的下标） */
type SearchMark = [start: number, end: number]
/**
 * 搜索结果里的一个条目。
 * marks：标题里被命中的各段，从前到后、互不重叠；没有可标的（因为演员或原名才命中、靠容错才找到）是空数组
 * via：标题没有更好的匹配，是因为这位演员才出现在结果里的
 * original：标题没有更好的匹配，是原始标题被搜到的——title 是原始标题，marks 是其中命中的各段。与 via 不同时出现
 */
type SearchItem = ItemCard & {
  marks: SearchMark[]
  via?: { person: string }
  original?: { title: string; marks: SearchMark[] }
}
/** 搜索结果里的一位演员。count：访问者看得到的作品数（电影、剧集、普通视频）；marks：姓名里被命中的各段 */
interface SearchPerson { id: number; name: string; count: number; image?: string; marks: SearchMark[] }

// GET /api/search/suggest
interface Suggest {
  items: SearchItem[]                 // 最多 5
  people: SearchPerson[]              // 最多 3
  total: number                       // 命中的影片总数（不含演员），用于"查看全部 N 个结果"
}

// GET /api/search
type SearchType = 'all' | 'movie' | 'series' | 'video' | 'person'   // 缺省 all
type SearchSort = 'relevance' | 'year' | 'rating' | 'name'          // 缺省 relevance
interface SearchResult {
  counts: { all: number; movie: number; series: number; video: number; person: number }  // 各类别命中的数量，不随 type 变化；all 是全部影片，不含演员
  people: SearchPerson[]              // type = all 的第一页：最相关的演员，最多 20；type = person：这一页的演员；其余为空数组
  items: SearchItem[]                 // type = person 时为空数组
  total: number                       // 当前类别的总数：type = person 时是演员数，其余是影片数
}

// GET /api/search/trending
interface Trending { items: string[] }   // 标题，最多 8 个，不重复
```

匹配规则（`internal/search`）：

- **归一化**：标题、原始标题、演员姓名和查询都先经过同一道处理，之后只比较剩下的字符——兼容分解（全角转半角、连字拆开）、去掉拉丁 / 希腊 / 西里尔字母上的变音符号、转小写，再去掉空白、标点、符号与控制字符。`ß`、`æ`、`ø`、`ł` 这类拆不开的字母改写成对应的普通字母。假名的浊点、印度系文字的元音符号这类会改变读音的符号保留。
- **词**：归一化时记下每个留下来的字符是不是一个词的开头。拉丁、西里尔这类文字靠空白与标点分词，字母与数字交界处也算（"Apollo13"里的"13"）；撇号不分词（"Don't"是一个词）。汉字、假名这类文字每个字都算一个词的开头。
- **拼音**：查询里的拉丁字母可以当作汉字的读音来对——整个读音（`chaoxi`）、首字母（`cx`）、声母 zh / ch / sh（`chx`），三种可以混用，最后一个字可以只打出读音的前几个字母（`chaox`）；查询里的汉字、数字照字面对（`潮xi`、`lldq2`）。读音不带声调，`ü` 写作 `v`（`lüe` 两种常见打法 `lve`、`lue` 都认）。每个字有一个最常用的读音，常见多音字另认它的其他常用读音（"重庆"`cq`、`zq` 都行）。读音表覆盖中日韩统一表意文字基本区（U+4E00–U+9FFF，简体、繁体常用字都在内），由 `tools/genpinyin` 从 pinyin-data（MIT 许可，源自 Unicode Unihan 数据库）生成后编进程序，不需要联网，也不引入第三方库。
- **评分**（取最高的一档；分数只用来排先后）：

  | 分数 | 命中方式 | 例（查询 → 文字） |
  |---|---|---|
  | 100 | 与查询完全相同 | `潮汐` → 潮汐 |
  | 90 | 以查询开头 | `潮汐` → 潮汐信号 |
  | 84 | 从头按拼音对上，并且一直对到末尾 | `cxxh` → 潮汐信号 |
  | 80 | 从头按拼音对上 | `c`、`cx`、`chaoxi` → 潮汐信号 |
  | 70 | 查询出现在某个词的开头 | `信号` → 潮汐信号；`signal` → Tidal Signal |
  | 60 | 查询出现在一个词的中间，查询至少 3 个字符 | `board` → Cardboard |
  | 50 | 从中间某个字起按拼音对上，查询至少 2 个字符 | `xh`、`xinhao` → 潮汐信号 |
  | 40 | 查询的字符按顺序出现（子序列）；至少 2 个字符，全是拉丁字母与数字的查询至少 3 个 | `潮信` → 潮汐信号 |

  这样分的用意：访问者是从左往右打字的，所以"开头对上"永远排在"中间碰上"前面；一两个字母落在某个词的中间基本是巧合，不算命中（原来单打一个 `c` 会把原名里任何位置带 c 的影片都带出来）。
- **原始标题**降一等：访问者看到的是标题，所以原始标题的命中总排在标题同一档命中的后面，并且排在"标题从头按拼音对上"的后面——完全相同 78、开头 76、词的开头 66、词的中间 58、从头按拼音对上 56、按顺序出现 36；原始标题里从中间按拼音对上的不算。条目按标题与原始标题两者中分数高的计；因为原始标题才命中时带上 `original`，界面把原名显示出来，访问者才看得懂它为什么在结果里。于是输入一个字母时的先后是：标题本身以它开头（比如标题就是英文的影片）→ 中文标题按拼音以它开头 → 原始标题以它开头。这个顺序经主人确认（`00-overview.md` A-27），有专门的测试固定（`TestLatinTitleBeforePinyinBeforeOriginal`），不要随手调分数。
- **只输入一个拉丁字母或数字**时只看开头（上表 90、80、70 三档及原始标题对应的几档），并且不因为演员的姓名对上了就把他的作品带进影片结果（演员本人仍在演员区）。
- **容错**：上面各档在访问者可见的范围内**一个命中都没有**（影片和演员都没有）时，才放宽到最后一档 20——文字里有一段与查询只差几处。写错一个字、多一个字、少一个字各算一处，相邻两个字写反也只算一处。允许的差错数按查询长度定：2 个字及以下不做容错，3–5 个字允许 1 处，6 个字及以上允许 2 处。有任何其他档的命中时不混入容错结果，免得准确的结果后面跟着一串似是而非的。容错只按字面比，不按拼音。
- **演员**：姓名按同样的规则评分（拼音同样适用：`wz` → 闻筝）。命中演员的作品以演员得分的一半加入结果；只有这一半比标题自己的得分高时，条目才按它计分并带上 `via`（多位演员都命中时取得分最高的，同分取排在前面的）。只搜演员，不搜导演。
- **排序**：影片按得分从高到低，同分按评分、年份倒序，再按排序标题与 id（保证顺序稳定）。演员按得分、作品数从多到少、姓名。
- **命中的位置**：`marks` 由服务端按同一套规则算出，前端照着标，不再自己重做一遍匹配——拼音命中标的是对应的汉字（`cx` 标出"潮汐"）。靠容错才找到的不标。
- `sort`：`relevance` 即上面的顺序；`year`、`rating` 从高到低，没有年份、评分的排在最后；`name` 按排序标题从小到大。相同的仍按相关程度。`type = person` 时 `sort` 不起作用。
- 只搜索电影、剧集、普通视频（不含季与分集）。
- 查询长度上限 64 个字符，超出的部分不参与匹配；空查询（或归一化后什么都不剩）返回空结果，不是错误。
- `type`、`sort` 写法不对返回 `400 bad_request`；分页参数同第 5 节。`type = person` 时分页的是演员，其余分页的是影片。

索引：

- 在内存里，按媒体分类分片（分类是可见性的最小单位）。索引本身不知道访问者是谁：每次搜索只把访问者可见的分类交给它，取卡片时再经过 `Viewer` 过一遍，所以索引即使一时落后于数据库也不会漏出不该看到的条目。
- 程序启动后在后台读入一次；第一次搜索时还没读完就当场读。之后随扫描增量更新，只重读发生变化的那一个分类：扫描把条目写进数据库之后一次（不必等逐个文件探测完，新内容就搜得到）、扫描结束时再一次（年份、评分等已经补齐）、分类被删除时一次。重读失败的分类记下来，下一次搜索时再读。
- 不落库，重启后重建。

"大家在搜"（`00-overview.md` 调整记录 A-09、A-24）：

- `POST /api/search/hit` 记一次"从搜索结果点进了这个条目"。只接受电影、剧集、普通视频（季与分集返回 `400 bad_request`）；条目不可见与不存在一样返回 `404 not_found`。访客也可以上报。
- 同一个地址每分钟最多计入 30 次，超出的仍返回 `204` 但不计数——这块内容不该被一个人刷上去，也不必让页面知道。
- `trending` 只加总滚动 30 × 24 小时内的点击（精确到秒），次数相同的按最近一次点击；即使条目一直有人点，过期的点击也立即不参与排名。只取访问者看得到的条目。旧数据库升级前自动备份；旧表只有累计次数和最后一次点击时间，迁移 0006 对窗口内的每个条目只带入能够确定的最后一次，不猜测其他点击发生在哪一天。这个调整不改变收藏或观看历史。
- 不足 8 个时先用**近期热播**补足：最近 30 天里看过的人最多的电影、剧集与普通视频（看的是分集算在剧集上；人数相同的按最近一次观看），同样只取访问者看得到的。仍然不足再用最近添加的内容：先是可见分类里最近添加的电影与剧集，仍然不够（比如只看得到普通视频分类）再用最近添加的普通视频。片库是空的时返回空数组，前端不显示这一块。

## 7. 我的

| 方法与路径 | 级别 | 说明 |
|---|---|---|
| `GET /api/me/favorites?offset=&limit=` | 用户 | 收藏列表（`ItemCard`，按收藏时间倒序） |
| `PUT /api/me/favorites/:itemId` | 用户 | 加入收藏 |
| `DELETE /api/me/favorites/:itemId` | 用户 | 取消收藏 |
| `GET /api/me/history?offset=&limit=` | 用户 | 观看历史（`ItemCard`，带 `user.lastPlayedAt`，倒序）；前端按天分组 |
| `DELETE /api/me/history/:itemId` | 用户 | 移除一条（同时清除进度） |
| `DELETE /api/me/history` | 用户 | 清空 |
| `PUT /api/me/played/:itemId` | 用户 | `{ played: boolean }`；对剧集或季操作时作用于其下全部分集 |

本节的写入接口成功都返回 `204`。访客没有个人数据，全部接口都返回 `401 unauthorized`；条目对当前用户不可见与不存在一样返回 `404 not_found`。

收藏列表与观看历史（阶段 5）：

- 都是标准的分页响应 `{ items: ItemCard[], total }`，分页参数同第 5 节。与其他返回条目的接口一样经过 `Viewer`：所在分类已经不对这个用户开放、或文件已经不在的条目不出现在列表里，也不计入 `total`；记录本身保留，分类重新开放后会再出现。
- 收藏列表：电影、剧集、普通视频，最近收藏的在前。
- 观看历史：有观看时间的电影、分集、普通视频，每个条目一条（保留最近一次），最近看的在前；分集的卡片带 `series`（所属剧集与季、集号）。每条都带 `user`，其中 `lastPlayedAt` 是分组依据，`positionMs` / `durationMs` 是看到哪里，`played` 是否看完（看完的条目续播位置为 0）。观看记录由播放器在阶段 6 写入。
- 移除一条：把这个条目移出历史并清除它的续播位置，"已看"标记与收藏不变；本来就不在历史里的条目同样成功。季、分集等任何可见的条目 id 都接受。
- 清空：清除当前用户全部条目的观看时间与续播位置，包括已经看不到的条目上的记录；"已看"标记与收藏不变。
- 移除与清空之后，首页的"继续观看"行（阶段 6）也随之变化，前端据此让首页数据作废重取。

收藏与已看（阶段 4）：

- 收藏记录在电影、剧集、普通视频上；对季或分集操作返回 `400 bad_request`。重复加入不改变原来的收藏时间；取消一个没有收藏的条目同样成功。
- `played` 必须给出，否则 `400 bad_request`。已看记录在电影、分集、普通视频上；对剧集或季操作时逐一写到其下全部可见的分集上，剧集与季自己的 `user.played` 由分集汇总得出（全部看完才为 `true`）。
- 手动标记不算一次播放：不计入播放次数，也不进入观看历史；同时把续播位置归零（标成未看也一样）。

## 8. 图片

| 方法与路径 | 级别 | 说明 |
|---|---|---|
| `GET /api/images/items/:id/:kind?w=&v=` | 浏览 | `kind` = `poster` / `backdrop` / `thumb` |
| `GET /api/images/people/:id?w=&v=` | 浏览 | 人物头像 |
| `GET /api/wall` | 公开 | 登录页海报墙用的海报：`{ "posters": ["/api/wall/3fa9…", …] }`，最多 24 个地址，原样使用；没有可用的海报时是空数组 |
| `GET /api/wall/:key` | 公开 | 海报墙上的一张图 |

- `w` 归并到固定档位：`160`、`320`、`480`、`780`、`1280`、`1920`（向上取最近档，不超过原图宽度）；缺省为原图。
- 输出 JPEG（质量 82）；带透明通道的原图输出 PNG；无法解码的格式原样返回。
- 图片可以保存，但复用前必须向本站确认权限：已登录请求返回 `Cache-Control: private, no-cache`，获准的匿名请求返回 `public, no-cache`，均带 `Vary: Cookie`。图片和权限都没变时只返回 `304`，不重传图片。带哈希的前端静态资源不受影响。
- 条目不可见或无图返回 `404`，前端显示缺图占位。图片与条目走同一个可见性入口（见第 5 节），不另做判断。
- 分集没有缩略图时回退到所属剧集的背景图。
- 人物头像只在这个人出现在访问者可见的条目里时给出，否则 `404`。

访客观看关闭时，登录页的海报墙（见 `00-overview.md` 调整记录 A-23、A-39）是**唯一**不登录也能读到片库图片的地方，所以口子收得很小：

- 只取**所有人都看得到的分类**：访客设置（`guest.policy`，不论访客观看是否开启）和每一个普通账户的播放设置都包含的分类（`internal/library` 的 `PublicViewer`）。只对部分人开放的分类不会出现在这里。
- 只取电影与剧集的海报，按加入时间从新到旧最多 24 张，同一张图只算一次；文件已经不在的条目不算。
- 响应里只有图片地址。地址里的 `key` 是服务端用本次运行期间的随机密钥算出的不透明标识，不含、也推不出片名、条目 id 和文件路径；程序重启后全部换新。
- 图片固定为 `320` 这一档，请求里的 `w` 不起作用。无法安全生成缩略图时返回 `404`，不回送原文件。响应头 `Cache-Control: public, no-cache`；复用前先核对当前公开范围。
- 每次请求都重新计算这面墙，不留缓存：`key` 不在当前这面墙上（写错、图片换了、所在分类不再对所有人开放、程序重启过）一律 `404`。
- 登录与否、是不是管理员，拿到的都是同一面墙。初始化完成之前与其他接口一样是 `403`。

## 9. 播放

详细语义见 `07-playback.md`。

| 方法与路径 | 级别 | 说明 |
|---|---|---|
| `POST /api/playback/start` | 浏览 | 建立播放会话，返回流地址 |
| `GET /api/items/:id/source-status?versionId=` | 浏览 | 本地片源恢复检查：只返回 `{ready: boolean}`；省略版本时取默认版本。不可见、非本地或非本条目的版本均为 `404`。不访问远端、不建立播放会话 |
| `POST /api/playback/:sid/switch` | 浏览 | 切换音轨、画质、字幕烧录或版本，返回新的流地址 |
| `POST /api/playback/:sid/progress` | 浏览 | 上报进度并维持会话 |
| `POST /api/playback/:sid/stop` | 浏览 | 结束会话 |
| `GET /api/stream/:sid/file` | 会话 | 本地文件直出（支持 Range） |
| `GET /api/stream/:sid/proxy` | 会话 | 远端文件中继（支持 Range） |
| `GET /api/stream/:sid/proxy/hls/*` | 会话 | 远端 HLS 的中继（播放列表改写 + 分段） |
| `GET /api/stream/:sid/hls/:generation/index.m3u8` | 会话 | 转封装 / 转码的当前版本播放列表 |
| `GET /api/stream/:sid/hls/:generation/init.mp4`、同目录 `seg-:n.m4s` | 会话 | 初始化段与媒体分段 |
| `GET /api/stream/:sid/status` | 会话 | `{error?:string}`：原生播放器无法读取媒体请求的错误正文时，用它取得当前流最后一个服务端错误代码 |
| `GET /api/stream/:sid/subtitles/:ref.vtt` | 会话 | 文本字幕（WebVTT） |
| `POST /api/playback/:sid/subtitles/search` | 用户 | 在线搜索字幕（由字幕插件提供），返回候选列表 `{ results: { key, plugin, language, title, format, score? }[] }` |
| `POST /api/playback/:sid/subtitles/download` | 用户 | `{ key }`：下载选中的字幕并登记为该视频的外挂字幕，返回新的 `SubtitleTrack`（带 `url`） |

在线搜索字幕只在至少有一个字幕插件处于运行中时可用（`PlaybackInfo.subtitleSearch` 为 `true`），访客不可用。`key` 是服务端生成的不透明标识，只在该播放会话内有效；候选内容与插件自用数据保存在服务端，不经过浏览器。详见 `plugin-spec.md` 8.5。

"会话"级别：`sid` 有效，且请求者就是建立该会话的用户（访客会话校验同一个访客 Cookie `cs_guest`，见 `08-operations.md` 1.5）。

```ts
// POST /api/playback/start
interface PlaybackStart {
  itemId: number
  versionId?: number                 // 缺省：上次使用的版本，否则默认版本
  startMs?: number                   // 缺省：续播位置
  audioIndex?: number                // 缺省：按偏好语言与默认轨选择
  subtitle?: string                  // 字幕 ref 或 "off"；缺省按偏好
  quality?: 'auto' | 'original' | '1080p' | '720p' | '480p'
  failedMode?: 'direct' | 'remux' | 'audio'   // 自动降级时带上：上一次失败的方式
  prefs?: { audioLang?: string; subtitleLang?: string; quality?: string } // 本机偏好；只有允许视频转码的账户才沿用已记住的画质
  caps: Capabilities
}
interface Capabilities {
  containers: string[]               // 'mp4' | 'webm' | 'hls-native' | 'mse'
  video: { codec: string; maxBitDepth: 8 | 10; hdr: boolean; dv: boolean }[]
  audio: string[]                    // 'aac' | 'mp3' | 'opus' | 'flac' | 'ac3' | 'eac3'
  maxWidth: number; maxHeight: number
}

interface PlaybackInfo {
  sessionId: string
  mode: 'direct' | 'remux' | 'audio' | 'video'
  remote: boolean
  proxied: boolean
  live: boolean
  stream: { type: 'file' | 'hls'; url: string }      // url 为站内相对地址；浏览器直连远端时为远端地址
  durationMs?: number
  startMs: number
  versionId: number                   // 当前选中的文件版本
  quality: string                     // 当前选择的档位，默认 auto
  item: { id: number; type: ItemType; title: string; subtitle?: string; year?: number; art: Art; seriesId?: number; season?: number; next?: { itemId: number; title: string } }
                                                     // 分集：title 是剧集名，subtitle 是"S1 E3　分集标题"；next 是下一集
  video?: { codec: string; width: number; height: number; hdr: string }      // 实际送达浏览器的画面
  source?: { codec: string; width: number; height: number; hdr: string }     // 源文件的画面
  audio: { index: number; tracks: AudioTrack[] }
  subtitles: { selected: string; burned: boolean; dropped?: boolean; tracks: (SubtitleTrack & { url?: string })[] }
  subtitleSearch: boolean                            // 当前访问者能否在线搜索字幕
  versions: { id: number; label: string }[]
  qualities: { id: string; available: boolean }[]    // 无视频转码权限时仅 original
  heartbeatSec: number
}
```

`progress` 请求体：`{ positionMs, paused, ended?, durationMs?, subtitle? }`，返回 `204`（`durationMs` 是播放器量到的时长，服务端还不知道时长时采用；`subtitle` 是此刻选着的文本字幕 ref 或 `off`，用来记住字幕选择）。会话已经不存在时返回 `404 not_found`，播放器据此在原位置重新建立会话；会话是被管理员终止的，则对它原来的所有者返回 `410 session_terminated`（终止后保留 10 分钟），播放器停下并显示提示，不再悄悄重建。`stop` 请求体：`{ positionMs }`。两者都接受 `navigator.sendBeacon` 发出的请求（`Content-Type: text/plain`，内容为 JSON；此时以 Cookie + `sid` 校验，不要求 `X-Requested-With`）。

`switch` 请求体为 `{ positionMs, caps, versionId?, audioIndex?, subtitle?, quality?, failedMode? }`。成功沿用同一个会话；失败保留原选择。换版本时按新文件重新选轨，不沿用其他文件的轨道编号。自动降级使用当前方式作为 `failedMode`，最多两次。`subtitles.dropped` 表示由于缺少烧录权限而关闭了图形字幕，播放器应提示，但不打断影片。

- 外挂与本地内嵌文本轨都带 WebVTT 地址（`x:<id>`、`e:<流编号>`）。图形字幕无独立地址，烧录后 `burned` 为真；远端内嵌文本轨不提供。
- 流接口不接受任何地址参数：代理转发的地址只取自会话里记着的 `.strm` 目标。
- 别人的会话、已结束的会话一律 `404 not_found`；被管理员终止的会话对原所有者是 `410 session_terminated`，对其他人仍是 `404`。
- 浏览接口随之多出的字段：首页多一行 `{ key: 'resume', kind: 'resume', style: 'wide' }`（排在最前；条目是电影、普通视频或分集，点了直接播放）；`HeroItem.resume`、`ItemDetail.resume`（`{ itemId, positionMs, durationMs, label? }`：播放按钮该播哪个条目、从哪里继续；剧集的 `label` 是 `S1 E3`；没有可播放的文件时缺省）与分集详情的 `next`（`{ itemId }`）。

## 10. 管理后台

全部为管理员级别，前缀 `/api/console`。

### 10.1 概览

| 方法与路径 | 说明 |
|---|---|
| `GET /overview` | 统计、分类（含扫描状态）、维护任务、最近活动（8 条）、最近入库（12 个） |
| `GET /overview/live` | 实时部分：正在播放的会话、CPU、内存、上行速率、转码任务数、缓存占用、各分类的扫描状态与进度、维护任务状态。供每 3 秒轮询 |
| `GET /activity?offset=&limit=` | 活动日志分页，从新到旧：`{ items: ActivityEntry[], total }`（`limit` 默认 60、最大 200） |
| `DELETE /playback/:sid` | 终止一个播放会话：保存进度、停止转码。成功 `204`，会话不存在 `404` |
| `POST /tasks/:name/run` | 立即执行一个维护任务，返回它此刻的 `TaskState`（`running` 为真），任务在后台执行，结果从概览读取。名称不存在 `404`；正在执行 `409 conflict` |

```ts
interface ConsoleOverview {
  version: string
  startedAt: number                      // 程序启动的时间（Unix 秒），界面据此显示"已运行多久"
  stats: { movies: number; series: number; episodes: number; videos: number; users: number; online: number }
  libraries: Library[]                   // 与 10.2 相同
  tasks: TaskState[]                     // 固定五项，顺序同 08-operations.md 第 5 节
  activity: ActivityEntry[]
  recent: RecentItem[]
}
interface ConsoleLive {
  sessions: PlaybackSession[]            // 先开始的在前
  system: { memoryTotal: number; samples: SystemSample[] }   // 从旧到新，最多 60 个（3 分钟）
  transcode: { available: boolean; video: number; videoLimit: number; hardware: 'software' | 'nvenc' | 'qsv' | 'vaapi' | 'videotoolbox'; cacheBytes: number; cacheLimitBytes: number }
  dataDiskLow: boolean                   // 数据盘剩余不足 200 MiB；与扫描、备份的判断相同
  cacheDiskLow: boolean                  // 缓存盘剩余不足 1 GiB；不影响直接播放
  latestActivityId: number               // 无活动时是 0；有新活动才重新取概览
  scans: LibraryScanState[]              // 按分类顺序；不带 lastScan
  tasks: TaskState[]
}
interface SystemSample { at: number; cpu?: number; memoryUsed?: number; uploadBps?: number }   // cpu 为 0–100；读不到的指标缺省
interface PlaybackSession {
  id: string; itemId: number; title: string; subtitle?: string; poster?: string
  mode: 'direct' | 'remux' | 'audio' | 'video'; remote: boolean; proxied: boolean; live: boolean
  device?: string; client?: string; ip: string
  positionMs: number; durationMs?: number; paused: boolean; startedAt: number
  source?: PictureInfo; video?: PictureInfo          // 片源的画面规格 / 实际送到浏览器的
  audio?: { codec: string; channels: number }
  user?: { id: number; username: string; displayName: string }   // 访客没有
}
interface TaskState {
  name: 'cache_cleanup' | 'db_backup' | 'session_cleanup' | 'media_check' | 'db_optimize'
  schedule: { every: 'hour' | 'day' | 'week' | 'month'; time?: string; weekday?: number; day?: number }   // time 为 HH:MM；weekday 0 = 周日
  enabled: boolean                       // 只有 db_backup 会关闭（backup.enabled）
  running: boolean
  deferred: boolean                      // db_optimize 因为有人正在观看而推迟
  lastStartedAt?: number; lastFinishedAt?: number
  lastStatus?: 'ok' | 'failed' | 'skipped'
  lastDetail?: Record<string, unknown>   // 各任务的明细，见 08-operations.md 第 5 节
  nextRunAt?: number
  keep?: number                          // 只有 db_backup：保留的自动备份份数
}
interface ActivityEntry { id: number; at: number; level: 'info' | 'warn' | 'error'; type: string; params: Record<string, unknown> }
interface RecentItem { id: number; type: 'movie' | 'series' | 'video'; title: string; libraryId: number; libraryName: string; poster?: string; addedAt: number }
```

- `stats.online` 是最近 10 分钟内有过请求的账户数（登录会话的最近使用时间最多每 5 分钟记一次）。失效的条目不计入统计与最近入库。
- 系统状态**按需采样**：第一次请求 `/overview/live` 时开始，每 3 秒一个点；最后一次请求 60 秒后停止并清空。刚开始时只有一个点（只含内存），占用率与速率从第二个点起才有。
- 活动的 `params` 始终是对象。带 `libraryId` 的活动由接口补上 `libraryName`（分类现在的名称）；分类已被移除时没有这一项。各类型的参数见 `08-operations.md` 第 9 节。
- 会话信息里没有文件路径和远端地址。

### 10.2 媒体分类

| 方法与路径 | 说明 |
|---|---|
| `GET /libraries` | 全部分类（含文件夹、统计、扫描状态、三张代表海报） |
| `POST /libraries` | 新建：`{ name, kind, folders, watch, dailyScan, localMeta }`，创建后立即扫描 |
| `PUT /libraries/:id` | 修改（`kind` 不可改）；文件夹有变化时触发扫描 |
| `DELETE /libraries/:id` | 移除分类及其数据库记录与进度；不触碰文件 |
| `PUT /libraries/order` | `{ ids: number[] }` |
| `POST /libraries/:id/scan` | 触发扫描；`{ full?: boolean }`，`full` 时忽略缓存重新读取全部元数据 |
| `GET /libraries/:id/scan` | 读取该分类的扫描状态、实时进度与上次扫描结果 |
| `POST /scan` | 扫描全部分类 |
| `GET /fs?path=` | 浏览服务器目录（仅列出子目录），供选择文件夹 |
| `POST /fs/check` | `{ path }` → 同 `setup/check-path` |

阶段 3：分类列表响应 `{ items: Library[], total, dailyScanTime }`（`dailyScanTime` 是系统设置里的定时扫描时间 `scan.daily_time`，界面据此写出"每天几点扫描"）；创建与修改返回完整 `Library`；排序、删除和扫描全部成功返回 `204`。单分类扫描触发返回当前 `LibraryScanState`，重复触发合并，不报冲突。修改可省略 `kind`，其余名称和文件夹必须完整提交；省略扫描开关时保留原值，新建默认 `watch=true`、`dailyScan=false`、`localMeta=true`。路径校验与初始化相同，同一分类的根文件夹不能重复或互相包含。

```ts
interface ScanReport { durationMs: number; added: number; updated: number; removed: number; warnings: { code: string; path: string }[] }
interface ScanProgress { phase: 'idle' | 'traverse' | 'persist' | 'probe' | 'thumbnail' | 'disk_low'; completed: number; total: number; watchUnavailable?: boolean }
interface Library extends LibraryRef {
  position: number; folders: string[]; watch: boolean; dailyScan: boolean; localMeta: boolean
  scanState: 'idle' | 'queued' | 'scanning'; lastScanAt?: number; lastScan?: ScanReport; createdAt: number
  itemCount: number; episodeCount: number; fileCount: number; posters: string[]; progress?: ScanProgress
}
interface LibraryScanState { libraryId: number; state: Library['scanState']; lastScanAt?: number; lastScan?: ScanReport; progress?: ScanProgress }
```

`itemCount` 只统计可见的电影、剧集、普通视频，分集另计 `episodeCount`；`fileCount` 是未失效的版本数。`posters` 最多三张图片接口地址。扫描警告与路径只由管理员接口返回。后台的媒体分类页（阶段 8）用的就是这一组接口。

### 10.3 用户与访客

| 方法与路径 | 说明 |
|---|---|
| `GET /users` | 用户列表（含播放设置、最近活动、在线状态） |
| `POST /users` | 新建：`{ username, displayName, password, role, policy }` |
| `PUT /users/:id` | 修改显示名称、用户名、角色、播放设置、停用状态 |
| `DELETE /users/:id` | 删除用户及其全部个人数据 |
| `POST /users/:id/reset-password` | 生成临时密码并返回一次；该用户全部会话失效，下次登录必须改密 |
| `GET /guest`、`PUT /guest` | 访客开关与访客播放设置 |

保护规则：不能删除、停用或降级自己；不能使系统失去最后一个可用的管理员（返回 `409 last_admin`）。

落实时定下的细节（阶段 9）：

- `GET /users` 返回 `{ items, total, libraries }`。每个账户：`{ id, username, displayName, role, disabled, mustChangePassword, policy, createdAt, lastActiveAt?, online }`——管理员排在前面，其余按创建时间；`online` 指最近 10 分钟内有过请求；`lastActiveAt` 在登出、被重置密码之后仍然保留。`libraries` 是全部分类（`{ id, name, kind }`，按前台导航顺序），供"可见分类"选择。响应里没有密码与任何凭据。
- `policy` 的结构与 `guest.policy` 相同：`{ remux, audioTranscode, videoTranscode, proxy, maxBitrateKbps, maxStreams, libraries }`，`libraries` 是 `"all"` 或分类 id 的数组。依赖关系由服务端强制（`07-playback.md` 第 3 节）：允许视频转码时音频转码与重新封装一并视为允许；不允许视频转码时码率上限归零。管理员的 `policy` 不生效（始终不受限制），照原样保存，以后改回普通用户时沿用。
- `POST /users`：`displayName` 留空时用用户名；`role` 缺省为 `user`；`policy` 缺省为新用户的默认设置。校验不过返回 `400 validation`，`fields` 里是 `username`、`password`、`displayName`、`role`、`policy` 中出问题的那几项；用户名已被占用（不分大小写）返回 `409 username_taken`。成功返回新建的账户。
- `PUT /users/:id`：五项都可选，只改提交了的；返回修改后的账户。停用会立即撤销该账户的全部登录并结束它正在进行的播放。
- **对自己的账户做受保护的操作返回 `409 self_protected`**（删除、停用、降级自己，以及在后台重置自己的密码——改自己的密码走前台的账户设置）。这里故意不用 `403`：前端把后台接口的 `403` 当作"当前账户已经不是管理员"，会带回后台登录页。
- `POST /users/:id/reset-password` 返回 `{ password }`，带 `Cache-Control: no-store`。临时密码只在这一次响应里出现：不写日志，活动记录里只有"重置了谁的密码"。该账户正在进行的播放同时结束。
- `GET /guest`、`PUT /guest`：`{ enabled, policy }`，`PUT` 时两项都可选。关闭访客观看会立即结束访客正在进行的播放，未登录的请求一律返回 `401`。
- 活动记录：`user.created`、`user.deleted`、`user.password_reset`（参数只有 `username`）；`guest.changed`（`enabled`）；修改访客播放设置记为 `settings.changed`（`sections: ["guest"]`）。

### 10.4 插件

| 方法与路径 | 说明 |
|---|---|
| `GET /plugins` | 已安装插件列表 |
| `POST /plugins` | 上传安装（`multipart/form-data`，字段 `file`，上限 20 MB）；同标识已存在时先返回 `409 plugin_exists`，带 `?replace=1` 再传一次才升级 |
| `GET /plugins/:id` | 详情：清单、状态、配置结构、当前配置（机密字段不返回值，只说明是否已设置） |
| `PUT /plugins/:id/enabled` | `{ enabled }` |
| `PUT /plugins/:id/config` | 保存配置（机密字段不传或传 `null` 表示不修改，传空字符串表示清除） |
| `POST /plugins/:id/test` | 用请求体里的配置（未保存也可以）调用插件的配置校验钩子，返回 `{ ok, message?, fields?, codes? }` |
| `POST /plugins/:id/tasks/:taskId/run` | 立即执行插件声明的一个定时任务 |
| `PUT /plugins/order` | `{ ids: string[] }` |
| `DELETE /plugins/:id` | 卸载 |

另有两个浏览级别的接口，给浏览器端插件用（见 `plugin-spec.md` 第 9 节）：

- `GET /api/plugins/:id/context` → `{ config, locales }`：`config` 只含清单里标记为 `public` 的配置项，`locales` 是插件包里的文案（按语言）。
- `POST /api/plugins/:id/rpc/:method`，请求体 `{ params }` → `{ result }`：调用插件自己的服务端方法。插件抛错时为 `502 plugin_error`；插件没在运行时为 `409 plugin_not_running`；每个访问者每分钟最多 120 次。

插件的浏览器端文件由 `GET /plugins/:id/<路径>` 提供（只从它的安装目录读取，只有运行中的插件可取）。

落实时定下的细节（阶段 11）：

- 列表项 `{ id, name, version, description?, author?, icon?, provides, enabled, status, detail?, lastError?, lastErrorAt?, dev, hasConfig, installedAt, updatedAt }`，按管理员排好的顺序给出。`name`、`description` 是"一句话或按语言给出"的文字，由前端按界面语言取。`status` 取 `disabled` / `running` / `needs_setup` / `error` / `incompatible`；`detail` = `{ code, message? }`，`code` 取 `api_version`、`app_version`、`missing_config`、`load_failed`、`export_missing`、`files_missing`、`auto_disabled`。`dev` 为真表示它来自开发目录（`CINESAIL_PLUGIN_DEV`），不能在后台卸载或替换（`409 plugin_dev`）。
- 详情在列表项之外另有 `apiVersion`、`minAppVersion`、`homepage`、`license`、`library`（是否声明了读取片库）、`events`（订阅的事件）、`fields`（清单里的配置项）、`values`（当前值，不含机密项）、`secrets`（`{ 配置项: 是否已设置 }`）、`tasks`（每个定时任务的周期、上次与下次执行时间、上次结果）、`network`（它能访问的主机）、`canTest`（是否导出了配置校验）。
- 上传：不是有效的插件包时为 `422 plugin_invalid`，`message` 是原因（英文，面向插件作者）；超过 20 MB 为 `413 too_large`；同标识已安装为 `409 plugin_exists`，`detail` 里有 `id`、`current`、`next` 两个版本号，界面据此询问是否替换。安装后默认停用，升级保留原来的启用状态与配置。
- 保存与测试配置的请求体都是 `{ values: { … } }`。保存返回 `{ result, plugin? }`：`result` 与测试接口的返回相同；通过时 `plugin` 是保存后的详情。`codes` 是宿主自己查出的问题（`{ 配置项: required / invalid / range / too_long }`），`fields` 与 `message` 是插件的配置校验给出的文字。校验不通过时不保存，状态码仍是 `200`。
- 立即执行定时任务：插件没在运行为 `409 plugin_not_running`；这个任务正在执行为 `409 task_running`。
- 排序：`ids` 必须把每个已安装的插件恰好列出一次，否则 `400 bad_request`。
- 启用、停用、保存配置、排序、升级、卸载都立即生效；涉及元数据或海报的变化会让后台重新走一遍"补资料"，涉及媒体识别的变化会重新扫描。
- 播放接口返回的 `item` 增加 `episode`、`episodeTitle`（分集）与 `externalIds`，供浏览器端插件的 `PlayerHandle.info` 使用。
- `GET /api/console/activity?offset=&limit=` → `{ items, total }`，每页最多 200 条；活动列表页每次取 50 条。

### 10.5 设置与维护

| 方法与路径 | 说明 |
|---|---|
| `GET /settings` | 全部可编辑设置，以及只读信息（端口、数据目录、缓存目录、硬件加速检测结果、本次请求识别出的客户端 IP 与协议） |
| `PATCH /settings` | 部分更新：`{ "site.name": "…", … }`；逐项校验，全部通过才写入 |
| `GET /about` | 版本、插件接口版本、FFmpeg 版本、目录、平台 |
| `POST /update-check` | 查询 GitHub 上的最新发行版：`{ current, latest, hasUpdate, url }` |
| `GET /backups` | 备份文件列表 |
| `POST /backups` | 立即备份 |

落实时定下的细节（阶段 9）：

- `GET /settings` 返回 `{ values, info }`。`values` 是设置页能改的 17 项：`site.name`、`site.language`、`site.theme`、`access.guest`、`access.registration`、`access.session_days`、`transcode.hwaccel`、`transcode.max_video`、`transcode.cache_limit_gb`、`transcode.idle_release`、`network.proxy_concurrency`、`network.trusted_proxies`、`backup.enabled`、`backup.time`、`backup.keep`、`history.retention_days`、`scan.daily_time`。初始化标记、访客播放设置（走 `/guest`）、检查更新的结果不在其中，也不能经 `PATCH` 修改。
- `info`：`{ port, dataDir, cacheDir, backupDir, hardware, client }`，全部只读。`hardware` = `{ available, ready, detected, active, autoVideoLimit }`：`available` 为假表示没有找到 FFmpeg；`ready` 为假表示检测还在进行（刚启动，或刚改了硬件加速的设置）；`detected` 是检测到可用的硬件编码方式；`active` 是按当前设置实际使用的（`software` 或其中一种）；`autoVideoLimit` 是"同时转码上限"设为自动时的实际数值。`client` = `{ ip, proto, viaProxy }`，是这一次请求被识别成的客户端地址与协议；`viaProxy` 只在对端属于受信任的代理、**并且**这次请求确实带着转发头（`X-Forwarded-For` / `X-Real-IP` / `Forwarded` / `X-Forwarded-Proto` / `X-Forwarded-Host`）时为真——在服务器本机直接打开时，对端 `127.0.0.1` 虽然默认受信任，但没有经过谁转发，为假。
- `PATCH /settings` 成功后返回与 `GET /settings` 相同的结构。不在上面 17 项里的键、取值不合法的键，一律 `400 validation`，`fields` 里以键名列出（`unknown` 或 `invalid`），**一项都不写入**。保存后立即生效，不需要重启。真的改了值才记一条 `settings.changed`，参数 `sections` 是改到的模块（`site` / `access` / `transcode` / `network` / `maintenance`），不记具体的值；访客开关变化另记 `guest.changed`。
- `GET /about`：`{ version, pluginApi, ffmpeg: { found, version?, path?, outdated }, dataDir, cacheDir, platform, update }`。`outdated` 表示 FFmpeg 低于 6.1；`update` 是上一次检查更新的结果（没检查过为 `null`），其中的 `hasUpdate` 按现在运行的版本重新判断。
- `POST /update-check`：`{ current, latest, hasUpdate, url?, checkedAt }`。只在管理员点击时向 GitHub 查版本，不在后台自动查询；与播放远端媒体、启用插件按授权联网是不同的操作。`latest` 为空表示仓库里还没有正式发行版；`url` 只在它确实是 `https://github.com/` 下的地址时给出。连接失败、超时（10 秒）或对方返回异常时为 `502 update_unreachable`，上一次的结果保留。
- `GET /backups`：`{ items, total, dir }`，`items` 里每个文件 `{ name, kind, sizeBytes, createdAt }`，新的在前；`kind` 为 `auto`（每天自动）、`manual`（手动）、`pre-migrate`（升级前）。只有文件名，没有下载接口——恢复在服务器上用命令行做（`08-operations.md` 8.2）。
- `POST /backups`：做一份手动备份，返回最新的列表并附 `created`（新文件名）。已有一份正在做时 `409 conflict`；数据目录所在磁盘剩余不足 200 MB 时 `507 disk_low`。手动备份不记活动；它不占自动备份的份数，自己最多保留最近 5 份。

## 11. 实现要求

- 每个处理器开头声明访问级别（通过路由注册时的包装函数），**没有声明级别的路由不得注册**。
- 所有输入都做长度与取值校验；字符串去除首尾空白；路径参数做规范化。
- 列表接口的排序字段使用白名单，不拼接来自请求的 SQL 片段；所有查询使用参数绑定。
- 响应里不出现密码散列、会话令牌、远端媒体地址中的凭据（代理开启时浏览器完全不接触远端地址）、其他用户的个人数据。
- 接口变更时同步更新本文与 `web/src/api/types.ts`。

# CineSail 插件开发规范与接口协议

> 接口版本（`apiVersion`）：**1**
> 本文既是插件开发者的手册，也是主程序实现插件宿主的规范。两者以本文为准；接口有任何变化，必须先改本文并在第 18 节登记。

## 1. 概述

### 1.1 插件能做什么

| 扩展点 | 标识 | 作用 | 运行位置 |
|---|---|---|---|
| 媒体识别 | `analyzer` | 修正或补充从文件名识别出的标题、年份、季集号 | 服务器 |
| 元数据 | `metadata` | 联网取得简介、评分、类型、演职员等资料 | 服务器 |
| 海报 | `artwork` | 联网取得海报、背景图、剧照 | 服务器 |
| 播放解析 | `resolver` | 把 `.strm` 里的特殊链接（网盘分享、需要签名的地址等）解析为可播放的真实地址 | 服务器 |
| 字幕 | `subtitles` | 联网搜索并下载字幕 | 服务器 |
| 定时任务 | `task` | 按周期执行插件自己的后台工作 | 服务器 |
| 播放器 | `player` | 给播放器添加按钮、设置项、浮层与行为 | 浏览器 |

辅助能力（不单独作为扩展点展示）：订阅站内事件（`events`）、供浏览器端调用的服务端方法（`rpc`）、配置校验（`validateConfig`）。

一个插件可以同时提供多个扩展点。

### 1.2 设计原则

- **轻**：插件是一个压缩包，里面是清单加上一两个 JavaScript 文件。不需要编译环境，不需要重启网站。
- **受控**：服务端代码运行在内嵌的 JavaScript 沙箱里，只能通过宿主提供的接口做事；能访问哪些网络地址由清单声明并在安装时展示给管理员。
- **不拖累主程序**：每次调用都有时限；插件出错只影响它自己那一步，连续出错会被自动停用。
- **可演进**：接口带版本号，新增能力不破坏旧插件。

### 1.3 信任模型

插件由管理员手动上传安装，属于**受信任的代码**。沙箱与权限声明用来限制影响范围、防止意外，不能替代"只安装来源可信的插件"——尤其是浏览器端部分，它与网站页面运行在同一环境里。

## 2. 插件包

插件包是一个 ZIP 压缩文件，扩展名 `.zip` 或 `.csplugin`，大小不超过 20 MB，解压后不超过 50 MB、不超过 500 个文件。`plugin.json` 必须位于压缩包根目录。

```
plugin.json            清单（必需）
main.js                服务端入口（提供服务端扩展点时必需）
web/
  index.js             浏览器端入口（提供 player 扩展点时必需）
  …                    浏览器端用到的其他静态文件（脚本、样式、图片）
locales/
  zh-CN.json           插件自己的文案（可选）
  zh-TW.json           繁体中文（台湾）文案（可选）
  en.json
icon.png               图标（可选；PNG 或 SVG，建议 256×256）
README.md              说明（可选；宿主会读取前 20000 字符随详情接口返回，当前管理后台未直接渲染，对外说明建议同时填写 homepage）
LICENSE                许可证（可选）
```

安装时的校验（任一不通过则拒绝安装并说明原因）：

- 是合法的 ZIP；不含绝对路径、`..`、符号链接；文件名为合法 UTF-8。
- `plugin.json` 存在且符合第 4 节；`id` 与版本号格式合法。
- 清单引用的文件（`main`、`web.entry`、`icon`）都存在。
- `main.js` 能通过语法检查。

若 `apiVersion` 不在当前程序支持范围内，或 `minAppVersion` 高于当前程序版本，插件仍可完成安装，但状态置为"不兼容"（`incompatible`）且无法启用（CLI 校验 `cinesail plugin validate` 对不支持的 `apiVersion` 报错、对较高的 `minAppVersion` 给出警告）。

安装后文件解压到 `<数据目录>/plugins/<id>/`，运行时只读。

## 3. 版本与兼容

涉及三个互相独立的版本号：

| 版本 | 含义 | 格式 |
|---|---|---|
| 接口版本 `apiVersion` | 本协议的版本 | 整数，当前为 `1` |
| 插件版本 `version` | 插件自己的版本 | 语义化版本 `主.次.修订` |
| 最低程序版本 `minAppVersion` | 插件要求的 CineSail 最低版本 | 语义化版本，可省略 |

### 3.1 接口版本的规则

1. **向后兼容的变化不提升接口版本**：新增宿主函数、新增扩展点、新增事件、给请求对象增加字段、给返回对象增加可选字段、新增配置字段类型。
2. **不兼容的变化必须提升接口版本**：删除或改名任何函数、字段、事件；改变已有字段的含义或类型；改变调用时机导致旧插件行为错误。
3. 主程序在提升接口版本后，**至少在随后的两个次版本中继续支持上一个接口版本**（通过适配层），并在发行说明里提前预告停止支持的时间。
4. 插件声明的 `apiVersion` 不在主程序支持范围内 → 状态为"不兼容"，不加载，其配置与数据保留。
5. 主程序永远不会因为升级而删除插件的文件、配置或存储数据。

### 3.2 能力探测

因为第 1 条的存在，同一个接口版本下，较新的程序可能比较旧的程序多一些能力。插件用能力名探测，而不是比较程序版本：

```js
if (cs.host.has('subtitles.hash')) { /* 使用较新的能力 */ }
```

每一项在接口版本 1 发布之后新增的能力，都会在第 18 节登记一个能力名。接口版本 1 发布时自带的全部内容不需要探测。

### 3.3 插件开发者的约定

- 请求对象里出现不认识的字段时忽略它。
- 返回对象里只放本文定义的字段；多余字段会被宿主丢弃。
- 需要较新能力时，要么用 `cs.host.has` 做降级，要么在清单里写 `minAppVersion`。

### 3.4 升级与降级插件

上传一个 `id` 相同的插件包即为升级（或降级）：文件整体替换，**配置与存储数据保留**；新清单里已不存在的配置项在下次保存时丢弃；新增的必填项未填时状态变为"需要配置"。后台在替换前显示"当前版本 → 新版本"供确认。

## 4. 清单 `plugin.json`

```jsonc
{
  "id": "example.tmdb",                    // 必需。唯一标识
  "name": { "zh-CN": "TMDB 资料", "en": "TMDB Metadata" },   // 必需。字符串，或按语言给出
  "version": "1.2.0",                      // 必需
  "apiVersion": 1,                         // 必需
  "description": { "zh-CN": "从 TMDB 获取影片资料与海报。", "en": "Fetch metadata and artwork from TMDB." },
  "author": "Example",
  "homepage": "https://example.com/cinesail-tmdb",
  "license": "MIT",
  "minAppVersion": "0.1.0",
  "icon": "icon.png",

  "provides": ["metadata", "artwork"],     // 必需。提供的扩展点
  "main": "main.js",                       // 服务端入口，默认 main.js
  "web": { "entry": "web/index.js", "scopes": ["player"] },   // 浏览器端入口

  "permissions": {
    "network": ["api.themoviedb.org", "*.tmdb.org", "config:serverUrl"],
    "library": true
  },

  "resolver": {                            // 仅 resolver：认领哪些地址
    "schemes": ["alipan"],
    "hosts": ["pan.example.com"],
    "patterns": ["^https?://[^/]+/share/[A-Za-z0-9]+"]
  },

  "tasks": [                               // 仅 task
    { "id": "refresh", "name": { "zh-CN": "刷新缓存", "en": "Refresh cache" }, "schedule": { "every": "6h" } }
  ],

  "events": ["item.added", "playback.stopped"],   // 订阅的事件

  "config": [ /* 配置项，见第 10 节 */ ]
}
```

字段规则：

| 字段 | 规则 |
|---|---|
| `id` | 3–64 个字符，匹配 `^[a-z0-9]+(\.[a-z0-9-]+)+$`（反向域名风格，如 `yourname.tmdb`）。前缀 `cinesail.` 保留给官方插件 |
| `name`、`description` 及其他面向用户的文字 | 字符串，或 `{ "<语言代码>": "…" }`。按语言给出时必须包含 `en`；界面语言没有对应文字时用 `en` |
| `version` | 语义化版本 |
| `provides` | 第 1.1 节的标识，至少一个。声明了却没有在代码里实现对应接口 → 启用失败 |
| `main` | 提供任何服务端扩展点、事件、`rpc` 或 `validateConfig` 时必需 |
| `web.entry` | `provides` 含 `player` 时必需。`web.scopes` 当前只支持 `["player"]` |
| `permissions.network` | 允许访问的主机列表，见第 5 节。省略 = 不能联网 |
| `permissions.library` | `true` 时可以使用 `cs.library`（只读查询与请求刷新） |
| `resolver` | `provides` 含 `resolver` 时必需，三个子字段至少一个 |
| `tasks[].schedule` | 最多 20 个定时任务。`{ "every": "30m" \| "6h" \| "1d" }`（范围 `15m`–`30d`），或 `{ "daily": "03:40" }`，或 `{ "weekly": "sun 03:40" }` |
| `events` | 第 8.8 节的事件名 |

清单中未定义的字段被忽略。

## 5. 权限

插件的服务端代码**没有**以下能力，也没有任何接口可以获得：读写文件系统、启动进程、读取环境变量、监听端口、访问数据库、访问其他插件的数据、读取用户的密码或会话。

可声明的权限：

### 5.1 `network`

`cs.http.fetch` 只能访问清单里列出的主机：

| 写法 | 含义 |
|---|---|
| `api.example.com` | 该主机（任意端口，`http` 与 `https`） |
| `*.example.com` | 任意一级或多级子域名（不含 `example.com` 本身） |
| `config:<配置项 key>` | 管理员在该配置项里填写的地址所对应的主机（该配置项必须为 `type: "text"`）。用于"服务器地址由使用者填写"的场景，如自建的网盘服务 |
| `*` | 任意公网主机。安装时会被特别标出，仅在确有必要时使用 |

限制：

- 只允许 `http` 与 `https`。
- **内网地址默认不可访问**：解析结果为回环、私有网段、链路本地地址的请求一律拒绝（包括重定向之后的目标）。唯一的例外是 `config:<key>` —— 管理员亲手填写的地址可以是内网地址。
- 每次重定向都重新检查上述规则。

后台在安装确认与插件详情里列出"此插件可以访问：…"。

### 5.2 `library`

允许调用 `cs.library` 查询片库条目的基本信息（不含文件路径、不含任何用户数据），以及请求重新获取某个条目的资料。

### 5.3 存储

每个插件自动拥有独立的键值存储（`cs.storage`、`cs.cache`），无需声明。配额：总量 10 MB，单个值 256 KB。

## 6. 服务端运行环境

### 6.1 语言与模块

- 运行在主程序内嵌的 JavaScript 引擎中（goja）。**不是 Node.js，也不是浏览器**：没有 `require` 加载其他模块，没有 `fetch`、`setTimeout`、`process`、`Buffer`、`XMLHttpRequest`、DOM。
- 语法基线为 **ES2017**（`let` / `const`、箭头函数、类、模板字符串、解构、展开、`Promise`、`async` / `await`、`Map` / `Set`、`Symbol`、生成器）。更新的语法请用打包工具转换到 ES2017。可用 `cinesail plugin validate` 检查。
- 入口是**一个文件**，采用 CommonJS 写法导出。有多个源文件或第三方库时，用打包工具（如 esbuild：`--bundle --format=cjs --target=es2017 --platform=neutral`）合成一个文件。

```js
// main.js
module.exports = {
  metadata: { lookup(req) { /* … */ } },
  artwork:  { lookup(req) { /* … */ } },
  resolver: { resolve(req) { /* … */ } },
  subtitles: { search(req) { /* … */ }, download(candidate) { /* … */ } },
  analyzer: { identify(req) { /* … */ } },
  tasks:  { refresh(ctx) { /* … */ } },
  events: { 'item.added'(event) { /* … */ } },
  rpc:    { skipMarkers(params, caller) { /* … */ } },
  validateConfig(config) { /* … */ }
}
```

全局对象 `cs` 是宿主接口（第 7 节）。另有 `console.debug` / `log` / `info` / `warn` / `error`，等同于 `cs.log`。

### 6.2 同步模型

**宿主接口全部是同步调用**：`cs.http.fetch()` 直接返回响应，不需要 `await`。这让插件代码保持直白，也不需要事件循环。

扩展点函数可以是普通函数，也可以是 `async` 函数（返回 `Promise`）；宿主会等待其结果。在同步模型下两者行为一致，`async` 写法只是为了方便复用已有的异步风格代码。

没有定时器。需要等待时用 `cs.util.sleep(毫秒)`。

### 6.3 实例与状态

- 宿主为每个插件维护一小组互相独立的运行实例（最多 4 个），并发的调用分配给不同实例；实例可能在任意两次调用之间被销毁重建。
- 因此：**不要用全局变量保存需要长期保留的状态**。全局变量只适合作为可丢弃的缓存。需要保留的数据用 `cs.storage`，需要带有效期的数据用 `cs.cache`。
- 模块顶层代码在每个实例创建时执行一次，应当只做定义，不做联网等耗时操作。

### 6.4 限制

| 项目 | 限制 |
|---|---|
| 单次调用时限 | `analyzer` 2 秒；`resolver` 15 秒；`metadata`、`artwork`、`subtitles` 20 秒；`events`、`rpc` 10 秒；`validateConfig` 15 秒；`task` 10 分钟。超时即中断，记为一次失败 |
| 调用栈深度 | 2000 层 |
| 每个插件的并发调用 | 4（超出时排队，排队超过时限的一半即放弃） |
| 单次调用内的网络请求 | 最多 32 个（`task` 不限个数） |
| 单个网络响应 | 10 MB |
| 传入传出的数据 | 单次调用的参数与返回值各不超过 4 MB |

引擎本身没有严格的内存上限。宿主通过以上限制控制单次调用可产生的数据量；持续占用异常的插件会因超时被中断并最终被自动停用。

## 7. 宿主接口（`cs`）

所有函数在出错时抛出 `Error`，带有 `code` 属性（见第 13 节）。

### 7.1 基本信息

```ts
cs.apiVersion: number                       // 当前会话使用的接口版本
cs.app: { version: string }                 // CineSail 版本
cs.plugin: { id: string; version: string }
cs.host.has(feature: string): boolean       // 能力探测，见 3.2
cs.locale: string                           // 站点默认语言，如 "zh-CN"；联网取资料时的首选语言
```

### 7.2 日志

```ts
cs.log.debug(...args): void
cs.log.info(...args): void
cs.log.warn(...args): void
cs.log.error(...args): void
```

写入主程序日志，自动带上插件标识。不要输出密钥等敏感信息。宿主过滤日志与诊断文字中的已配置机密值和含 `://` 的媒体/网络地址（包括插件自定义协议）；插件仍须自行保证不返回或编码输出凭据。每个插件每分钟最多 120 条，超出的被丢弃。

### 7.3 配置

```ts
cs.config.get(key: string): string | number | boolean | undefined
cs.config.all(): Record<string, string | number | boolean>
```

返回管理员在设置面板里保存的值；未填写的项返回清单里的 `default`，没有默认值则为 `undefined`。

### 7.4 网络

```ts
cs.http.fetch(url: string, options?: {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE' | 'HEAD'    // 默认 GET
  headers?: Record<string, string>
  query?: Record<string, string | number | boolean>      // 追加到地址的查询参数
  body?: string | object                                 // 对象会被序列化为 JSON 并自动设置 Content-Type
  form?: Record<string, string>                          // application/x-www-form-urlencoded；与 body 二选一
  responseType?: 'text' | 'json' | 'base64'              // 默认 text
  timeoutMs?: number                                     // 默认 15000，最大 30000
  redirect?: 'follow' | 'manual'                         // 默认 follow（最多 5 次）
}): {
  status: number
  ok: boolean                                            // 200–299
  url: string                                            // 重定向后的最终地址
  headers: Record<string, string>                        // 键为小写
  body: string | any                                     // 取决于 responseType；json 解析失败时抛出错误
}
```

- 非 2xx 状态**不抛出错误**，由插件根据 `status` 判断。连接失败、超时、主机未被允许、响应过大时抛出错误。
- 默认 `User-Agent` 为 `CineSail/<版本> (<插件标识>)`，可在 `headers` 里覆盖。
- 自动处理 gzip；不保存 Cookie（需要时自行在 `headers` 里传递）。

### 7.5 存储

```ts
cs.storage.get(key: string): any | undefined            // 永久保存，卸载插件时删除
cs.storage.set(key: string, value: any): void           // 值必须可序列化为 JSON
cs.storage.delete(key: string): void
cs.storage.keys(prefix?: string): string[]

cs.cache.get(key: string): any | undefined              // 带有效期，过期后自动消失
cs.cache.set(key: string, value: any, ttlSeconds: number): void
cs.cache.delete(key: string): void
```

键长度不超过 128 个字符；`cs.cache.set` 的 `ttlSeconds` 须大于 0 且不超过 10 年（`315360000` 秒）。超出配额时 `set` 抛出错误（`cs.cache` 会先自动清掉最早过期的数据再判断）。

典型用法：把登录令牌放在 `cs.storage`；把接口查询结果放在 `cs.cache`，避免每次扫描都重复请求。

管理员对一个分类执行"重新读取全部信息"时，宿主会清空这个分类选用、且正在运行的刮削插件（提供 `analyzer`、`metadata` 或 `artwork` 的插件）的**全部** `cs.cache`——否则重新刮削拿到的还是缓存里的旧答案。所以 `cs.cache` 里只放丢了可以重新取的内容；不能丢的状态（登录令牌、被限流后的冷却时间、自己维护的对照表）放在 `cs.storage`，需要有效期时自己存一个到期时间。

### 7.6 工具

```ts
cs.util.hash(algorithm: 'md5' | 'sha1' | 'sha256' | 'sha512', data: string, encoding?: 'hex' | 'base64'): string
cs.util.hmac(algorithm: 'sha1' | 'sha256' | 'sha512', key: string, data: string, encoding?: 'hex' | 'base64'): string
cs.util.base64Encode(text: string): string
cs.util.base64Decode(data: string): string
cs.util.randomHex(bytes: number): string                // 密码学安全的随机数（1–1024 字节）
cs.util.uuid(): string
cs.util.now(): number                                   // Unix 毫秒
cs.util.sleep(ms: number): void                         // 计入调用时限
cs.util.parseXml(text: string): object                  // 把 XML 转为简单对象：{ tag, attrs, children, text }
```

其他算法（AES、RSA 等）请把相应的纯 JavaScript 库打包进 `main.js`。

### 7.7 文案

```ts
cs.i18n.t(key: string, params?: Record<string, string | number>, locale?: string): string
```

从插件包的 `locales/<语言>.json` 取文案（扁平的 `"键": "文字"`，`{name}` 形式的占位符）。按精确语言、主语言、`en` 的顺序查找，均未命中时返回键名。例如 `zh-TW` 依次查找 `zh-TW`、`zh`、`en`。用于返回给界面的提示文字（如配置校验结果）。

### 7.8 片库（需要 `library` 权限）

```ts
cs.library.getItem(id: number): LibraryItem | null
cs.library.listItems(query: {
  libraryId?: number
  type?: 'movie' | 'series' | 'episode' | 'video'
  missing?: 'poster' | 'backdrop' | 'overview' | 'externalIds'    // 只列出缺少该项的条目
  offset?: number
  limit?: number                                                    // 最大 200
}): { items: LibraryItem[]; total: number }
cs.library.refresh(itemId: number): void       // 请求宿主对该条目重新执行一次"元数据 + 海报"流程（排队执行）

interface LibraryItem {
  id: number
  type: 'movie' | 'series' | 'season' | 'episode' | 'video'
  libraryId: number
  title: string
  originalTitle?: string
  year?: number
  externalIds: Record<string, string>
  seriesId?: number
  seasonNumber?: number
  episodeNumber?: number
  hasPoster: boolean
  hasBackdrop: boolean
  hasOverview: boolean
}
```

不提供文件路径与任何用户数据。

## 8. 扩展点

通用约定：

- 每个扩展点函数接收一个请求对象，返回结果；"我处理不了"时返回 `null`，宿主会去问下一个插件。
- 抛出错误 = 本次调用失败，宿主记录并继续主流程。
- 语言代码使用 BCP 47（如 `zh-CN`、`zh-TW`、`zh-Hans`、`zh-Hant`、`en`）。日期为 `YYYY-MM-DD`。评分为 0–10 的数字。

### 8.1 媒体识别 `analyzer`

```ts
analyzer.identify(req: {
  libraryKind: 'movie' | 'series'
  fileName: string                 // 不含路径，含扩展名
  folderName: string               // 所在文件夹的名字
  parentFolderName?: string        // 上一级文件夹的名字
  guess: {                         // 内置规则的识别结果
    title: string; year?: number
    season?: number; episode?: number; episodeEnd?: number
    versionLabel?: string
  }
}): null | {
  title?: string; year?: number
  season?: number; episode?: number; episodeEnd?: number
  versionLabel?: string
  externalIds?: Record<string, string>
}
```

- 调用时机：扫描时，每个**新出现或发生变化**的视频文件，在内置文件名规则之后、归组之前调用一次。普通视频分类不调用。只询问这个分类选用的识别插件（第 12 节）；分类换了选用的识别插件或它们的先后、或管理员"重新读取全部信息"之后，没有变化的文件也会重新询问。
- 返回的字段覆盖 `guess` 中的对应字段；未返回的字段保持不变。**NFO 的内容始终优先于插件的结果。**
- 这个函数被调用得非常频繁（每个文件一次），必须很快：时限 2 秒，不应联网（需要联网对照的识别请放到 `metadata`）。

### 8.2 元数据 `metadata`

```ts
metadata.lookup(req: MetadataRequest): null | Metadata

interface MetadataRequest {
  type: 'movie' | 'series' | 'season' | 'episode'
  title: string
  originalTitle?: string
  year?: number
  externalIds: Record<string, string>        // 已知的外部编号：imdb / tmdb / tvdb / 自定义
  language: string                           // 期望的资料语言
  series?: { title: string; year?: number; externalIds: Record<string, string> }   // 季与分集：所属剧集
  seasonNumber?: number
  episodeNumber?: number
  fileName?: string                          // 电影与分集：主文件名，便于辅助判断
}

interface Metadata {
  title?: string
  originalTitle?: string
  sortTitle?: string
  year?: number
  premiered?: string
  overview?: string
  tagline?: string
  rating?: number
  contentRating?: string
  runtimeMinutes?: number
  genres?: string[]
  studios?: string[]
  countries?: string[]
  collection?: string
  status?: 'continuing' | 'ended'
  externalIds?: Record<string, string>
  people?: { name: string; kind: 'actor' | 'director' | 'writer'; role?: string; order?: number; image?: string }[]
  images?: { poster?: string; backdrop?: string; thumb?: string; logo?: string }     // 图片地址，可顺带提供
}
```

- 调用时机：扫描结束后在后台进行，对**缺少简介（`overview`）**的条目调用；管理员"重新读取全部信息"（完全重新扫描）时，宿主先清掉此前刮削的资料、图片与询问记录，再对全部条目重新调用；插件调用 `cs.library.refresh` 时。只调用这个分类选用的插件（第 12 节）。普通视频分类不调用。
- 调用顺序：先剧集，再季，再分集，使 `series.externalIds` 可用。
- 合并规则：**只填补空缺**。已由 NFO 或排在前面的插件提供的字段不会被覆盖；`externalIds` 按键合并。宿主会对列表字段做上限截断：`genres` / `studios` / `countries` / `externalIds` 各最多 20 项，`people` 最多 60 人（头像下载前 30 人）；`rating` 为 `0` 视为未提供；`images.logo` 当前保留暂不使用。
- 没有找到匹配时返回 `null`。宿主会记住这次"没找到"，7 天内不再为同一条目询问同一插件（完全重新扫描除外）。
- `people[].image` 与 `images` 里的地址由宿主下载保存，其主机必须在 `permissions.network` 之内。
- 宿主对同一插件的 `metadata.lookup` 串行执行并自动限速（默认每秒最多 4 次），插件不必自己做节流；收到 `429` 时可以 `cs.util.sleep` 后重试一次。

### 8.3 海报 `artwork`

```ts
artwork.lookup(req: MetadataRequest & { need: ('poster' | 'backdrop' | 'thumb' | 'logo')[] }): null | {
  poster?: Image[]; backdrop?: Image[]; thumb?: Image[]; logo?: Image[]
}
interface Image { url: string; language?: string; width?: number; height?: number; score?: number }
```

- 调用时机：元数据步骤之后，对仍然缺少图片（`poster` / `backdrop` / `thumb`；`logo` 当前保留暂不请求）的条目调用；`need` 列出缺少的种类。
- 每个种类按返回顺序最多尝试前 5 个候选地址，取第一张能成功下载的（应把最合适的放在最前）。图片保存到数据目录的 `metadata/items/<条目 id>/`，**不写入媒体文件夹**。管理员"重新读取全部信息"时，此前下载的这些图片会被删除，再重新获取。
- 本地已有的图片永远优先，不会被插件图片替换。
- 单张图片上限 15 MB；地址的主机必须在 `permissions.network` 之内。

### 8.4 播放解析 `resolver`

```ts
resolver.resolve(req: {
  url: string                       // .strm 里的原始内容
  userAgent: string                 // 发起播放的浏览器的 User-Agent
  proxied: boolean                  // 本次播放是否会经由服务器（代理或转码）；false 表示浏览器将直接连接
}): null | {
  url: string                       // 可直接播放的地址：http(s)，或 rtmp / rtsp 等直播地址
  type?: 'file' | 'hls' | 'live'    // 默认按地址判断
  headers?: Record<string, string>  // 访问该地址必须附带的请求头
  expiresInSec?: number             // 有效期，默认 300，最大 86400
  container?: string                // 已知时提供，帮助宿主省去探测：mp4 / mkv / …
  durationMs?: number
  sizeBytes?: number
}
```

- **认领**：只有 `.strm` 的内容匹配清单 `resolver` 字段（协议、主机或正则任一命中）时才会调用。这一步由宿主完成，不执行插件代码。
- 调用时机：开始播放时；缓存的结果过期时；访问解析出的地址得到 `401`、`403`、`404`、`410` 时（重新解析一次）。
- 返回了 `headers` 的地址只能由服务器去访问（代理或经 FFmpeg），浏览器无法直连；此时若该用户没有代理权限，播放会报"需要经由服务器转发"。`headers` 最多 20 项（键长 ≤ 64、值长 ≤ 4096），且禁止覆盖 `host`、`content-length`、`transfer-encoding`、`connection`、`range`、`if-range`、`accept-encoding`。
- 许多直链与请求者的 IP 或 User-Agent 绑定：`proxied` 为 `false` 时浏览器将自己去连接，请用 `req.userAgent` 申请地址；确实只能由服务器访问时，返回 `headers`（哪怕只有 `User-Agent`）以强制经由服务器。
- 返回 `null` 表示不认识这个地址，宿主继续询问下一个认领的插件；抛出错误同样会继续询问，全部失败后播放报 `resolver_failed`。
- 解析出的地址被视为"服务端已知的地址"，可以被代理转发；它不受 `permissions.network` 约束（那只约束插件自己发出的请求）。

### 8.5 字幕 `subtitles`

```ts
subtitles.search(req: {
  type: 'movie' | 'episode'
  title: string; originalTitle?: string; year?: number
  seriesTitle?: string; seasonNumber?: number; episodeNumber?: number
  externalIds: Record<string, string>
  languages: string[]               // 按优先顺序，如 ["zh-Hans", "en"]
  file: { name: string; sizeBytes?: number; durationMs?: number }
}): SubtitleCandidate[]

interface SubtitleCandidate {
  id: string                        // 插件自定的标识，下载时原样传回
  language: string
  title: string                     // 显示在列表里的名称
  format: 'srt' | 'ass' | 'ssa' | 'vtt'
  score?: number                    // 0–100，匹配程度
  hearingImpaired?: boolean
  forced?: boolean
  data?: any                        // 插件自用的附加数据（≤ 4 KB），下载时原样传回
}

subtitles.download(candidate: SubtitleCandidate): { content: string; format?: string } | { url: string }
```

- 调用时机：已登录用户在播放器设置面板里选择"在线搜索字幕"时调用 `search`（每个用户每分钟限速 20 次；单插件最多取 100 条、合并后最多保留 200 条、候选缓存 30 分钟）；用户选中某一条时调用 `download`。访客不能使用。`hearingImpaired` 与 `forced` 字段当前保留，暂不展示或写入数据库。
- 下载的字幕保存到数据目录的 `metadata/subtitles/<文件 id>/`，登记为该视频的外挂字幕（来源标注为插件），之后所有用户都可以选择它。单个字幕上限 10 MB。
- `download` 返回 `{ url }` 时由宿主去下载，主机必须在 `permissions.network` 之内。内容可以是压缩包以外的纯文本字幕；压缩包需要插件自己处理。

### 8.6 定时任务 `task`

```ts
tasks[taskId](ctx: {
  trigger: 'schedule' | 'manual'
  lastRunAt?: number               // 上次成功执行的时间（Unix 秒）
  shouldStop(): boolean            // 宿主要求尽快结束时返回 true（网站正在关闭、插件被停用）
}): void | { message?: string }
```

- 按清单 `tasks[].schedule` 执行；管理员也可以在插件面板里"立即执行"。
- 时限 10 分钟。长时间任务应分批处理，并在每批之间检查 `ctx.shouldStop()`；没做完的进度记在 `cs.storage`，下次继续。
- 返回的 `message` 显示在插件面板的任务状态里。
- 同一任务不会并发执行；网站启动时错过的任务在启动 5 分钟后补跑一次。

### 8.7 服务端方法 `rpc`

```ts
rpc[method](params: any, caller: { userId: number | null; role: 'admin' | 'user' | 'guest' }): any
```

供本插件的浏览器端代码通过 `ctx.rpc(method, params)` 调用。

- 调用者是任何能浏览网站的访问者（含访客，若访客观看已开启）。**不要在 `rpc` 里返回机密配置，也不要无条件信任 `params`。**
- 方法名匹配 `^[a-zA-Z][a-zA-Z0-9_]{0,63}$`。参数与返回值须可序列化为 JSON。
- 宿主对每个访问者的调用限速（每分钟 120 次）。

### 8.8 事件 `events`

```ts
events[eventName](event: object): void
```

| 事件 | 数据 |
|---|---|
| `item.added` | `{ itemId, type, libraryId, title, year? }` —— 新条目入库（电影、剧集、分集、普通视频） |
| `item.removed` | `{ itemId, type, libraryId, title }` |
| `scan.completed` | `{ libraryId, added, updated, removed, durationMs }` |
| `playback.started` | `{ itemId, type, title, userId, mode, remote }` —— `userId` 对访客为 `null` |
| `playback.stopped` | `{ itemId, type, title, userId, positionMs, durationMs, played }` |

- 事件是通知，不是拦截：处理函数的返回值被忽略，无法阻止或修改主流程。
- 异步投递，按发生顺序，每个事件最多投递一次，不保证送达（队列超过 1000 个时丢弃最早的；网站重启时未投递的事件丢失）。
- 必须在清单的 `events` 里声明才会收到。

## 9. 浏览器端接口

提供 `player` 扩展点的插件带有浏览器端代码。它在访问者的浏览器里、与网站页面相同的环境中运行。

### 9.1 加载

- 入口是一个标准的 **ES 模块**（`web/index.js`），导出 `activate` 函数。可以用相对路径 `import` 同目录下的其他模块，或用 `new URL('./x.png', import.meta.url)` 引用静态文件。
- 插件的 `web/` 目录通过 `/plugins/<id>/web/…` 提供，地址带版本参数并长期缓存。
- 加载时机：访问者第一次打开播放器时，与播放器代码一起加载。前台其他页面与管理后台**不加载**插件代码。
- 加载或 `activate` 失败只影响该插件，播放器照常工作。
- 站点的内容安全策略只允许执行本站脚本：不能从外部地址加载脚本，不能使用 `eval`。向第三方地址发起 `fetch` 是允许的（受对方跨域设置约束）。

```js
// web/index.js
export function activate(ctx) {
  ctx.player.onCreate((player) => {
    player.addControl({
      name: 'skip-intro',
      position: 'right',
      label: ctx.t('skipIntro'),
      onClick: () => { player.currentTime += 85 }
    })
  })
}
```

### 9.2 `ctx`

```ts
interface PluginContext {
  apiVersion: number
  plugin: { id: string; version: string }
  has(feature: string): boolean                    // 能力探测
  config: Record<string, string | number | boolean>   // 只包含清单里标记为 public 的配置项
  locale: string                                   // 当前界面语言
  theme: 'dark' | 'light'                          // 当前外观（播放器内部始终为深色）
  t(key: string, params?: Record<string, string | number>): string   // 取插件 locales 里的文案
  rpc(method: string, params?: any): Promise<any>  // 调用本插件的服务端方法（8.7）
  storage: {                                       // 保存在访问者浏览器本地，按插件隔离
    get(key: string): any
    set(key: string, value: any): void
    remove(key: string): void
  }
  on(event: 'localechange' | 'themechange', handler: (value: string) => void): () => void
  player: { onCreate(handler: (player: PlayerHandle) => void | (() => void)): void }
}
```

`onCreate` 的处理函数在每次创建播放器（开始播放一个视频）时被调用；它可以返回一个清理函数，在该播放器销毁时执行。

### 9.3 `PlayerHandle`

```ts
interface PlayerHandle {
  info: {
    itemId: number
    type: 'movie' | 'episode' | 'video'
    title: string
    seriesTitle?: string; seasonNumber?: number; episodeNumber?: number
    durationMs?: number
    mode: 'direct' | 'remux' | 'audio' | 'video'
    live: boolean
    externalIds: Record<string, string>
  }
  video: HTMLVideoElement
  currentTime: number                              // 秒，可读可写（写入即跳转）
  readonly duration: number
  readonly paused: boolean
  play(): void
  pause(): void

  addControl(options: {                            // 控制栏按钮
    name: string
    position: 'left' | 'right'
    label: string                                  // 提示文字，也是无障碍名称
    icon?: string                                  // SVG 字符串，24×24，使用 currentColor
    text?: string                                  // 没有图标时显示的短文字
    onClick(): void
  }): Disposable
  addSetting(options: {                            // 设置面板里的一项
    name: string
    label: string
    type: 'switch' | 'select'
    value: boolean | string
    options?: { value: string; label: string }[]
    onChange(value: boolean | string): void
  }): Disposable
  addLayer(options: {                              // 画面上的浮层
    name: string
    element: HTMLElement
    interactive?: boolean                          // 默认 false：不拦截点击
  }): Disposable
  notice(text: string): void                       // 播放器内的短提示
  on(event: 'play' | 'pause' | 'seeking' | 'seeked' | 'timeupdate' | 'ended'
          | 'ratechange' | 'fullscreen' | 'controls' | 'destroy',
     handler: (value?: any) => void): Disposable
}
interface Disposable { dispose(): void }
```

- 上面列出的成员是**稳定接口**，受第 3 节的版本规则保护。`on` 监听中仅 `fullscreen` 与 `controls` 会传入布尔状态值，其余事件的 `value` 为 `undefined`。
- `controls` 反映控制栏的实际显隐。打开侧边或底部抽屉会收起控制栏，桌面和平板的悬浮设置菜单会保留控制栏。仅在显隐状态变化时通知插件。
- 播放器换源时复用 `video`。切换音轨、画质或版本时，原有控件与监听继续有效。换集或离开时，宿主执行清理并触发一次 `destroy`。插件自行挂到 `video` 或其他 DOM 节点的监听，应在清理函数中解除。
- 旧版曾提供一个明确排除在第 3 节版本保护之外的内核实例出口。该出口已移除。依赖它的插件请改用 `video`、`on` 和上述界面注册方法。内核私有字段与网站内部 DOM 结构不属于稳定接口。
- `addControl` 的按钮优先在底栏显示。空间不足时，后注册的操作会依次收进“更多操作”，使用 `label` 作为完整名称。建议为底栏提供图标或简明的 `text`。展开菜单和调整窗口大小不会重新注册插件，选择操作仍调用原有 `onClick`。
- 插件添加的所有界面元素在播放器销毁时由宿主自动移除。

### 9.4 界面规范

插件添加的界面必须与网站保持一致：

- 颜色、圆角、间距、动效一律使用网站的 CSS 变量（`var(--accent)`、`var(--r-m)`、`var(--t-fast)` 等，见[主题变量表](../web/src/styles/tokens.css)），不写死数值。
- 样式类名加上插件标识前缀，避免冲突；不修改网站已有元素的样式。
- 所有可见文字通过 `ctx.t` 提供中英文。
- 支持键盘操作与触屏；按钮的可点击区域不小于 40×40。
- 不弹出系统对话框（`alert` / `confirm`），用 `player.notice` 或自己的浮层。

## 10. 配置面板

清单里的 `config` 数组描述插件的设置项，后台据此**自动生成**设置表单；插件不需要也不能提供自己的后台页面。

```jsonc
"config": [
  { "key": "apiKey", "type": "password", "required": true,
    "label": { "zh-CN": "API 密钥", "en": "API key" },
    "hint":  { "zh-CN": "在 TMDB 账户设置中申请。", "en": "Create one in your TMDB account settings." } },
  { "key": "language", "type": "select", "default": "auto",
    "label": { "zh-CN": "资料语言", "en": "Metadata language" },
    "options": [
      { "value": "auto",  "label": { "zh-CN": "跟随站点语言", "en": "Follow site language" } },
      { "value": "zh-CN", "label": "简体中文" },
      { "value": "en-US", "label": "English" }
    ] },
  { "key": "adult", "type": "switch", "default": false,
    "label": { "zh-CN": "包含成人内容", "en": "Include adult content" } },
  { "key": "skipSeconds", "type": "number", "default": 85, "min": 10, "max": 300, "step": 5, "public": true,
    "label": { "zh-CN": "跳过时长（秒）", "en": "Skip length (seconds)" } }
]
```

| 属性 | 说明 |
|---|---|
| `key` | 必需。`^[a-zA-Z][a-zA-Z0-9_]{0,47}$`，同一插件内唯一 |
| `type` | 必需。`text`（单行）、`password`（单行，机密）、`number`、`switch`、`select`、`textarea`（多行） |
| `label` | 必需。显示名称 |
| `hint` | 说明文字，显示在输入框下方 |
| `placeholder` | 占位提示（`text` / `password` / `number` / `textarea`） |
| `default` | 默认值 |
| `required` | 是否必填。存在未填写的必填项时，插件状态为"需要配置"，不会被调用 |
| `options` | `select` 的选项：`{ value, label }` |
| `min` / `max` / `step` | `number` 的范围与步长 |
| `maxLength` | 文本长度上限（默认 `text` 500，`textarea` 5000，上限 20000） |
| `public` | `true` 时该项的值会提供给浏览器端（`ctx.config`）。**机密项不能标记为 public** |
| `group` | 分组标题；连续的同组项显示在同一张卡片里 |

规则：

- `password` 类型的值是机密：保存后不再回显（界面显示为"已设置"，留空表示不修改，另有"清除已保存的值"）；不出现在日志里；不提供给浏览器端。
- 保存之前宿主先按清单检查一遍（必填、类型、范围、长度），通过后才调用插件的 `validateConfig`。配置保存或插件升级之后，宿主会就元数据与海报重新询问这个插件（此前"没找到"的答案不再作数）。
- 配置面板最多 40 项。
- **配置校验**：插件导出了 `validateConfig` 时，面板上出现"测试"按钮，并且每次保存前自动调用一次：

  ```ts
  validateConfig(config: Record<string, any>): { ok: boolean; message?: string; fields?: Record<string, string> }
  ```

  `ok` 为 `false` 时不保存，`message` 显示在面板上，`fields` 里的文字显示在对应的输入框下。适合用来验证密钥是否有效、服务器是否连得上。

## 11. 生命周期与状态

```
上传 → 校验 → 安装（默认停用）→ 启用 → 运行中
                                  ├→ 需要配置（必填项未填）
                                  ├→ 不兼容（接口版本不受支持）
                                  └→ 运行异常（加载失败，或连续出错被自动停用）
```

| 状态 | 标识 | 含义 | 是否被调用 |
|---|---|---|---|
| 运行中 | `running` | 已启用且工作正常 | 是 |
| 已停用 | `disabled` | 管理员关闭 | 否 |
| 需要配置 | `needs_setup` | 已启用，但有必填的配置项未填写 | 否 |
| 不兼容 | `incompatible` | 接口版本或最低程序版本不满足 | 否 |
| 运行异常 | `error` | 启用时加载失败，或运行中连续出错被自动停用 | 否 |

- **安装**：通过校验后解压，写入数据库，状态为"已停用"。安装本身不执行任何插件代码。
- **启用**：创建一个运行实例并加载 `main.js`，检查导出的内容与 `provides`、`tasks`、`events` 的声明一致。失败 → "运行异常"，并显示原因。
- **停用**：立即停止调用，销毁运行实例，取消定时任务；配置与存储数据保留。已经写入片库的资料、图片与字幕同样保留。
- **卸载**：删除插件文件、配置与全部存储数据。由该插件取得并已写入片库的资料与图片、已下载的字幕**保留**（它们已经是片库的一部分）。
- **自动停用**：10 分钟内连续失败 20 次（中间没有任何一次成功）→ 状态变为"运行异常"，记录一条错误活动。管理员处理后可手动重新启用。调用方中途取消的调用（比如这个分类的刮削被叫停、程序正在退出）不算失败。
- 没有安装、启用、停用、卸载的回调函数。需要初始化的数据，在第一次被调用时按需准备。
- 启用、停用、修改配置都**立即生效**，不需要重启网站。浏览器端模块地址按插件版本号缓存，因此同一标签页未刷新时修改仅影响 `public` 配置的内容需刷新页面后重新拉取。

## 12. 多个插件之间

同一扩展点可以有多个插件。管理员在后台拖动排序，顺序即优先级。

提供 `analyzer`、`metadata` 或 `artwork` 的插件（下称刮削插件）另外可以**按分类选用**：管理员在每个电影 / 剧集分类里决定用哪几个刮削插件并排先后，这个分类的这三步只问选中的、按分类自己的顺序；没有单独设置过的分类使用全部运行中的刮削插件，按"插件"页的顺序。插件不需要、也无法得知自己被哪些分类选用——没选用它的分类不会来问它。

| 扩展点 | 规则 |
|---|---|
| `analyzer` | 按顺序询问，采用第一个非 `null` 的结果 |
| `metadata` | 按顺序询问所有选中的元数据插件，后者只填补前者留下的空缺；前面的插件得到的 `externalIds` 会传给后面的插件 |
| `artwork` | 按顺序询问，直到 `need` 里的每一种图片都已取得 |
| `resolver` | 在认领该地址的插件中按顺序询问，采用第一个成功的结果 |
| `subtitles` | 全部询问，结果合并；按语言优先级、再按 `score` 排序 |
| `player` | 全部加载，按顺序执行 `activate`；控制栏按钮按顺序排列 |
| `task`、`events`、`rpc` | 各自独立，互不影响 |

插件之间不能直接互相调用，也不能读取彼此的配置与存储。

## 13. 错误处理

- 扩展点函数里未被捕获的异常 = 本次调用失败。宿主记录错误（带插件标识与扩展点），计入连续失败次数，然后继续主流程。例外：调用方中途取消了这次调用（刮削被叫停、程序退出）时，随之失败的联网请求不记成插件的错误，也不计入连续失败次数。
- 希望向管理员说明原因时，抛出带说明的错误：`throw new Error('API key rejected by server')`。最近一次的错误说明显示在插件卡片上。
- "没有结果"不是错误：返回 `null` 或空数组。
- 宿主接口抛出的错误带有 `code`：

| `code` | 含义 |
|---|---|
| `E_PERMISSION` | 没有相应权限（如访问了未声明的主机、未声明 `library`） |
| `E_NETWORK` | 连接失败、DNS 失败、TLS 错误 |
| `E_TIMEOUT` | 请求超时，或本次调用的总时限已到 |
| `E_TOO_LARGE` | 响应、存储值或传输数据超过上限 |
| `E_QUOTA` | 存储配额已满，或请求次数超过上限 |
| `E_INVALID` | 参数不合法 |
| `E_PARSE` | 响应无法按要求解析（如 JSON 解析失败） |

- 调用总时限到达时，正在执行的代码被强制中断，无法被 `try…catch` 拦截。

## 14. 安全

宿主的保证：

1. 服务端代码无法接触文件系统、进程、环境变量、数据库，以及其他插件。
2. 网络访问仅限已声明的主机；内网地址默认不可达；重定向同样受检。
3. 插件拿不到任何用户的密码、会话，也拿不到媒体文件的本地路径。
4. 机密配置不会被发送到浏览器，也不会写入日志。
5. 每次调用都有时限与数据量上限；失控的插件会被自动停用。
6. 解析出的播放地址只在该次播放会话内使用；浏览器无法借此让服务器去访问任意地址。

插件开发者的责任：

1. `rpc` 方法面向所有访问者开放：校验参数，不返回机密，不替访问者执行高代价的操作而不设限。
2. 不要把密钥写死在代码里；通过 `password` 类型的配置项由管理员填写。
3. 浏览器端代码不得收集或向第三方发送访问者的信息，除非这是插件声明的功能并在说明里写明。
4. 遵守所接入的第三方服务的使用条款与频率限制。

管理员须知（显示在上传区的说明里）：只安装来源可信的插件。

## 15. 开发与调试

### 15.1 目录模式

不必每次打包上传。启动时指定一个开发目录，其中每个子文件夹都是一个未打包的插件：

```bash
CINESAIL_PLUGIN_DEV=/path/to/my-plugins cinesail serve
```

- 目录里的插件直接出现在后台，带有"开发中"标记；文件变化后自动重新加载（服务端实例重建，浏览器端在下次打开播放器时取到新文件）。
- 开发目录里的插件日志以 `debug` 级别完整输出，异常带有 JavaScript 的调用栈。
- 仅用于开发。正式环境不要设置这个变量。

### 15.2 校验与打包

```bash
cinesail plugin validate ./my-plugin        # 校验目录或压缩包：清单、文件、语法、声明与导出是否一致
cd my-plugin && zip -r ../my-plugin.csplugin .
# 没有 zip 命令时，在 CineSail 的源码目录里可以用：go run ./tools/packplugin --out my-plugin.csplugin ./my-plugin
```

### 15.3 类型定义与示例

仓库里提供：

| 位置 | 内容 |
|---|---|
| `plugins/types/cinesail-plugin.d.ts` | 本文全部接口的 TypeScript 类型定义（服务端的 `cs` 与浏览器端的 `ctx`） |
| `plugins/examples/metadata-sidecar/` | 元数据 + 海报示例：从自带的数据文件返回资料，不联网，可用于测试 |
| `plugins/examples/resolver-demo/` | 播放解析示例：把 `demo://<路径>` 解析为配置里填写的服务器地址下的文件，演示 `config:` 网络权限、缓存与请求头 |
| `plugins/examples/player-skip/` | 播放器示例：添加"快进 N 秒"按钮与一个设置项，演示公开配置、文案与 `rpc` |

三个示例插件的清单和运行时文案均提供简体中文、繁体中文（台湾）和英文。资料示例还按 `req.language` 返回相应的影片介绍。示例插件同时是插件宿主的自动化测试素材，必须始终可用。

### 15.4 建议

- 联网取资料时，先用 `externalIds` 精确查询，再退回到"标题 + 年份"搜索；把结果放进 `cs.cache`。
- 标题匹配要保守：宁可返回 `null`，也不要返回一个不确定的结果——错误的资料比没有资料更糟。
- 任何第三方接口都可能变慢或失效：设置合理的 `timeoutMs`，失败时抛出带说明的错误。

## 16. 完整示例

### 16.1 播放解析插件

`plugin.json`

```json
{
  "id": "example.mydrive",
  "name": { "zh-CN": "MyDrive 直链解析", "en": "MyDrive Resolver" },
  "version": "1.0.0",
  "apiVersion": 1,
  "description": { "zh-CN": "把 mydrive:// 链接解析为可播放的直链。", "en": "Resolve mydrive:// links to playable URLs." },
  "author": "Example",
  "provides": ["resolver"],
  "permissions": { "network": ["config:server"] },
  "resolver": { "schemes": ["mydrive"] },
  "config": [
    { "key": "server", "type": "text", "required": true, "placeholder": "http://192.168.1.10:5244",
      "label": { "zh-CN": "服务器地址", "en": "Server URL" } },
    { "key": "token", "type": "password", "required": true,
      "label": { "zh-CN": "访问令牌", "en": "Access token" } }
  ]
}
```

`main.js`

```js
function api(path, body) {
  const res = cs.http.fetch(cs.config.get('server').replace(/\/+$/, '') + path, {
    method: 'POST',
    headers: { Authorization: cs.config.get('token') },
    body,
    responseType: 'json',
    timeoutMs: 10000
  })
  if (res.status === 401) throw new Error('Access token rejected by server')
  if (!res.ok) throw new Error('Server responded with ' + res.status)
  return res.body
}

module.exports = {
  resolver: {
    resolve(req) {
      // .strm 内容形如：mydrive:///电影/Inception (2010).mkv
      const path = decodeURIComponent(req.url.replace(/^mydrive:\/\//, ''))
      const key = 'link:' + cs.util.hash('sha1', path + '|' + (req.proxied ? '' : req.userAgent))

      const cached = cs.cache.get(key)
      if (cached) return cached

      const data = api('/api/fs/get', { path })
      if (!data || !data.raw_url) return null

      const result = { url: data.raw_url, type: 'file', expiresInSec: 600, sizeBytes: data.size }
      cs.cache.set(key, result, 540)
      return result
    }
  },

  validateConfig(config) {
    const res = cs.http.fetch(String(config.server).replace(/\/+$/, '') + '/api/me', {
      headers: { Authorization: config.token }, timeoutMs: 8000
    })
    if (res.status === 401) return { ok: false, fields: { token: cs.i18n.t('badToken') } }
    return res.ok ? { ok: true } : { ok: false, message: cs.i18n.t('unreachable', { status: res.status }) }
  }
}
```

### 16.2 元数据插件（节选）

```js
module.exports = {
  metadata: {
    lookup(req) {
      if (req.type !== 'movie') return null
      const lang = cs.config.get('language') === 'auto' ? req.language : cs.config.get('language')

      let id = req.externalIds.tmdb
      if (!id) {
        const found = get('/search/movie', { query: req.title, year: req.year, language: lang })
        const best = (found.results || []).find(r => sameTitle(r, req))   // 保守匹配
        if (!best) return null
        id = String(best.id)
      }

      const m = get('/movie/' + id, { language: lang, append_to_response: 'credits' })
      return {
        title: m.title,
        originalTitle: m.original_title,
        overview: m.overview || undefined,
        premiered: m.release_date || undefined,
        year: m.release_date ? Number(m.release_date.slice(0, 4)) : undefined,
        rating: m.vote_average || undefined,
        runtimeMinutes: m.runtime || undefined,
        genres: (m.genres || []).map(g => g.name),
        externalIds: { tmdb: id, imdb: m.imdb_id || undefined },
        people: (m.credits.cast || []).slice(0, 20).map((c, i) => ({
          name: c.name, kind: 'actor', role: c.character, order: i,
          image: c.profile_path ? 'https://image.tmdb.org/t/p/w185' + c.profile_path : undefined
        })),
        images: {
          poster: m.poster_path ? 'https://image.tmdb.org/t/p/w780' + m.poster_path : undefined,
          backdrop: m.backdrop_path ? 'https://image.tmdb.org/t/p/w1280' + m.backdrop_path : undefined
        }
      }
    }
  }
}

function get(path, query) {
  const key = 'q:' + cs.util.hash('sha1', path + JSON.stringify(query))
  const hit = cs.cache.get(key)
  if (hit) return hit
  const res = cs.http.fetch('https://api.themoviedb.org/3' + path, {
    query, headers: { Authorization: 'Bearer ' + cs.config.get('apiKey') }, responseType: 'json'
  })
  if (res.status === 401) throw new Error('API key rejected')
  if (!res.ok) throw new Error('TMDB responded with ' + res.status)
  cs.cache.set(key, res.body, 86400)
  return res.body
}
```

### 16.3 播放器插件

见 9.1 的示例；完整版本在 `plugins/examples/player-skip/`。

## 17. 预留方向

以下能力**不在接口版本 1 之内**，将来会以"新增能力"的方式加入（不提升接口版本，通过 `has()` 探测）：

- 主题：插件提供一套 CSS 变量取值，出现在外观选择里。
- 前台页面扩展：在详情页、首页添加模块。
- 元数据的手动匹配（管理员从候选结果中选择）。
- 用于"跳过片头片尾"的章节与标记数据接口。
- 通知推送（把站内事件发送到外部服务）的专用扩展点。

插件不应依赖本节的任何内容。

## 18. 变更记录

| 日期 | 接口版本 | 能力名 | 变化 |
|---|---|---|---|
| 2026-11 | 1 | — | 首次发布：扩展点 `analyzer`、`metadata`、`artwork`、`resolver`、`subtitles`、`task`、`player`；辅助能力 `events`、`rpc`、`validateConfig`；宿主接口 `cs.*`；浏览器端 `ctx` 与 `PlayerHandle` |
| 2026-11-28 | 1 | — | 实现时的补充说明，接口本身没有变化：停用后已写入片库的资料保留（第 11 节）；机密配置项可以清除、保存前宿主先按清单检查、配置变化后重新询问元数据与海报（第 10 节）；重复上传同一个插件需要管理员确认才替换；宿主对每个插件的元数据询问每秒最多 4 次；浏览器端插件只在播放页加载，控件、设置项、浮层的名称与本地存储按插件自动加前缀；打包可以用仓库里的 `tools/packplugin`（15.2） |
| 2026-11-28 | 1 | — | 安全加固补充：日志、异常和配置校验说明共用机密过滤；扩展点与接口签名不变。 |
| 2026-12-03 | 1 | — | 宿主行为的补充，接口本身没有变化：刮削插件（`analyzer` / `metadata` / `artwork`）可以按分类选用并排先后（第 12 节）；管理员"重新读取全部信息"时，宿主清空选用插件的全部 `cs.cache`，删除此前刮削的资料与图片后对全部条目重新询问（7.5、8.1–8.3）；调用方中途取消的调用不算插件出错（第 11、13 节） |
| 2026-12-16 | 1 | — | 网页播放器改由 Vue 驱动，移除第 9.3 节原先明确不受版本规则保护的内核实例出口。底栏空间不足时允许把操作收进菜单，`controls` 事件跟随抽屉开关引起的控制栏显隐变化。稳定接口、事件参数和每个视频的创建与清理时机保持不变，无需修改使用稳定接口的插件清单。 |

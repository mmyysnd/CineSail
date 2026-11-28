/**
 * CineSail 插件接口的类型定义（插件接口版本 1）。
 *
 * 对应《CineSail 插件开发规范与接口协议》（docs/plugin-spec.md）。这个文件只用于编辑器提示与类型检查，
 * 不参与运行：插件包里不需要带上它。
 *
 * 用法（任选其一）：
 *   · 在 main.js 顶部写  /// <reference path="./cinesail-plugin.d.ts" />  ，再用 JSDoc 标注：
 *       /** @type {CineSail.ServerPlugin} *\/
 *       module.exports = { … }
 *   · 在 web/index.js 里：
 *       /** @param {CineSail.Web.Context} ctx *\/
 *       export function activate(ctx) { … }
 *   · 用 TypeScript 写插件时，把这个文件放进工程，打包成 ES2017 的单个文件。
 */

declare namespace CineSail {
  // ───────────────────────── 通用 ─────────────────────────

  /** 面向用户的文字：一句话，或者按语言给出（按语言给出时必须包含 en）。 */
  type Text = string | ({ en: string } & Record<string, string>)

  /** 扩展点标识。 */
  type ExtensionPoint = 'analyzer' | 'metadata' | 'artwork' | 'resolver' | 'subtitles' | 'task' | 'player'

  type EventName = 'item.added' | 'item.removed' | 'scan.completed' | 'playback.started' | 'playback.stopped'

  type ConfigValue = string | number | boolean
  type Json = string | number | boolean | null | Json[] | { [key: string]: Json }

  /** 宿主接口抛出的错误都带有 code（规范第 13 节）。 */
  interface HostError extends Error {
    code: string
  }

  // ───────────────────────── 清单 plugin.json ─────────────────────────

  interface Manifest {
    /** 3–64 个字符，反向域名风格，如 yourname.tmdb。前缀 cinesail. 保留给官方插件。 */
    id: string
    name: Text
    /** 语义化版本。 */
    version: string
    apiVersion: 1
    description?: Text
    author?: string
    homepage?: string
    license?: string
    minAppVersion?: string
    /** 包内图标的路径（PNG 或 SVG）。 */
    icon?: string
    provides: ExtensionPoint[]
    /** 服务端入口，默认 main.js。 */
    main?: string
    web?: { entry: string; scopes?: 'player'[] }
    permissions?: {
      /** 主机名、*.example.com、config:<配置项 key>，或 *（任意公网主机）。 */
      network?: string[]
      library?: boolean
    }
    /** 仅 resolver：认领哪些 .strm 地址，三项至少一项。 */
    resolver?: { schemes?: string[]; hosts?: string[]; patterns?: string[] }
    tasks?: { id: string; name: Text; schedule: TaskSchedule }[]
    events?: EventName[]
    config?: ConfigField[]
  }

  /** every 形如 "30m" / "6h" / "1d"（最短 15 分钟）；daily 形如 "03:40"；weekly 形如 "sun 03:40"。 */
  type TaskSchedule = { every: string } | { daily: string } | { weekly: string }

  interface ConfigField {
    key: string
    type: 'text' | 'password' | 'number' | 'switch' | 'select' | 'textarea'
    label: Text
    hint?: Text
    placeholder?: Text
    default?: ConfigValue
    required?: boolean
    options?: { value: string; label: Text }[]
    min?: number
    max?: number
    step?: number
    maxLength?: number
    /** 为真时提供给浏览器端（ctx.config）。机密项不能标记为 public。 */
    public?: boolean
    group?: Text
  }

  // ───────────────────────── 服务端：宿主接口 cs ─────────────────────────

  interface Host {
    readonly apiVersion: number
    readonly app: { readonly version: string }
    readonly plugin: { readonly id: string; readonly version: string }
    readonly host: {
      /** 能力探测（规范 3.2）。 */
      has(feature: string): boolean
    }
    /** 站点默认语言，如 "zh-CN"。 */
    readonly locale: string

    readonly log: {
      debug(...args: unknown[]): void
      info(...args: unknown[]): void
      warn(...args: unknown[]): void
      error(...args: unknown[]): void
    }

    readonly config: {
      get(key: string): ConfigValue | undefined
      all(): Record<string, ConfigValue>
    }

    readonly http: {
      /** 同步调用，直接返回响应。非 2xx 不抛错；连接失败、超时、主机未被允许、响应过大时抛错。 */
      fetch(url: string, options?: FetchOptions): FetchResponse
    }

    /** 永久保存，卸载插件时删除。键不超过 128 个字符；总量 10 MB，单个值 256 KB。 */
    readonly storage: {
      get(key: string): any
      set(key: string, value: Json): void
      delete(key: string): void
      keys(prefix?: string): string[]
    }

    /** 带有效期，过期后自动消失。与 storage 共用配额。 */
    readonly cache: {
      get(key: string): any
      set(key: string, value: Json, ttlSeconds: number): void
      delete(key: string): void
    }

    readonly util: {
      hash(algorithm: 'md5' | 'sha1' | 'sha256' | 'sha512', data: string, encoding?: 'hex' | 'base64'): string
      hmac(algorithm: 'sha1' | 'sha256' | 'sha512', key: string, data: string, encoding?: 'hex' | 'base64'): string
      base64Encode(text: string): string
      base64Decode(data: string): string
      /** 密码学安全的随机数。 */
      randomHex(bytes: number): string
      uuid(): string
      /** Unix 毫秒。 */
      now(): number
      /** 等待，计入调用时限。 */
      sleep(ms: number): void
      parseXml(text: string): XmlNode
    }

    readonly i18n: {
      /** 从插件包的 locales/<语言>.json 取文案；找不到时回退到 en，再回退到键名本身。 */
      t(key: string, params?: Record<string, string | number>, locale?: string): string
    }

    /** 需要清单里的 permissions.library。 */
    readonly library: {
      getItem(id: number): LibraryItem | null
      listItems(query?: {
        libraryId?: number
        type?: 'movie' | 'series' | 'episode' | 'video'
        missing?: 'poster' | 'backdrop' | 'overview' | 'externalIds'
        offset?: number
        /** 最大 200。 */
        limit?: number
      }): { items: LibraryItem[]; total: number }
      /** 请求宿主对该条目重新执行一次"元数据 + 海报"流程（排队执行）。 */
      refresh(itemId: number): void
    }
  }

  interface FetchOptions {
    method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE' | 'HEAD'
    headers?: Record<string, string>
    query?: Record<string, string | number | boolean>
    /** 对象会被序列化为 JSON 并自动设置 Content-Type。 */
    body?: string | object
    /** application/x-www-form-urlencoded；与 body 二选一。 */
    form?: Record<string, string>
    responseType?: 'text' | 'json' | 'base64'
    /** 默认 15000，最大 30000。 */
    timeoutMs?: number
    /** 默认 follow（最多 5 次）。 */
    redirect?: 'follow' | 'manual'
  }

  interface FetchResponse {
    status: number
    /** 200–299。 */
    ok: boolean
    /** 重定向后的最终地址。 */
    url: string
    /** 键为小写。 */
    headers: Record<string, string>
    /** 取决于 responseType。 */
    body: any
  }

  interface XmlNode {
    tag: string
    attrs: Record<string, string>
    children: XmlNode[]
    text: string
  }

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

  // ───────────────────────── 服务端：扩展点 ─────────────────────────

  /** 扩展点函数可以直接返回结果，也可以返回 Promise。 */
  type MaybeAsync<T> = T | Promise<T>

  interface AnalyzerGuess {
    title?: string
    year?: number
    season?: number
    episode?: number
    episodeEnd?: number
    versionLabel?: string
  }

  interface AnalyzerRequest {
    libraryKind: 'movie' | 'series'
    /** 不含路径，含扩展名。 */
    fileName: string
    folderName: string
    parentFolderName?: string
    /** 内置规则的识别结果。 */
    guess: AnalyzerGuess & { title: string }
  }

  type AnalyzerResult = AnalyzerGuess & { externalIds?: Record<string, string> }

  interface MetadataRequest {
    type: 'movie' | 'series' | 'season' | 'episode'
    title: string
    originalTitle?: string
    year?: number
    /** 已知的外部编号：imdb / tmdb / tvdb / 自定义。 */
    externalIds: Record<string, string>
    /** 期望的资料语言（BCP 47）。 */
    language: string
    /** 季与分集：所属剧集。 */
    series?: { title: string; year?: number; externalIds: Record<string, string> }
    seasonNumber?: number
    episodeNumber?: number
    /** 电影与分集：主文件名。 */
    fileName?: string
  }

  interface Person {
    name: string
    kind: 'actor' | 'director' | 'writer'
    role?: string
    order?: number
    /** 头像地址；主机必须在 permissions.network 之内。 */
    image?: string
  }

  interface Metadata {
    title?: string
    originalTitle?: string
    sortTitle?: string
    year?: number
    /** YYYY-MM-DD。 */
    premiered?: string
    overview?: string
    tagline?: string
    /** 0–10。 */
    rating?: number
    contentRating?: string
    runtimeMinutes?: number
    genres?: string[]
    studios?: string[]
    countries?: string[]
    collection?: string
    status?: 'continuing' | 'ended'
    externalIds?: Record<string, string>
    people?: Person[]
    /** 图片地址，可顺带提供；主机必须在 permissions.network 之内。 */
    images?: { poster?: string; backdrop?: string; thumb?: string; logo?: string }
  }

  type ArtworkKind = 'poster' | 'backdrop' | 'thumb' | 'logo'

  interface ArtworkRequest extends MetadataRequest {
    /** 还缺哪几种图片。 */
    need: ArtworkKind[]
  }

  interface Image {
    url: string
    language?: string
    width?: number
    height?: number
    score?: number
  }

  type ArtworkResult = Partial<Record<ArtworkKind, Image[]>>

  interface ResolveRequest {
    /** .strm 里的原始内容。 */
    url: string
    /** 发起播放的浏览器的 User-Agent。 */
    userAgent: string
    /** 本次播放是否会经由服务器（代理或转码）；false 表示浏览器将直接连接。 */
    proxied: boolean
  }

  interface ResolveResult {
    /** 可直接播放的地址：http(s)，或 rtmp / rtsp 等直播地址。 */
    url: string
    type?: 'file' | 'hls' | 'live'
    /** 访问该地址必须附带的请求头。返回了它，地址就只能由服务器去访问。 */
    headers?: Record<string, string>
    /** 有效期，默认 300，最大 86400。 */
    expiresInSec?: number
    container?: string
    durationMs?: number
    sizeBytes?: number
  }

  interface SubtitleRequest {
    type: 'movie' | 'episode'
    title: string
    originalTitle?: string
    year?: number
    seriesTitle?: string
    seasonNumber?: number
    episodeNumber?: number
    externalIds: Record<string, string>
    /** 按优先顺序，如 ["zh-Hans", "en"]。 */
    languages: string[]
    file: { name: string; sizeBytes?: number; durationMs?: number }
  }

  interface SubtitleCandidate {
    /** 插件自定的标识，下载时原样传回。 */
    id: string
    language: string
    /** 显示在列表里的名称。 */
    title: string
    format: 'srt' | 'ass' | 'ssa' | 'vtt'
    /** 0–100，匹配程度。 */
    score?: number
    hearingImpaired?: boolean
    forced?: boolean
    /** 插件自用的附加数据（≤ 4 KB），下载时原样传回；不会发给浏览器。 */
    data?: Json
  }

  type SubtitleDownload = { content: string; format?: string } | { url: string }

  interface TaskContext {
    trigger: 'schedule' | 'manual'
    /** 上次成功执行的时间（Unix 秒）。 */
    lastRunAt?: number
    /** 宿主要求尽快结束时返回 true。 */
    shouldStop(): boolean
  }

  interface RpcCaller {
    userId: number | null
    role: 'admin' | 'user' | 'guest'
  }

  interface Events {
    'item.added': { itemId: number; type: string; libraryId: number; title: string; year?: number }
    'item.removed': { itemId: number; type: string; libraryId: number; title: string }
    'scan.completed': { libraryId: number; added: number; updated: number; removed: number; durationMs: number }
    'playback.started': {
      itemId: number
      type: string
      title: string
      userId: number | null
      mode: 'direct' | 'remux' | 'audio' | 'video'
      remote: boolean
    }
    'playback.stopped': {
      itemId: number
      type: string
      title: string
      userId: number | null
      positionMs: number
      durationMs: number
      played: boolean
    }
  }

  interface ConfigValidation {
    ok: boolean
    message?: string
    /** 显示在对应输入框下的文字，键是配置项的 key。 */
    fields?: Record<string, string>
  }

  /** main.js 的 module.exports。清单 provides 里声明的扩展点必须在这里实现。 */
  interface ServerPlugin {
    analyzer?: { identify(req: AnalyzerRequest): MaybeAsync<AnalyzerResult | null> }
    metadata?: { lookup(req: MetadataRequest): MaybeAsync<Metadata | null> }
    artwork?: { lookup(req: ArtworkRequest): MaybeAsync<ArtworkResult | null> }
    resolver?: { resolve(req: ResolveRequest): MaybeAsync<ResolveResult | null> }
    subtitles?: {
      search(req: SubtitleRequest): MaybeAsync<SubtitleCandidate[]>
      download(candidate: SubtitleCandidate): MaybeAsync<SubtitleDownload>
    }
    /** 键是清单 tasks[].id。 */
    tasks?: Record<string, (ctx: TaskContext) => MaybeAsync<void | { message?: string }>>
    events?: { [K in EventName]?: (event: Events[K]) => MaybeAsync<void> }
    /** 供本插件的浏览器端代码调用。方法名匹配 ^[a-zA-Z][a-zA-Z0-9_]{0,63}$。 */
    rpc?: Record<string, (params: any, caller: RpcCaller) => MaybeAsync<Json | void>>
    validateConfig?(config: Record<string, ConfigValue>): MaybeAsync<ConfigValidation>
  }

  // ───────────────────────── 浏览器端 ─────────────────────────

  namespace Web {
    interface Disposable {
      dispose(): void
    }

    /** web/index.js 的 activate(ctx) 拿到的对象。 */
    interface Context {
      readonly apiVersion: number
      readonly plugin: { readonly id: string; readonly version: string }
      /** 能力探测（规范 3.2）。 */
      has(feature: string): boolean
      /** 只包含清单里标记为 public 的配置项。 */
      readonly config: Readonly<Record<string, ConfigValue>>
      /** 当前界面语言。 */
      readonly locale: string
      /** 当前外观（播放器内部始终为深色）。 */
      readonly theme: 'dark' | 'light'
      /** 取插件 locales 里的文案。 */
      t(key: string, params?: Record<string, string | number>): string
      /** 调用本插件的服务端方法（main.js 的 rpc）。插件抛出的错误会让 Promise 失败。 */
      rpc(method: string, params?: unknown): Promise<any>
      /** 保存在访问者浏览器本地，按插件隔离。 */
      readonly storage: {
        get(key: string): any
        set(key: string, value: unknown): void
        remove(key: string): void
      }
      /** 返回的函数用来取消监听。 */
      on(event: 'localechange' | 'themechange', handler: (value: string) => void): () => void
      readonly player: {
        /** 每开始播放一个视频调用一次；可以返回清理函数，在该播放器销毁时执行。 */
        onCreate(handler: (player: PlayerHandle) => void | (() => void)): void
      }
    }

    interface PlayerInfo {
      itemId: number
      type: 'movie' | 'episode' | 'video'
      title: string
      seriesTitle?: string
      seasonNumber?: number
      episodeNumber?: number
      durationMs?: number
      mode: 'direct' | 'remux' | 'audio' | 'video'
      live: boolean
      externalIds: Record<string, string>
    }

    type PlayerEvent =
      | 'play'
      | 'pause'
      | 'seeking'
      | 'seeked'
      | 'timeupdate'
      | 'ended'
      | 'ratechange'
      | 'fullscreen'
      | 'controls'
      | 'destroy'

    interface PlayerHandle {
      readonly info: PlayerInfo
      readonly video: HTMLVideoElement
      /** 秒，可读可写（写入即跳转）。 */
      currentTime: number
      readonly duration: number
      readonly paused: boolean
      play(): void
      pause(): void
      /** 控制栏按钮。 */
      addControl(options: {
        name: string
        position: 'left' | 'right'
        /** 提示文字，也是无障碍名称。 */
        label: string
        /** SVG 字符串，24×24，使用 currentColor。 */
        icon?: string
        /** 没有图标时显示的短文字。 */
        text?: string
        onClick(): void
      }): Disposable
      /** 设置面板里的一项。 */
      addSetting(options: {
        name: string
        label: string
        type: 'switch' | 'select'
        value: boolean | string
        options?: { value: string; label: string }[]
        onChange(value: boolean | string): void
      }): Disposable
      /** 画面上的浮层。 */
      addLayer(options: {
        name: string
        element: HTMLElement
        /** 默认 false：不拦截点击。 */
        interactive?: boolean
      }): Disposable
      /** 播放器内的短提示。 */
      notice(text: string): void
      on(event: PlayerEvent, handler: (value?: any) => void): Disposable
      /** 底层的 Artplayer 实例。不受版本规则保护，能用上面的接口完成的事不要用它。 */
      readonly art: unknown
    }

    /** web/index.js 必须导出的函数。 */
    type Activate = (ctx: Context) => void | Promise<void>
  }
}

/** 服务端代码里的全局对象：宿主接口。 */
declare const cs: CineSail.Host

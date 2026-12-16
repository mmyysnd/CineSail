// 接口数据的类型，与服务端保持一致。这里只收录界面已经用到的部分，随各阶段补全。

export type Kind = 'movie' | 'series' | 'video'
export type ItemType = 'movie' | 'series' | 'season' | 'episode' | 'video'

export interface LibraryRef {
  id: number
  name: string
  kind: Kind
}

export type Badge = 'dv' | 'hdr10' | 'hdr10plus' | 'hlg' | '4k' | 'hd' | 'atmos' | '5.1' | '7.1'

/** 值为图片接口地址，无图则缺省。 */
export interface Art {
  poster?: string
  backdrop?: string
  thumb?: string
}

export interface UserState {
  favorite: boolean
  played: boolean
  positionMs: number
  durationMs: number
  lastPlayedAt?: number
}

/** 列表里的条目（卡片）。 */
export interface ItemCard {
  id: number
  type: ItemType
  libraryId: number
  title: string
  year?: number
  rating?: number
  runtimeMs?: number
  seasonCount?: number
  episodeCount?: number
  genres?: string[]
  badges: Badge[]
  art: Art
  series?: { id: number; title: string; season: number; episode: number; episodeTitle?: string }
  user?: UserState
}

export interface HomeRow {
  key: string
  kind: 'resume' | 'recent' | 'library' | 'top'
  style: 'poster' | 'wide' | 'ranked'
  library?: LibraryRef
  items: ItemCard[]
}

/** "播放"按钮该播放哪个条目、从哪里继续。剧集指向接着该看的那一集，label 是它的简写（S1 E3）。 */
export interface Resume {
  itemId: number
  positionMs: number
  durationMs: number
  label?: string
}

/** 首页大图里的条目：卡片信息加一段简介，一定带背景图。 */
export interface HeroItem extends ItemCard {
  overview?: string
  resume?: Resume
}

export interface Home {
  hero: HeroItem[]
  rows: HomeRow[]
}

/** 分类页顶部的信息：条目总数、出现过的类型（普通视频分类是一级子文件夹名）、是否有 4K 内容。 */
export interface LibraryInfo extends LibraryRef {
  total: number
  genres: { name: string; count: number }[]
  hasUhd: boolean
}

export type LibrarySort = 'added' | 'year' | 'rating' | 'name'

/** 分页列表。 */
export interface Page<T> {
  items: T[]
  total: number
}

export interface Person {
  id: number
  name: string
  role?: string
  image?: string
}

/** 文字里被搜索词命中的一段：[起, 止)，是字符串的下标。 */
export type SearchMark = [start: number, end: number]

/**
 * 搜索结果里的一个条目。marks 是标题里被命中的各段；
 * 因为演员才命中时带上是哪一位（via），因为原始标题才命中时带上原始标题和其中命中的各段（original）。
 */
export interface SearchItem extends ItemCard {
  marks: SearchMark[]
  via?: { person: string }
  original?: { title: string; marks: SearchMark[] }
}

/** 搜索结果里的一位演员；count 是当前访问者看得到的作品数。 */
export interface SearchPerson {
  id: number
  name: string
  count: number
  image?: string
  /** 姓名里被命中的各段。 */
  marks: SearchMark[]
}

/** 搜索下拉预览：最相关的几部影片与几位演员；total 是命中的影片总数。 */
export interface Suggest {
  items: SearchItem[]
  people: SearchPerson[]
  total: number
}

export type SearchType = 'all' | 'movie' | 'series' | 'video' | 'person'
export type SearchSort = 'relevance' | 'year' | 'rating' | 'name'

/** 各类别命中的数量；all 是全部影片（不含演员）。 */
export interface SearchCounts {
  all: number
  movie: number
  series: number
  video: number
  person: number
}

/**
 * 搜索结果页的一页。类别是演员时分页的是 people，其余类别分页的是 items，total 是正在分页的那一种的总数；
 * 类别是全部时，第一页另外带上最相关的几位演员。
 */
export interface SearchResult {
  counts: SearchCounts
  people: SearchPerson[]
  items: SearchItem[]
  total: number
}

export interface Season {
  number: number
  /** 资料里的季名，没有资料时是 "Season N"。界面按季号显示翻译好的"第 N 季"，不直接用它。 */
  title: string
  episodeCount: number
  art: Art
}

export interface VideoInfo {
  codec: string
  width: number
  height: number
  /** 空字符串表示普通动态范围。 */
  hdr: string
  bitDepth?: number
  fps?: number
}

export interface AudioTrack {
  index: number
  codec: string
  channels: number
  language?: string
  title?: string
  isDefault: boolean
  atmos?: boolean
}

export interface SubtitleTrack {
  /** 内嵌字幕是 e:<流序号>，外挂字幕是 x:<编号>。 */
  ref: string
  language?: string
  title?: string
  format: string
  text: boolean
  isDefault: boolean
  forced: boolean
  external: boolean
}

/** 一个可播放的文件。响应里不含文件路径。 */
export interface Version {
  id: number
  label: string
  /** 版本名是否来自文件名里的明确版本标注（或分段标记、插件识别）。 */
  explicitLabel?: boolean
  partNumber?: number
  isDefault: boolean
  /** 远端片源：媒体信息要到首次播放时才知道。 */
  remote: boolean
  probed: boolean
  container?: string
  sizeBytes?: number
  durationMs?: number
  /** 单位 bps（比特每秒）。 */
  bitrate?: number
  video?: VideoInfo
  audio: AudioTrack[]
  subtitles: SubtitleTrack[]
}

export interface ItemDetail extends ItemCard {
  originalTitle?: string
  overview?: string
  tagline?: string
  contentRating?: string
  premiered?: string
  studios?: string[]
  /** 全部类型，顺序同卡片；没有时是空数组。 */
  genres: string[]
  cast: Person[]
  directors: Person[]
  /** 只有剧集才有。 */
  seasons?: Season[]
  /** 电影、分集、普通视频才有。 */
  versions?: Version[]
  /** 文件所在位置，只对管理员返回。 */
  path?: string
  /** 播放按钮指向哪里；没有可播放的文件时缺省。 */
  resume?: Resume
  /** 分集的下一集。 */
  next?: { itemId: number }
  /** 登录用户上次播放该条目时记住的版本与字幕（ref 或 off）。 */
  lastVersionId?: number
  lastSubtitle?: string
}

export interface Episode {
  id: number
  season: number
  episode: number
  /** 一个文件含多集时的最后一集。 */
  episodeEnd?: number
  title: string
  overview?: string
  runtimeMs?: number
  premiered?: string
  art: Art
  user?: UserState
}

/** 当前登录的用户。 */
export interface SessionUser {
  id: number
  username: string
  displayName: string
  role: 'admin' | 'user'
  mustChangePassword: boolean
}

export interface Bootstrap {
  setupDone: boolean
  site: { name: string; language: string; theme: 'auto' | 'dark' | 'light'; version: string }
  access: { guest: boolean; registration: boolean }
  user: SessionUser | null
  canBrowse: boolean
  libraries: LibraryRef[]
  plugins: { id: string; version: string; entry: string; scopes: string[] }[]
}

/** 登录页海报墙：不登录也能读，所以只有图片地址。地址原样使用，不追加任何参数。 */
export interface Wall {
  posters: string[]
}

export interface SetupRequest {
  language: string
  theme: 'auto' | 'dark' | 'light'
  admin: { username: string; password: string }
  library?: { name: string; kind: Kind; folders: string[] }
  guest: boolean
}

export interface PathCheck {
  exists: boolean
  readable: boolean
  isDir: boolean
  sample: { videos: number; folders: number }
}

export interface DirectoryListing {
  path: string
  parent: string
  dirs: { name: string; path: string }[]
}

export interface ScanReport {
  durationMs: number
  added: number
  updated: number
  removed: number
  warnings: { code: string; path: string }[]
}

export interface ScanProgress {
  phase: 'idle' | 'traverse' | 'persist' | 'probe' | 'thumbnail' | 'disk_low'
  watchUnavailable?: boolean
  completed: number
  total: number
  /** 扫描之后在后台进行的插件刮削；没有在排队或进行时不带这一项。与扫描阶段无关。 */
  scrape?: ScrapeProgress
}

/** 插件刮削的进度：queued 是已经排队还没轮到，running 时 completed / total 是已处理与全部条目数。 */
export interface ScrapeProgress {
  state: 'queued' | 'running'
  completed: number
  total: number
}

export interface Library extends LibraryRef {
  position: number
  folders: string[]
  watch: boolean
  dailyScan: boolean
  localMeta: boolean
  /**
   * 这个分类选用的刮削插件，按优先顺序。没有这一项表示从未单独设置过：使用全部刮削插件。
   * 里面可能有已经停用或卸载的插件：它们不起作用，重新启用后照旧生效。
   */
  scrapers?: string[]
  scanState: 'idle' | 'queued' | 'scanning'
  lastScanAt?: number
  lastScan?: ScanReport
  createdAt: number
  itemCount: number
  episodeCount: number
  fileCount: number
  posters: string[]
  progress?: ScanProgress
}

export interface LibraryInput {
  name: string
  kind?: Kind
  folders: string[]
  watch?: boolean
  dailyScan?: boolean
  localMeta?: boolean
  /** 选用的刮削插件，按优先顺序；不带表示不改。 */
  scrapers?: string[]
}

export interface LibraryScanState {
  libraryId: number
  state: Library['scanState']
  lastScanAt?: number
  lastScan?: ScanReport
  progress?: ScanProgress
}

// ── 播放

export type PlayMode = 'direct' | 'remux' | 'audio' | 'video'

/** 浏览器对一种视频编码的支持情况。 */
export interface VideoCap {
  codec: string
  maxBitDepth: number
  hdr: boolean
  dv: boolean
}

/** 浏览器的播放能力，随"开始播放"的请求上报。 */
export interface Capabilities {
  containers: string[]
  video: VideoCap[]
  audio: string[]
  maxWidth: number
  maxHeight: number
}

export interface PlaybackStart {
  itemId: number
  versionId?: number
  startMs?: number
  audioIndex?: number
  subtitle?: string
  quality?: string
  /** 自动降级时带上：上一次失败的播放方式。 */
  failedMode?: PlayMode
  prefs?: { audioLang?: string; subtitleLang?: string; quality?: string }
  caps: Capabilities
}

export type PlaybackChoice = Pick<
  PlaybackStart,
  'versionId' | 'audioIndex' | 'subtitle' | 'quality' | 'failedMode'
>

export interface PlaybackSwitch extends PlaybackChoice {
  prefs?: PlaybackStart['prefs']
  positionMs: number
  caps: Capabilities
}

/** 播放器里的一条字幕；能直接显示的带着地址。 */
export interface PlaybackSubtitle extends SubtitleTrack {
  url?: string
}

export interface PlaybackPicture {
  codec: string
  width: number
  height: number
  hdr: string
}

/** 播放器顶部栏与加载层显示的条目信息。分集的 title 是剧集名，subtitle 是"S1 E3　分集标题"。 */
export interface PlaybackItem {
  id: number
  type: ItemType
  title: string
  subtitle?: string
  year?: number
  art: Art
  seriesId?: number
  season?: number
  next?: { itemId: number; title: string }
  /** 以下三项给浏览器端插件用：集号、分集自己的标题、各资料站的编号。 */
  episode?: number
  episodeTitle?: string
  externalIds: Record<string, string>
}

/** 建立或切换播放会话后的响应。 */
export interface PlaybackInfo {
  sessionId: string
  versionId: number
  quality: string
  mode: PlayMode
  remote: boolean
  proxied: boolean
  live: boolean
  stream: { type: 'file' | 'hls'; url: string }
  durationMs?: number
  startMs: number
  item: PlaybackItem
  video?: PlaybackPicture
  source?: PlaybackPicture
  audio: { index: number; tracks: AudioTrack[] }
  subtitles: { selected: string; burned: boolean; dropped?: boolean; tracks: PlaybackSubtitle[] }
  subtitleSearch: boolean
  versions: { id: number; label: string }[]
  qualities: { id: string; available: boolean }[]
  heartbeatSec: number
}

export interface PlaybackProgress {
  positionMs: number
  paused?: boolean
  ended?: boolean
  /** 播放器量到的时长；服务端还不知道时长时采用。 */
  durationMs?: number
  /** 此刻选着的文本字幕（ref 或 off）。 */
  subtitle?: string
}

// ── 管理后台

export interface LibraryList {
  items: Library[]
  total: number
  /** 每天定时扫描的时间（HH:MM，服务器时区）。 */
  dailyScanTime: string
  /** 分类可以选用的刮削插件：已启用、并且提供文件识别、元数据或海报，按「插件」页的顺序。 */
  scraperPlugins: ScraperPlugin[]
}

/** 分类抽屉「刮削插件」里的一行。 */
export interface ScraperPlugin {
  id: string
  name: PluginText
  /** 只列与刮削有关的能力：analyzer（文件识别）、metadata（元数据）、artwork（海报）。 */
  provides: string[]
  /** 不是 running 的插件可以选用，但暂时不起作用。 */
  status: PluginStatus
}

export type TaskName = 'cache_cleanup' | 'db_backup' | 'session_cleanup' | 'media_check' | 'db_optimize'

export interface TaskSchedule {
  every: 'hour' | 'day' | 'week' | 'month'
  /** HH:MM，服务器时区。 */
  time?: string
  /** 只用于 week：0 是周日。 */
  weekday?: number
  /** 只用于 month：每月几日。 */
  day?: number
}

export interface TaskState {
  name: TaskName
  schedule: TaskSchedule
  /** 为假表示不按计划执行（自动备份被关掉了），仍然可以手动执行。 */
  enabled: boolean
  running: boolean
  /** 到了时间但有人正在观看，推迟了。 */
  deferred: boolean
  lastStartedAt?: number
  lastFinishedAt?: number
  lastStatus?: 'ok' | 'failed' | 'skipped'
  lastDetail?: Record<string, unknown>
  nextRunAt?: number
  /** 只有数据库备份有：保留多少份自动备份。 */
  keep?: number
}

export interface ActivityEntry {
  id: number
  at: number
  level: 'info' | 'warn' | 'error'
  type: string
  params: Record<string, unknown>
}

export interface RecentItem {
  id: number
  type: Kind
  title: string
  libraryId: number
  libraryName: string
  poster?: string
  addedAt: number
}

export interface ConsoleStats {
  movies: number
  series: number
  episodes: number
  videos: number
  users: number
  online: number
}

export interface ConsoleOverview {
  version: string
  /** 程序启动的时间（Unix 秒）。 */
  startedAt: number
  stats: ConsoleStats
  libraries: Library[]
  tasks: TaskState[]
  activity: ActivityEntry[]
  recent: RecentItem[]
}

/** 正在播放的一次会话。里面没有文件路径与远端地址。 */
export interface PlaybackSession {
  id: string
  itemId: number
  title: string
  subtitle?: string
  poster?: string
  mode: PlayMode
  remote: boolean
  proxied: boolean
  live: boolean
  device?: string
  client?: string
  ip: string
  positionMs: number
  durationMs?: number
  paused: boolean
  startedAt: number
  /** 片源的画面规格。 */
  source?: PlaybackPicture
  /** 实际送到浏览器的画面规格；不转码时与片源相同。 */
  video?: PlaybackPicture
  audio?: { codec: string; channels: number }
  /** 访客没有这一项。 */
  user?: { id: number; username: string; displayName: string }
}

/** 一个系统状态采样点；读不到的指标缺省。 */
export interface SystemSample {
  at: number
  /** 0–100。 */
  cpu?: number
  memoryUsed?: number
  uploadBps?: number
}

export interface TranscodeStats {
  /** 为假表示没有找到 FFmpeg。 */
  available: boolean
  video: number
  videoLimit: number
  hardware: 'software' | 'nvenc' | 'qsv' | 'vaapi' | 'videotoolbox'
  cacheBytes: number
  cacheLimitBytes: number
}

export interface ConsoleLive {
  sessions: PlaybackSession[]
  dataDiskLow: boolean
  cacheDiskLow: boolean
  latestActivityId: number
  system: { memoryTotal: number; samples: SystemSample[] }
  transcode: TranscodeStats
  scans: LibraryScanState[]
  tasks: TaskState[]
}

// ── 管理后台：用户与访客

/** 一个账户或访客的播放设置。视频转码依赖音频转码，音频转码依赖重新封装；码率上限只在允许视频转码时生效。 */
export interface PlaybackPolicy {
  remux: boolean
  audioTranscode: boolean
  videoTranscode: boolean
  proxy: boolean
  /** 码率上限（kbps）；0 表示不限制。 */
  maxBitrateKbps: number
  /** 同时播放设备数；0 表示不限制。 */
  maxStreams: number
  /** 可见分类："all"，或分类 id 的列表。 */
  libraries: 'all' | number[]
}

export interface Account {
  id: number
  username: string
  displayName: string
  role: 'admin' | 'user'
  disabled: boolean
  mustChangePassword: boolean
  policy: PlaybackPolicy
  createdAt: number
  /** 最近一次活动的时间（Unix 秒）；从未登录过时没有。 */
  lastActiveAt?: number
  online: boolean
}

export interface AccountList {
  items: Account[]
  total: number
  /** 全部分类（按前台导航的顺序），供"可见分类"选择。 */
  libraries: LibraryRef[]
}

export interface AccountInput {
  username: string
  displayName: string
  password: string
  role: 'admin' | 'user'
  policy: PlaybackPolicy
}

export type AccountPatch = Partial<Omit<AccountInput, 'password'>> & { disabled?: boolean }

export interface GuestState {
  enabled: boolean
  policy: PlaybackPolicy
}

// ── 管理后台：设置

export type HardwareKind = 'nvenc' | 'qsv' | 'vaapi' | 'videotoolbox'

/** 设置页可以修改的全部设置。 */
export interface SettingValues {
  'site.name': string
  'site.language': string
  'site.theme': 'auto' | 'dark' | 'light'
  'access.guest': boolean
  'access.registration': boolean
  /** 登录有效期（天），1–365；0 表示关闭浏览器即失效。 */
  'access.session_days': number
  'transcode.hwaccel': 'auto' | 'none' | HardwareKind
  /** 同时转码上限，1–128；0 表示自动。 */
  'transcode.max_video': number
  /** 转码缓存上限（GB），1–1048576。 */
  'transcode.cache_limit_gb': number
  'transcode.idle_release': boolean
  /** 远端代理并发，1–1024。 */
  'network.proxy_concurrency': number
  'network.trusted_proxies': string[]
  'backup.enabled': boolean
  'backup.time': string
  /** 自动备份保留份数，1–365。 */
  'backup.keep': number
  /** 观看历史保留天数，1–3650；0 表示永久。 */
  'history.retention_days': number
  'scan.daily_time': string
}

export interface HardwareInfo {
  /** 为假表示服务器上没有 FFmpeg。 */
  available: boolean
  /** 为假表示检测还在进行。 */
  ready: boolean
  detected: HardwareKind[]
  /** 按当前设置实际使用的编码方式。 */
  active: 'software' | HardwareKind
  /** "同时转码上限"设为自动时的实际数值。 */
  autoVideoLimit: number
}

export interface SettingsInfo {
  port: number
  dataDir: string
  cacheDir: string
  backupDir: string
  hardware: HardwareInfo
  /** 这次请求被服务器识别成什么。 */
  client: { ip: string; proto: 'http' | 'https'; viaProxy: boolean }
}

export interface SettingsState {
  values: SettingValues
  info: SettingsInfo
}

export interface UpdateResult {
  current: string
  /** 为空表示还没有正式发行版。 */
  latest: string
  hasUpdate: boolean
  url?: string
  checkedAt: number
}

export interface AboutInfo {
  version: string
  pluginApi: number
  ffmpeg: { found: boolean; version?: string; path?: string; outdated: boolean }
  dataDir: string
  cacheDir: string
  platform: string
  update: UpdateResult | null
}

export interface BackupFile {
  name: string
  kind: 'auto' | 'manual' | 'pre-migrate'
  sizeBytes: number
  createdAt: number
}

export interface BackupList {
  items: BackupFile[]
  total: number
  dir: string
  /** 刚刚做好的那一份（只在"立即备份"的响应里有）。 */
  created?: string
}

// ── 插件（管理后台）

/** 插件清单里的文字：一句话，或者按语言给出的几句。 */
export type PluginText = string | Record<string, string>

export type PluginStatus = 'disabled' | 'running' | 'needs_setup' | 'error' | 'incompatible'

export interface PluginInfo {
  id: string
  name: PluginText
  version: string
  description?: PluginText
  author?: string
  icon?: string
  provides: string[]
  enabled: boolean
  status: PluginStatus
  /** 为什么处于现在的状态：code 由界面翻译，message 是插件自己给出的原文。 */
  detail?: { code: string; message?: string }
  lastError?: string
  lastErrorAt?: number
  /** 从开发文件夹加载：不能在界面上卸载或被上传的包替换。 */
  dev: boolean
  hasConfig: boolean
  installedAt: number
  updatedAt: number
}

export interface PluginField {
  key: string
  type: 'text' | 'password' | 'number' | 'switch' | 'select' | 'textarea'
  label: PluginText
  hint?: PluginText
  placeholder?: PluginText
  default?: unknown
  required?: boolean
  options?: { value: string; label: PluginText }[]
  min?: number
  max?: number
  step?: number
  maxLength?: number
  group?: PluginText
}

export interface PluginTask {
  id: string
  name: PluginText
  schedule: { every?: string; daily?: string; weekly?: string }
  running: boolean
  lastStartedAt?: number
  lastFinishedAt?: number
  lastStatus?: 'ok' | 'failed' | 'skipped'
  message?: string
  nextRunAt?: number
}

export interface PluginNetworkRule {
  kind: 'host' | 'wildcard' | 'config' | 'any'
  host?: string
  key?: string
}

export interface PluginFull extends PluginInfo {
  apiVersion: number
  minAppVersion?: string
  homepage?: string
  license?: string
  fields: PluginField[]
  values: Record<string, unknown>
  /** 机密项不返回值，只说明有没有设置过。 */
  secrets: Record<string, boolean>
  canTest: boolean
  network: PluginNetworkRule[]
  library: boolean
  events: string[]
  tasks: PluginTask[]
}

export interface PluginList {
  plugins: PluginInfo[]
  apiVersion: number
}

/** 配置校验的结果：fields 是插件给出的原文，codes 是网站自己发现的问题。 */
export interface PluginValidation {
  ok: boolean
  message?: string
  fields?: Record<string, string>
  codes?: Record<string, string>
}

export interface ActivityPage {
  items: ActivityEntry[]
  total: number
}

// ── 插件（浏览器端）

export interface PluginContext {
  config: Record<string, unknown>
  locales: Record<string, Record<string, string>>
}

export interface SubtitleHit {
  key: string
  plugin: PluginText
  language: string
  title: string
  format: string
  score?: number
}

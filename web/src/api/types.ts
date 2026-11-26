// 接口数据的类型，与 docs/05-api.md 保持一致。这里只收录界面已经用到的部分，随各阶段补全。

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

/** 首页大图里的条目：卡片信息加一段简介，一定带背景图。 */
export interface HeroItem extends ItemCard {
  overview?: string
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
  phase: 'idle' | 'traverse' | 'persist' | 'probe' | 'thumbnail'
  completed: number
  total: number
}

export interface Library extends LibraryRef {
  position: number
  folders: string[]
  watch: boolean
  dailyScan: boolean
  localMeta: boolean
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
}

export interface LibraryScanState {
  libraryId: number
  state: Library['scanState']
  lastScanAt?: number
  lastScan?: ScanReport
  progress?: ScanProgress
}

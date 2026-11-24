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

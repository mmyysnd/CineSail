// 管理后台里反复用到的文字写法：时间、周期、任务结果、扫描进度、活动记录。
import type {
  ActivityEntry,
  Library,
  PlaybackPolicy,
  ScanProgress,
  TaskSchedule,
  TaskState,
} from '@/api/types'
import type { IconName } from '@/components/base/icons'
import { lang, t, tn, type MessageKey } from '@/i18n'
import { formatBytes } from '@/utils/format'
import { playErrorKey } from '@/utils/playback'

const MINUTE = 60
const HOUR = 3600
const DAY_MS = 86_400_000

function clockTime(date: Date): string {
  return `${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`
}

function dateText(date: Date, now: Date): string {
  return new Intl.DateTimeFormat(lang.value, {
    year: date.getFullYear() === now.getFullYear() ? undefined : 'numeric',
    month: 'short',
    day: 'numeric',
  }).format(date)
}

/** 相隔几个日历日：负数在过去，正数在将来。 */
function dayDistance(date: Date, now: Date): number {
  const midnight = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
  return Math.round((midnight(date) - midnight(now)) / DAY_MS)
}

/** 过去的一个时刻：刚刚、N 分钟前、N 小时前、昨天 21:14，更早的写日期与时间。 */
export function pastLabel(unixSeconds: number, nowMs: number = Date.now()): string {
  const now = new Date(nowMs)
  const date = new Date(unixSeconds * 1000)
  const seconds = Math.max(0, Math.floor(nowMs / 1000) - unixSeconds)
  if (seconds < MINUTE) return t('c.time.now')
  if (seconds < HOUR) return t('c.time.min', { n: Math.floor(seconds / MINUTE) })
  const days = dayDistance(date, now)
  if (days >= 0) return t('c.time.hour', { n: Math.floor(seconds / HOUR) })
  if (days === -1) return t('c.time.yesterday', { time: clockTime(date) })
  return `${dateText(date, now)} ${clockTime(date)}`
}

/** 将来的一个时刻：今天之内只写时间，明天写"明天 04:00"，更远的写日期与时间。 */
export function futureLabel(unixSeconds: number, nowMs: number = Date.now()): string {
  const now = new Date(nowMs)
  const date = new Date(unixSeconds * 1000)
  const days = dayDistance(date, now)
  if (days <= 0) return clockTime(date)
  if (days === 1) return t('c.time.tomorrow', { time: clockTime(date) })
  return `${dateText(date, now)} ${clockTime(date)}`
}

/** 程序已经运行了多久。 */
export function uptimeLabel(startedAt: number, nowMs: number = Date.now()): string {
  const minutes = Math.max(0, Math.floor((nowMs / 1000 - startedAt) / MINUTE))
  const d = Math.floor(minutes / 1440)
  const h = Math.floor((minutes % 1440) / 60)
  const m = minutes % 60
  if (d) return t('c.up.dh', { d, h })
  if (h) return t('c.up.hm', { h, m })
  if (m) return t('c.up.m', { m })
  return t('c.up.now')
}

/** 体积：不到 1 MB 的按 KB 写，其余与前台一致。 */
export function sizeLabel(bytes: number): string {
  if (bytes < 1024 ** 2) return `${Math.max(bytes > 0 ? 1 : 0, Math.round(bytes / 1024))} KB`
  return formatBytes(bytes)
}

/** 一次扫描用了多久。 */
export function tookLabel(ms: number): string {
  const seconds = Math.max(1, Math.round(ms / 1000))
  if (seconds < 60) return t('c.lib.took.s', { n: seconds })
  return t('c.lib.took.m', { m: Math.floor(seconds / 60), s: seconds % 60 })
}

// ── 自动维护

export function taskName(name: string): string {
  return t(`c.task.${name}` as MessageKey)
}

export function scheduleLabel(schedule: TaskSchedule): string {
  const time = schedule.time ?? ''
  if (schedule.every === 'hour') return t('c.task.every.hour')
  if (schedule.every === 'day') return t('c.task.every.day', { time })
  if (schedule.every === 'week')
    return t('c.task.every.week', { weekday: t(`c.weekday.${schedule.weekday ?? 0}` as MessageKey), time })
  return t('c.task.every.month', { day: schedule.day ?? 1, time })
}

/** 任务的第一行：周期、保留份数，以及下次什么时候执行（或者为什么不执行）。 */
export function taskPlan(task: TaskState, nowMs: number): string {
  const parts = [scheduleLabel(task.schedule)]
  if (task.keep) parts.push(t('c.task.keep', { n: task.keep }))
  if (!task.enabled) parts.push(t('c.task.off'))
  else if (task.deferred) parts.push(t('c.task.deferred'))
  else if (task.nextRunAt && !task.running)
    parts.push(t('c.task.next', { time: futureLabel(task.nextRunAt, nowMs) }))
  return parts.join('　')
}

function count(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) && value > 0 ? value : 0
}

function taskDetail(task: TaskState): string {
  const detail = task.lastDetail ?? {}
  if (task.lastStatus === 'skipped') return detail.reason === 'disk_low' ? t('c.task.res.diskLow') : ''
  if (task.lastStatus !== 'ok') return ''
  if (task.name === 'cache_cleanup') {
    const freed = count(detail.freedBytes)
    return freed ? t('c.task.res.freed', { size: sizeLabel(freed) }) : ''
  }
  if (task.name === 'db_backup') {
    const size = count(detail.sizeBytes)
    return size ? t('c.task.res.backup', { size: sizeLabel(size) }) : ''
  }
  if (task.name === 'session_cleanup') {
    const n = ['sessions', 'history', 'activity', 'pluginData', 'searchHits'].reduce(
      (total, key) => total + count(detail[key]),
      0,
    )
    return n ? t('c.task.res.removed', { n }) : ''
  }
  if (task.name === 'media_check') {
    const parts: string[] = []
    const n = count(detail.items) + count(detail.files) + count(detail.artifacts)
    if (n) parts.push(t('c.task.res.removed', { n }))
    if (count(detail.folders)) parts.push(tn('c.task.res.folders', count(detail.folders)))
    return parts.join('　')
  }
  return detail.vacuumed === true ? t('c.task.res.vacuumed') : ''
}

/** 任务的第二行：正在执行，或者上次执行的时间与结果。 */
export function taskResult(task: TaskState, nowMs: number): string {
  if (task.running) return t('c.task.running')
  if (!task.lastFinishedAt || !task.lastStatus) return t('c.task.never')
  const head = t(`c.task.last.${task.lastStatus}` as MessageKey, {
    time: pastLabel(task.lastFinishedAt, nowMs),
  })
  const tail = taskDetail(task)
  return tail ? `${head}　${tail}` : head
}

/** 任务前面那个圆点的颜色。 */
export function taskTone(task: TaskState): string {
  if (task.running) return 'run'
  if (task.lastStatus === 'failed') return 'bad'
  if (task.deferred || task.lastStatus === 'skipped') return 'warn'
  return task.lastStatus === 'ok' ? 'good' : ''
}

// ── 扫描

/** 一个分类的扫描情况：既可以是分类本身（scanState），也可以是实时接口里的一项（state）。 */
type Scanning = { progress?: ScanProgress; lastScanAt?: number } & (
  { state: Library['scanState'] } | { scanState: Library['scanState'] }
)

function stateOf(scan: Scanning): Library['scanState'] {
  return 'state' in scan ? scan.state : scan.scanState
}

/**
 * 这个分类是不是还在忙：在扫描（或排队等扫描），或者扫描之后的插件刮削还在排队、进行。
 * 扫描状态回到空闲不等于事情做完了——刮削往往还要在后台进行一阵。
 */
export function scanBusy(scan: Scanning): boolean {
  return stateOf(scan) !== 'idle' || !!scan.progress?.scrape
}

/** 一个分类此刻的扫描情况：扫描进行到哪一步、插件刮削到第几个，或者上次是什么时候扫描的。 */
export function scanText(scan: Scanning, nowMs: number): string {
  const state = stateOf(scan)
  if (scan.progress?.phase === 'disk_low') return t('c.scan.phase.disk_low')
  if (state === 'queued') return t('c.scan.queued')
  if (state === 'scanning') {
    const progress = scan.progress
    if (progress?.phase === 'traverse' || progress?.phase === 'persist')
      return t(`c.scan.phase.${progress.phase}`)
    if ((progress?.phase === 'probe' || progress?.phase === 'thumbnail') && progress.total > 0)
      return t(`c.scan.phase.${progress.phase}`, { done: progress.completed, total: progress.total })
    return t('c.scan.running')
  }
  const scrape = scan.progress?.scrape
  if (scrape?.state === 'queued') return t('c.scan.scrape.queued')
  if (scrape)
    return scrape.total > 0
      ? t('c.scan.scrape.running', { done: scrape.completed, total: scrape.total })
      : t('c.scan.scrape.busy')
  return scan.lastScanAt ? pastLabel(scan.lastScanAt, nowMs) : t('c.scan.never')
}

/**
 * 扫描或刮削进度的百分比；两样都不在进行时为 undefined，还不知道总量的阶段（以及排队中）为 null。
 * 扫描优先：扫描在进行时显示扫描的进度，扫描空闲、刮削还在进行时显示刮削的进度。
 */
export function scanPercent(scan: Scanning): number | null | undefined {
  const state = stateOf(scan)
  if (scan.progress?.phase === 'disk_low') return undefined
  if (state === 'idle') {
    const scrape = scan.progress?.scrape
    if (!scrape) return undefined
    if (scrape.state !== 'running' || scrape.total <= 0) return null
    return Math.min(100, Math.round((scrape.completed / scrape.total) * 100))
  }
  const progress = scan.progress
  if (
    state !== 'scanning' ||
    !progress ||
    progress.total <= 0 ||
    (progress.phase !== 'probe' && progress.phase !== 'thumbnail')
  )
    return null
  return Math.min(100, Math.round((progress.completed / progress.total) * 100))
}

export const kindIcons: Record<Library['kind'], IconName> = { movie: 'film', series: 'tv', video: 'video' }

// ── 最近活动

function word(value: unknown): string {
  return typeof value === 'string' || typeof value === 'number' ? String(value) : ''
}

const activityIcons: Record<string, IconName> = {
  'item.added': 'plus',
  'playback.failed': 'warn',
  'scan.failed': 'warn',
  'scan.folder_unavailable': 'warn',
  'scan.watch_unavailable': 'eye',
  'auth.login': 'login',
  'auth.locked': 'lock',
  'user.created': 'user',
  'user.deleted': 'trash',
  'user.password_reset': 'key',
  'guest.changed': 'eye',
  'settings.changed': 'sliders',
  'library.created': 'folder',
  'library.deleted': 'trash',
  'task.failed': 'warn',
  'disk.low': 'database',
  'playback.cache_disk_low': 'database',
  'playback.hardware_fallback': 'bolt',
  'playback.transcode_timeout': 'warn',
  'playback.tonemap_unavailable': 'warn',
  'system.started': 'pulse',
  'plugin.installed': 'blocks',
  'plugin.enabled': 'blocks',
  'plugin.disabled': 'blocks',
  'plugin.removed': 'trash',
  'plugin.error': 'warn',
}

export function activityIcon(entry: ActivityEntry): IconName {
  if (entry.type === 'scan.done') return count(entry.params.added) ? 'plus' : 'refresh'
  return activityIcons[entry.type] ?? 'info'
}

/** 一条活动记录的文字。不认识的事件类型（以后的版本或插件写入的）给出通用的一句。 */
export function activityText(entry: ActivityEntry): string {
  const p = entry.params
  // 分类的名称由服务端补上；分类已经不在时没有名称。
  const name = word(p.libraryName) || word(p.name) || t('c.act.removedLib')
  const username = word(p.username)
  switch (entry.type) {
    case 'item.added':
      return count(p.count) === 1 && word(p.title)
        ? t('c.act.item.addedTitle', { name, title: word(p.title) })
        : tn('c.act.item.added', count(p.count), { name })
    case 'playback.failed': {
      const code = word(p.reason)
      const reason =
        code === 'source_missing' || code === 'source_unreachable'
          ? t(`c.act.${code}`)
          : t(playErrorKey(code))
      return t('c.act.playback.failed', { title: word(p.title), reason })
    }
    case 'scan.done':
      return t('c.act.scan.done', {
        name,
        added: count(p.added),
        updated: count(p.updated),
        removed: count(p.removed),
      })
    case 'scan.failed':
      return t('c.act.scan.failed', { name })
    case 'scan.folder_unavailable':
      return t('c.act.scan.folder_unavailable', { name, path: word(p.path) })
    case 'scan.watch_unavailable':
      return t('c.act.scan.watch_unavailable', { name })
    case 'auth.login':
      return t('c.act.auth.login', { username, ip: word(p.ip) })
    case 'auth.locked':
      return t('c.act.auth.locked', { username })
    case 'user.created':
      return t('c.act.user.created', { username })
    case 'user.deleted':
      return t('c.act.user.deleted', { username })
    case 'user.password_reset':
      return t('c.act.user.password_reset', { username })
    case 'guest.changed':
      return t(p.enabled === true ? 'c.act.guest.on' : 'c.act.guest.off')
    case 'settings.changed': {
      const sections = (Array.isArray(p.sections) ? p.sections : [])
        .map((section) => sectionNames[word(section)])
        .filter((key): key is MessageKey => !!key)
        .map((key) => t(key))
      return sections.length
        ? t('c.act.settings.changed', { sections: sections.join(t('c.listSep')) })
        : t('c.act.settings.changedAny')
    }
    case 'library.created':
      return t('c.act.library.created', { name })
    case 'library.deleted':
      return t('c.act.library.deleted', { name })
    case 'task.failed':
      return t('c.act.task.failed', { task: taskName(word(p.task)) })
    case 'plugin.installed':
      return t(p.upgrade === true ? 'c.act.plugin.upgraded' : 'c.act.plugin.installed', {
        name: word(p.name),
        version: word(p.version),
      })
    case 'plugin.enabled':
    case 'plugin.disabled':
    case 'plugin.removed':
      return t(`c.act.${entry.type}`, { name: word(p.name) })
    case 'plugin.error':
      return t(p.reason === 'auto_disabled' ? 'c.act.plugin.autoDisabled' : 'c.act.plugin.error', {
        name: word(p.name),
      })
    case 'system.started':
      return t('c.act.system.started', { version: word(p.version) })
    case 'setup.done':
    case 'disk.low':
    case 'playback.cache_disk_low':
    case 'playback.hardware_fallback':
    case 'playback.transcode_timeout':
    case 'playback.tonemap_unavailable':
      return t(`c.act.${entry.type}`)
    default:
      return t('c.act.other')
  }
}

// ── 用户与播放设置

export type PolicySwitch = 'remux' | 'audioTranscode' | 'videoTranscode' | 'proxy'

/** 四项播放权限，按依赖的顺序：视频转码依赖音频转码，音频转码依赖重新封装；代理转发独立。 */
export const policySwitches: readonly {
  key: PolicySwitch
  icon: IconName
  label: MessageKey
  desc: MessageKey
}[] = [
  { key: 'remux', icon: 'box', label: 'c.perm.remux', desc: 'c.perm.remuxD' },
  { key: 'audioTranscode', icon: 'wave', label: 'c.perm.audio', desc: 'c.perm.audioD' },
  { key: 'videoTranscode', icon: 'film', label: 'c.perm.video', desc: 'c.perm.videoD' },
  { key: 'proxy', icon: 'link', label: 'c.perm.proxy', desc: 'c.perm.proxyD' },
]

/**
 * 新建用户时抽屉里先摆出来的播放设置，与服务端的默认值一致：
 * 只允许重新封装和音频转码。视频转码最耗性能、代理转发会用服务器的流量，都要管理员自己打开。
 */
export const newUserPolicy: Readonly<PlaybackPolicy> = {
  remux: true,
  audioTranscode: true,
  videoTranscode: false,
  proxy: false,
  maxBitrateKbps: 0,
  maxStreams: 0,
  libraries: 'all',
}

/**
 * 管理员默认的播放设置，与服务端的默认值一致：四项全开、不设上限。
 * 管理员的播放设置同样可以修改并照样生效，只有可见分类始终是全部。
 */
export const newAdminPolicy: Readonly<PlaybackPolicy> = {
  remux: true,
  audioTranscode: true,
  videoTranscode: true,
  proxy: true,
  maxBitrateKbps: 0,
  maxStreams: 0,
  libraries: 'all',
}

const roleDefaults = { user: newUserPolicy, admin: newAdminPolicy } as const
const playbackKeys = [
  'remux',
  'audioTranscode',
  'videoTranscode',
  'proxy',
  'maxBitrateKbps',
  'maxStreams',
] as const

/**
 * 在抽屉里换了角色之后的播放设置：还停在原角色默认值上的，跟着换成新角色的默认值；
 * 已经单独调过的保持原样。可见分类不跟着变。
 */
export function policyForRole(
  policy: PlaybackPolicy,
  from: 'admin' | 'user',
  to: 'admin' | 'user',
): PlaybackPolicy {
  if (from === to || playbackKeys.some((key) => policy[key] !== roleDefaults[from][key])) return policy
  return { ...roleDefaults[to], libraries: policy.libraries }
}

/** 列表里的一排权限筹码：哪几项开着。 */
export function policyChips(
  policy: PlaybackPolicy,
): { key: PolicySwitch; icon: IconName; label: string; on: boolean }[] {
  return policySwitches.map((item) => ({
    key: item.key,
    icon: item.icon,
    label: t(item.label),
    on: policy[item.key],
  }))
}

/**
 * 拨动一个播放开关后的结果。依赖关系与服务端一致：
 * 打开视频转码会连带打开音频转码与重新封装；关掉重新封装会连带关掉两种转码。
 * 关掉视频转码后码率上限不再生效，回到"不限制"。
 */
export function togglePolicy(policy: PlaybackPolicy, key: PolicySwitch, on: boolean): PlaybackPolicy {
  const next = { ...policy, [key]: on }
  if (on) {
    if (key === 'videoTranscode') next.audioTranscode = true
    if (key === 'videoTranscode' || key === 'audioTranscode') next.remux = true
  } else {
    if (key === 'remux') next.audioTranscode = false
    if (key === 'remux' || key === 'audioTranscode') next.videoTranscode = false
  }
  if (!next.videoTranscode) next.maxBitrateKbps = 0
  return next
}

/** 设置与播放设置模块的名称（活动记录里写"改了哪一块"）。 */
const sectionNames: Record<string, MessageKey> = {
  site: 'c.set.site',
  access: 'c.set.access',
  transcode: 'c.set.transcode',
  network: 'c.set.network',
  maintenance: 'c.set.maintenance',
  guest: 'c.guest.settings',
}

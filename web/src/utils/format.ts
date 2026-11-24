import type { ItemCard, UserState } from '@/api/types'
import { t, tn } from '@/i18n'

// 面向人看的文字格式都集中在这里，随当前语言变化。

const MINUTE = 60_000
/** 同一行里并列信息之间的间隔（全角空格，与设计一致）。 */
const GAP = '　'

/** 时长：不足一分钟按一分钟算。例：1 小时 52 分钟 / 1 h 52 min。 */
export function formatDuration(ms: number): string {
  const total = Math.max(1, Math.round(ms / MINUTE))
  const h = Math.floor(total / 60)
  const m = total % 60
  return h ? t('dur.hm', { h, m }) : t('dur.m', { m })
}

/** 还剩多少分钟没看（向上取整，至少 1）。 */
export function minutesLeft(state: Pick<UserState, 'positionMs' | 'durationMs'>): number {
  return Math.max(1, Math.ceil((state.durationMs - state.positionMs) / MINUTE))
}

/** 播放进度的百分比，0–100 的整数。 */
export function progressPercent(state: Pick<UserState, 'positionMs' | 'durationMs'>): number {
  if (state.durationMs <= 0) return 0
  return Math.min(100, Math.max(0, Math.round((state.positionMs / state.durationMs) * 100)))
}

/** 第几季第几集的简写。 */
export function episodeCode(season: number, episode: number): string {
  return `S${season} E${episode}`
}

function join(parts: (string | number | undefined)[]): string {
  return parts.filter((p) => p !== undefined && p !== '').join(GAP)
}

/** 卡片标题下的一行小字：剧集是"年份 + 季数"，普通视频是时长，电影是"年份 + 第一个类型"。 */
export function cardSubtitle(item: ItemCard): string {
  if (item.type === 'series') {
    return join([item.year, item.seasonCount ? tn('n.seasons', item.seasonCount) : undefined])
  }
  if (item.type === 'episode' && item.series) {
    return join([episodeCode(item.series.season, item.series.episode), item.series.episodeTitle])
  }
  if (item.type === 'video') return item.runtimeMs ? formatDuration(item.runtimeMs) : ''
  return join([item.year, item.genres?.[0]])
}

/** "继续观看"卡片下的一行小字：分集信息 + 剩余时间。 */
export function resumeSubtitle(item: ItemCard): string {
  const left = item.user ? t('resume.left', { n: minutesLeft(item.user) }) : undefined
  if (item.series) {
    return join([episodeCode(item.series.season, item.series.episode), item.series.episodeTitle, left])
  }
  return left ?? cardSubtitle(item)
}

/** 头像里显示的那个字：名称的第一个字符（按完整字符取，不拆开表情或生僻字）。 */
export function initial(name: string): string {
  const first = Array.from(name.trim())[0]
  return first ? first.toUpperCase() : ''
}

/** 用户名的展示写法：前面加 @。 */
export function handle(username: string): string {
  return '@' + username
}

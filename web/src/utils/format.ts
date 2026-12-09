import type {
  AudioTrack,
  Badge,
  Episode,
  ItemCard,
  PluginText,
  SubtitleTrack,
  UserState,
  Version,
  VideoInfo,
} from '@/api/types'
import { lang, t, tn } from '@/i18n'

/** 插件清单里的文字按当前界面语言取：没有这种语言时退回英文。 */
export function pluginText(text: PluginText | undefined): string {
  if (!text) return ''
  if (typeof text === 'string') return text
  const id = lang.value
  return text[id] ?? text[id.split('-')[0] ?? ''] ?? text.en ?? Object.values(text)[0] ?? ''
}

/** 面向人看的文字格式都集中在这里，随当前语言变化。 */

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

const DAY = 86_400_000

/** 观看历史按天分组的标题：今天、昨天、一周之内是"N 天前"，更早的写具体日期（不是今年的带上年份）。 */
export function dayLabel(unixSeconds: number, now: Date = new Date()): string {
  const day = new Date(unixSeconds * 1000)
  const midnight = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
  // 按日历上的日期算相隔几天；四舍五入抹掉夏令时那一小时。
  const days = Math.round((midnight(now) - midnight(day)) / DAY)
  if (days <= 0) return t('me.today')
  if (days === 1) return t('me.yesterday')
  if (days < 7) return t('me.daysAgo', { n: days })
  return new Intl.DateTimeFormat(lang.value, {
    year: day.getFullYear() === now.getFullYear() ? undefined : 'numeric',
    month: 'long',
    day: 'numeric',
  }).format(day)
}

/** 头像里显示的那个字：名称的第一个字符（按完整字符取，不拆开表情或生僻字）。 */
export function initial(name: string): string {
  const first = Array.from(name.trim())[0]
  return first ? first.toUpperCase() : ''
}

/**
 * 人物头像里的字（没有照片时显示）：中文这类不分词的名字取最后一个字（有间隔号时取间隔号之前那一段的），
 * 按空格分词的名字取前两个词的首字母。
 */
export function personInitial(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean)
  if (!words.length) return ''
  if (words.length > 1 || /^[\p{Script=Latin}\p{Script=Cyrillic}\p{Script=Greek}]/u.test(words[0] ?? '')) {
    return words
      .slice(0, 2)
      .map((word) => Array.from(word)[0] ?? '')
      .join('')
      .toUpperCase()
  }
  const chars = Array.from((words[0] ?? '').split(/[·・]/)[0] ?? '')
  return chars[chars.length - 1] ?? ''
}

/** 用户名的展示写法：前面加 @。 */
export function handle(username: string): string {
  return '@' + username
}

const GB = 1024 ** 3
const MB = 1024 ** 2

/** 文件体积：够 1 GB 的保留一位小数，其余按 MB 取整。 */
export function formatBytes(bytes: number): string {
  if (bytes >= GB) return `${(bytes / GB).toFixed(1)} GB`
  return `${Math.max(1, Math.round(bytes / MB))} MB`
}

/** 码率（传入 bps）：够 1 Mbps 的保留一位小数，其余按 kbps 取整。 */
export function formatBitrate(bps: number): string {
  if (bps >= 1_000_000) return `${(bps / 1_000_000).toFixed(1)} Mbps`
  return `${Math.max(1, Math.round(bps / 1000))} kbps`
}

// 规格与编码的写法各语言相同，不经过语言包。
const BADGES: Record<Badge, string> = {
  dv: 'Dolby Vision',
  hdr10: 'HDR10',
  hdr10plus: 'HDR10+',
  hlg: 'HLG',
  '4k': '4K',
  hd: 'HD',
  atmos: 'Dolby Atmos',
  '5.1': '5.1',
  '7.1': '7.1',
}

export function badgeLabel(badge: Badge): string {
  return BADGES[badge] ?? badge
}

/** 动态范围的写法；普通画面返回 SDR。 */
export function hdrLabel(hdr: string): string {
  if (hdr.includes('dv')) return BADGES.dv
  if (hdr.includes('hdr10plus')) return BADGES.hdr10plus
  if (hdr.includes('hdr10')) return BADGES.hdr10
  if (hdr.includes('hlg')) return BADGES.hlg
  return 'SDR'
}

const CODECS: Record<string, string> = {
  h264: 'H.264',
  hevc: 'HEVC',
  h265: 'HEVC',
  av1: 'AV1',
  vp9: 'VP9',
  vp8: 'VP8',
  mpeg4: 'MPEG-4',
  mpeg2video: 'MPEG-2',
  vc1: 'VC-1',
  aac: 'AAC',
  ac3: 'AC3',
  eac3: 'E-AC-3',
  truehd: 'TrueHD',
  dts: 'DTS',
  dca: 'DTS',
  flac: 'FLAC',
  opus: 'Opus',
  mp3: 'MP3',
  mp2: 'MP2',
  vorbis: 'Vorbis',
  alac: 'ALAC',
  subrip: 'SRT',
  srt: 'SRT',
  ass: 'ASS',
  ssa: 'SSA',
  webvtt: 'VTT',
  vtt: 'VTT',
  mov_text: 'TTXT',
  hdmv_pgs_subtitle: 'PGS',
  pgs: 'PGS',
  sup: 'PGS',
  dvd_subtitle: 'VobSub',
  dvdsub: 'VobSub',
  dvb_subtitle: 'DVB',
}

/** 编码、字幕格式、容器的常见写法；不认识的转成大写。 */
export function codecLabel(codec: string): string {
  const key = codec.toLowerCase()
  if (key.startsWith('pcm')) return 'PCM'
  return CODECS[key] ?? codec.toUpperCase()
}

/** 声道数的写法：6 → 5.1，8 → 7.1，其余写成 N.0。 */
export function channelLabel(channels: number): string {
  if (channels <= 0) return ''
  if (channels === 6) return '5.1'
  if (channels === 7) return '6.1'
  if (channels === 8) return '7.1'
  return `${channels}.0`
}

/** 语言代码在当前界面语言下的名字；认不出来时返回空字符串。 */
export function languageName(tag: string | undefined): string {
  if (!tag || tag === 'und') return ''
  try {
    return new Intl.DisplayNames([lang.value], { type: 'language' }).of(tag) ?? ''
  } catch {
    return ''
  }
}

function audioCodec(track: AudioTrack): string {
  return [codecLabel(track.codec), track.atmos ? 'Atmos' : '', channelLabel(track.channels)]
    .filter(Boolean)
    .join(' ')
}

/** 一条音轨的写法：语言（没有语言时用轨道自己的名字）+ 编码 + 声道。 */
export function audioLabel(track: AudioTrack): string {
  return join([languageName(track.language) || track.title, audioCodec(track)])
}

/** 一条字幕的写法：语言（没有语言时用轨道自己的名字）+ 格式；强制字幕另外注明。 */
export function subtitleLabel(track: SubtitleTrack): string {
  const name = languageName(track.language) || track.title
  return join([name, codecLabel(track.format), track.forced ? t('detail.forced') : undefined])
}

/** 是否展示版本卡片区：多个文件时始终展示；单文件打了明确版本标签或分段标记时同样展示。 */
export function shouldShowVersionCards(versions: readonly Version[]): boolean {
  return versions.length > 1 || versions.some((v) => Boolean(v.explicitLabel || v.partNumber))
}

/** 版本卡片的第二行：视频编码 + 主音轨。 */
export function versionCodecs(version: Version): string {
  const audio = version.audio.find((a) => a.isDefault) ?? version.audio[0]
  return join([
    version.video ? codecLabel(version.video.codec) : undefined,
    audio ? audioCodec(audio) : undefined,
  ])
}

/** 版本卡片的第三行：体积 + 码率 + 容器。 */
export function versionFile(version: Version): string {
  return join([
    version.sizeBytes ? formatBytes(version.sizeBytes) : undefined,
    version.bitrate ? formatBitrate(version.bitrate) : undefined,
    version.container ? codecLabel(version.container) : undefined,
  ])
}

/** 分辨率的写法：3840 × 2160。 */
export function resolutionLabel(video: VideoInfo): string {
  return video.width && video.height ? `${video.width} × ${video.height}` : ''
}

/** 画面规格一行：分辨率 + 编码 + 动态范围（普通画面不写）。 */
export function videoLabel(video: VideoInfo): string {
  const hdr = hdrLabel(video.hdr)
  return join([resolutionLabel(video), codecLabel(video.codec), hdr === 'SDR' ? undefined : hdr])
}

/** 第几集；一个文件含多集时写成范围。 */
export function episodeLabel(episode: Pick<Episode, 'episode' | 'episodeEnd'>): string {
  return episode.episodeEnd && episode.episodeEnd > episode.episode
    ? t('detail.epRange', { a: episode.episode, b: episode.episodeEnd })
    : t('detail.epN', { n: episode.episode })
}

/** 第几季；第 0 季是特别篇。 */
export function seasonLabel(season: number): string {
  return season === 0 ? t('detail.specials') : t('detail.seasonN', { n: season })
}

/** 由名字得到一个稳定的色相，给没有头像的人物配底色。 */
export function nameHue(name: string): number {
  let hash = 0
  for (const ch of name) hash = (hash * 31 + (ch.codePointAt(0) ?? 0)) % 360
  return hash
}

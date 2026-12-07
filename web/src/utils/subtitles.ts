import type { SubtitleTrack, Version } from '@/api/types'
import { subtitleLabel } from './format'

/** 1.0 支持经服务端烧录的图形字幕编码，与后端 internal/playback/start.go 一致。 */
const GRAPHIC_CODECS = new Set([
  'hdmv_pgs_subtitle',
  'dvd_subtitle',
  'dvb_subtitle',
  'pgssub',
  'dvdsub',
  'dvbsub',
])

/** 两种语言标签的主语言代码是否一致（忽略地区和脚本后缀，如 zh-Hans 与 zh）。 */
export function sameLanguage(a: string | undefined, b: string | undefined): boolean {
  if (!a || !b) return false
  const base = (tag: string) => tag.toLowerCase().split(/[-_]/)[0] ?? ''
  const left = base(a)
  return left !== '' && left === base(b)
}

/** 该字幕能否在播放时选用：外挂字幕始终可选；内嵌字幕中远端文本不可提取，图形字幕仅限支持的编码。 */
export function isSelectableSubtitle(track: SubtitleTrack, remote: boolean): boolean {
  if (track.external) return true
  if (remote && track.text) return false
  return track.text || GRAPHIC_CODECS.has(track.format.toLowerCase())
}

/** 取出一个版本下可以在详情页选用的字幕列表。 */
export function selectableSubtitles(version: Pick<Version, 'remote' | 'subtitles'>): SubtitleTrack[] {
  return version.subtitles.filter((track) => isSelectableSubtitle(track, version.remote))
}

/**
 * 为字幕列表生成不重名的展示选项：若多条字幕的语言与格式完全相同，
 * 追加“外挂 / 内嵌”（同一来源仍有重名时再追加序号），详情页与播放器共用。
 */
export function formatSubtitleOptions<T extends SubtitleTrack>(
  tracks: readonly T[],
  labels: { external: string; embedded: string },
): { value: string; label: string }[] {
  const entries = tracks.map((track) => ({ track, label: subtitleLabel(track) }))
  return entries.map((entry) => {
    const matches = entries.filter((other) => other.label === entry.label)
    if (matches.length < 2) return { value: entry.track.ref, label: entry.label }
    const peers = matches.filter((other) => other.track.external === entry.track.external)
    const origin = entry.track.external ? labels.external : labels.embedded
    const suffix = peers.length > 1 ? `${origin} ${peers.indexOf(entry) + 1}` : origin
    return { value: entry.track.ref, label: `${entry.label}　${suffix}` }
  })
}

/** 详情页默认高亮的版本：上次使用的版本 → 标记为默认的版本 → 第一个版本。 */
export function defaultVersion(versions: readonly Version[], lastVersionId?: number): Version | undefined {
  return (
    (lastVersionId ? versions.find((v) => v.id === lastVersionId) : undefined) ??
    versions.find((v) => v.isDefault) ??
    versions[0]
  )
}

/**
 * 详情页默认选中的字幕，与服务端播放决策（07-playback.md 第 7 节）保持一致：
 * 该条目上次的选择 → 本机播放器语言偏好（含关闭）→ 标记为默认的外挂字幕 → 关闭。
 */
export function defaultSubtitle(
  version: Pick<Version, 'id' | 'remote' | 'subtitles'>,
  lastVersionId: number | undefined,
  lastSubtitle: string | undefined,
  prefLang: string,
): string {
  const tracks = selectableSubtitles(version)
  if (!tracks.length || lastSubtitle === 'off') return 'off'
  if (lastSubtitle && lastVersionId === version.id && tracks.some((track) => track.ref === lastSubtitle)) {
    return lastSubtitle
  }
  if (prefLang === 'off') return 'off'
  if (prefLang) {
    const preferred = tracks.find((track) => sameLanguage(track.language, prefLang))
    if (preferred) return preferred.ref
  }
  const externalDefault = tracks.find((track) => track.external && track.isDefault)
  return externalDefault ? externalDefault.ref : 'off'
}

/** 读取播放页地址里的字幕参数（?sub=），只接受 off 或 e:<数字> / x:<数字>。 */
export function parseSubtitleQuery(raw: unknown): string | undefined {
  const text = Array.isArray(raw) ? raw[0] : raw
  return typeof text === 'string' && /^(?:off|[ex]:\d+)$/.test(text) ? text : undefined
}

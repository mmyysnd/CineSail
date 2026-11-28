import type Artplayer from 'artplayer'
import type { Setting } from 'artplayer'
import type { PlaybackChoice, PlaybackInfo } from '@/api/types'
import type { IconName } from '@/components/base/icons'
import { t, type MessageKey } from '@/i18n'
import { audioLabel, subtitleLabel } from '@/utils/format'

function escape(text: string): string {
  return text.replace(/[&<>"']/g, (char) => `&#${char.charCodeAt(0)};`)
}

type Entry = { id: number | string; label: string }

export function subtitleEntries(tracks: PlaybackInfo['subtitles']['tracks']): Entry[] {
  const entries = tracks
    .filter((track) => track.url || !track.text)
    .map((track) => ({ track, label: subtitleLabel(track) }))
  const group = (label: string) => entries.filter((entry) => entry.label === label)
  return entries.map((entry) => {
    const matches = group(entry.label)
    if (matches.length < 2) return { id: entry.track.ref, label: entry.label }
    const peers = matches.filter((other) => other.track.external === entry.track.external)
    const origin: MessageKey = entry.track.external ? 'pl.externalSubtitle' : 'pl.embeddedSubtitle'
    const suffix = peers.length > 1 ? `${t(origin)} ${peers.indexOf(entry) + 1}` : t(origin)
    return { id: entry.track.ref, label: `${entry.label}　${suffix}` }
  })
}

export function syncSettings(
  player: Artplayer,
  info: PlaybackInfo,
  subtitle: string,
  offset: number,
  setOffset: (value: number) => void,
  choose: (choice: PlaybackChoice) => void,
  icon: (name: IconName, size: number) => string,
  /** 打开在线搜索字幕的面板；这一次播放不能搜索时不传。 */
  searchSubtitles?: () => void,
) {
  function set(name: string, options?: Setting) {
    if (player.setting.find(name)) player.setting.remove(name)
    if (options) player.setting.add({ name, ...options })
  }
  function menu(
    name: string,
    label: string,
    glyph: IconName,
    entries: Entry[],
    selected: Entry['id'],
    field: keyof PlaybackChoice,
  ) {
    const current = entries.find((entry) => entry.id === selected)
    set(
      name,
      entries.length > 1
        ? {
            html: label,
            icon: icon(glyph, 20),
            tooltip: escape(current?.label ?? ''),
            selector: entries.map((entry) => ({
              html: escape(entry.label),
              default: entry.id === selected,
              value: entry.id,
            })),
            onSelect(item) {
              if (item.value !== selected) choose({ [field]: item.value })
              return escape(current?.label ?? '')
            },
          }
        : undefined,
    )
  }
  menu(
    'cs-subtitle',
    t('pl.subs'),
    'cc',
    [{ id: 'off', label: t('pl.off') }, ...subtitleEntries(info.subtitles.tracks)],
    subtitle,
    'subtitle',
  )
  set(
    'cs-subsearch',
    searchSubtitles
      ? {
          html: t('pl.subSearch'),
          icon: icon('search', 20),
          onClick() {
            player.setting.show = false
            searchSubtitles()
          },
        }
      : undefined,
  )
  menu(
    'cs-audio',
    t('pl.audio'),
    'wave',
    info.audio.tracks.map((track) => ({ id: track.index, label: audioLabel(track) })),
    info.audio.index,
    'audioIndex',
  )
  const qualityLabel = (id: string) =>
    id === 'auto' ? t('pl.auto') : id === 'original' ? t('pl.original') : id
  const qualities = info.qualities.filter((quality) => quality.available)
  menu(
    'cs-quality',
    t('pl.quality'),
    'layers',
    qualities.some(({ id }) => /^\d+p$/.test(id))
      ? qualities.map(({ id }) => ({ id, label: qualityLabel(id) }))
      : [],
    info.quality,
    'quality',
  )
  menu(
    'cs-version',
    t('detail.versions'),
    'film',
    info.versions.map((version, index) => ({
      id: version.id,
      label: version.label || t('pl.versionN', { n: index + 1 }),
    })),
    info.versionId,
    'versionId',
  )
  const offsetLabel = (seconds: number) => t('pl.offsetSeconds', { n: seconds > 0 ? `+${seconds}` : seconds })
  set(
    'cs-offset',
    info.subtitles.tracks.some((track) => track.ref === subtitle && track.url)
      ? {
          html: t('pl.subtitleOffset'),
          icon: icon('clock', 20),
          tooltip: offsetLabel(offset),
          range: [offset, -10, 10, 0.5],
          onChange(item) {
            const value = Number(item.range?.[0] ?? 0)
            setOffset(value)
            return offsetLabel(value)
          },
        }
      : undefined,
  )
}

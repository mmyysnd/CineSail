import type { PlaybackChoice, PlaybackInfo } from '@/api/types'
import type { IconName } from '@/components/base/icons'
import { t } from '@/i18n'
import type { Extensions, PluginSetting } from '@/plugins-host'
import { SEEK_STEPS, type SeekStep } from '@/stores/prefs'
import { audioLabel } from '@/utils/format'
import { formatSubtitleOptions } from '@/utils/subtitles'

export type Layout = 'popover' | 'side' | 'sheet'
export type PlayerPanelKind = '' | 'settings' | 'drawer'

/** 短边区分手机和平板，避免手机转横屏后按桌面布局。 */
export function panelLayout(width: number, height: number, touch: boolean): Layout {
  if (width <= 600 && width <= height) return 'sheet'
  if (touch && width > height && height <= 540 && width <= 1024) return 'side'
  return 'popover'
}

/** 只有桌面、平板上的设置使用悬浮菜单，其余面板都按抽屉处理。 */
export function isDrawer(panel: PlayerPanelKind, layout: Layout) {
  return panel === 'drawer' || (panel === 'settings' && layout !== 'popover')
}

/** 按完整热区和文字宽度排布，放不下时先留出「更多」入口，优先保留选集和画中画。 */
export function controlLayout(
  width: number,
  hit: number,
  hasEpisodes: boolean,
  canPip: boolean,
  widths: number[],
  volumeWidth = 0,
) {
  const native = (Number(hasEpisodes) + Number(canPip)) * hit
  const required = native + widths.reduce((sum, w) => sum + w, 0)
  const volume = volumeWidth > 0 && width >= volumeWidth + (required ? hit : 0)
  const available = volume ? width - volumeWidth : width
  const more = required > available
  let free = more ? available - hit : available
  const episodes = hasEpisodes && free >= hit
  if (episodes) free -= hit
  const pip = canPip && free >= hit
  if (pip) free -= hit
  let plugins = 0
  for (const w of widths) {
    if (w > free) break
    free -= w
    plugins++
  }
  return { episodes, pip, plugins, more, volume }
}

export type Aspect = 'auto' | 'fill' | '16:9' | '4:3' | '21:9'
export function aspectStyle(aspect: Aspect, width: number, height: number) {
  if (aspect === 'auto' || aspect === 'fill')
    return { objectFit: aspect === 'auto' ? 'contain' : 'cover' } as const
  const ratio = { '16:9': 16 / 9, '4:3': 4 / 3, '21:9': 21 / 9 }[aspect]
  return {
    objectFit: 'fill',
    width: Math.min(width, height * ratio) + 'px',
    height: Math.min(height, width / ratio) + 'px',
  } as const
}

interface Entry {
  id: number | string
  label: string
}

export function subtitleEntries(tracks: PlaybackInfo['subtitles']['tracks']): Entry[] {
  return formatSubtitleOptions(
    tracks.filter((track) => track.url || !track.text),
    { external: t('pl.externalSubtitle'), embedded: t('pl.embeddedSubtitle') },
  ).map((option) => ({ id: option.value, label: option.label }))
}

interface Row {
  id: string
  label: string
  icon: IconName
  value?: string
  switch?: boolean
  entries?: Entry[]
  selected?: Entry['id']
  select?: (value: Entry['id']) => void
  plugin?: PluginSetting
}

export function offsetLabel(seconds: number) {
  return t('pl.offsetSeconds', { n: seconds > 0 ? `+${seconds}` : seconds })
}

export function stepLabel(seconds: number) {
  return Math.abs(seconds) >= 60 ? t('dur.m', { m: seconds / 60 }) : t('pl.offsetSeconds', { n: seconds })
}

export function settingRows(
  info: PlaybackInfo,
  state: { subtitle: string; offset: number; rate: number; aspect: Aspect; seekStep: SeekStep },
  settings: Extensions['settings'],
  choose: (choice: PlaybackChoice) => void,
  setRate: (rate: number) => void,
  setAspect: (aspect: Aspect) => void,
  setSeekStep: (step: SeekStep) => void,
) {
  const rows: Row[] = []
  function list(
    id: string,
    label: string,
    icon: IconName,
    entries: Entry[],
    selected: Entry['id'],
    select: NonNullable<Row['select']>,
  ) {
    rows.push({
      id,
      label,
      icon,
      entries,
      selected,
      select,
      value: entries.find((entry) => entry.id === selected)?.label,
    })
  }
  const speeds = [...new Set([0.25, 0.5, 0.75, 1, 1.25, 1.5, 1.75, 2, 2.5, 3, state.rate])].sort(
    (a, b) => a - b,
  )
  list(
    'rate',
    t('pl.rate'),
    'gauge',
    speeds.map((id) => ({ id, label: t('pl.speed', { n: id }) })),
    state.rate,
    (value) => setRate(Number(value)),
  )
  if (!info.live)
    list(
      'seekStep',
      t('pl.seekStep'),
      'forward',
      SEEK_STEPS.map((id) => ({ id, label: stepLabel(id) })),
      state.seekStep,
      (value) => {
        const step = SEEK_STEPS.find((id) => id === value)
        if (step) setSeekStep(step)
      },
    )
  list(
    'aspect',
    t('pl.aspect'),
    'aspect',
    [
      { id: 'auto', label: t('pl.auto') },
      { id: 'fill', label: t('pl.fill') },
      ...['16:9', '4:3', '21:9'].map((id) => ({ id, label: id })),
    ],
    state.aspect,
    (value) => setAspect(value as Aspect),
  )

  const subtitles = subtitleEntries(info.subtitles.tracks)
  if (subtitles.length)
    list(
      'subtitle',
      t('pl.subs'),
      'cc',
      [{ id: 'off', label: t('pl.off') }, ...subtitles],
      state.subtitle,
      (value) => choose({ subtitle: String(value) }),
    )
  if (info.subtitleSearch) rows.push({ id: 'search', icon: 'search', label: t('pl.subSearch') })
  if (
    !info.subtitles.burned &&
    info.subtitles.tracks.some((track) => track.ref === state.subtitle && track.url)
  )
    rows.push({
      id: 'offset',
      icon: 'clock',
      label: t('pl.subtitleOffset'),
      value: offsetLabel(state.offset),
    })
  if (info.audio.tracks.length > 1)
    list(
      'audio',
      t('pl.audio'),
      'wave',
      info.audio.tracks.map((track) => ({ id: track.index, label: audioLabel(track) })),
      info.audio.index,
      (value) => choose({ audioIndex: Number(value) }),
    )
  const qualities = info.qualities.filter((quality) => quality.available)
  if (qualities.length > 1 && qualities.some(({ id }) => /^\d+p$/.test(id)))
    list(
      'quality',
      t('pl.quality'),
      'layers',
      qualities.map(({ id }) => ({
        id,
        label: id === 'auto' ? t('pl.auto') : id === 'original' ? t('pl.original') : id,
      })),
      info.quality,
      (value) => choose({ quality: String(value) }),
    )
  if (info.versions.length > 1)
    list(
      'version',
      t('detail.versions'),
      'film',
      info.versions.map((v, i) => ({ id: v.id, label: v.label || t('pl.versionN', { n: i + 1 }) })),
      info.versionId,
      (value) => choose({ versionId: Number(value) }),
    )
  for (const [id, plugin] of settings) {
    if (plugin.type === 'switch')
      rows.push({ id, label: plugin.label, icon: 'blocks', switch: plugin.value === true, plugin })
    else
      list(
        id,
        plugin.label,
        'blocks',
        (plugin.options ?? []).map((option) => ({ id: option.value, label: option.label })),
        String(plugin.value),
        (value) => plugin.onChange(String(value)),
      )
  }
  return rows
}

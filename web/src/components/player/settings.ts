import Artplayer from 'artplayer'
import type { Setting } from 'artplayer'
import type { PlaybackChoice, PlaybackInfo } from '@/api/types'
import type { IconName } from '@/components/base/icons'
import { t, type MessageKey } from '@/i18n'
import { audioLabel, subtitleLabel } from '@/utils/format'

/** 默认单行高度（像素），与 player.css 里的 .art-setting-item 一致。 */
export const SETTING_ITEM_HEIGHT = 42

interface SettingHeightInput {
  panelHeight: number
  paddingY: number
  borderY: number
  maxHeight: number
}

/** 计算设置面板应写入的明确像素高度及是否需要纵向滚动。 */
export function settingHeight({ panelHeight, paddingY, borderY, maxHeight }: SettingHeightInput): {
  height: number
  overflow: boolean
} {
  const contentHeight = Math.ceil(Math.max(0, panelHeight) + Math.max(0, paddingY) + Math.max(0, borderY))
  const cap = Number.isFinite(maxHeight) && maxHeight > 0 ? maxHeight : Number.POSITIVE_INFINITY
  const overflow = contentHeight > cap
  return { height: overflow ? cap : contentHeight, overflow }
}

function px(value: string, fallback = 0): number {
  const text = value.trim()
  const parsed = text.endsWith('px') ? Number.parseFloat(text) : Number.NaN
  return Number.isFinite(parsed) ? parsed : fallback
}

function resolveMaxHeight(
  player: HTMLElement,
  playerStyle: CSSStyleDeclaration,
  settingStyle: CSSStyleDeclaration,
  padding: number,
): number {
  const computed = px(settingStyle.maxHeight)
  if (computed > 0) return computed
  const limit = px(playerStyle.getPropertyValue('--art-settings-max-height')) || 360
  if (player.clientHeight <= 0) return limit
  const available = player.clientHeight - px(settingStyle.bottom, 72) - padding
  return Math.max(0, Math.min(limit, available))
}

function alignSettingHorizontally(
  player: Artplayer,
  control: HTMLElement,
  width: number,
  padding: number,
): void {
  const { $player, $setting } = player.template
  if (!player.isRotate && !$player.classList.contains('art-mobile')) {
    const controlRect = control.getBoundingClientRect()
    const playerRect = $player.getBoundingClientRect()
    const left = controlRect.left - playerRect.left + controlRect.width / 2 - width / 2
    if (left + width <= playerRect.width - padding) {
      $setting.style.left = `${Math.max(padding, left)}px`
      $setting.style.right = 'auto'
      return
    }
  }
  $setting.style.left = ''
  $setting.style.right = ''
}

type ResizableSetting = Artplayer['setting'] & { resize: () => void }

/**
 * 接管 Artplayer 设置面板的尺寸计算：统一各级菜单宽度，并按当前面板的真实高度写入明确像素值，
 * 在不截断、未超上限不出滚动条的前提下让 Chrome / Firefox / Safari 都能平滑过渡高度。
 */
export function attachSettingLayout(player: Artplayer): void {
  const setting = player.setting as ResizableSetting
  const { $player, $setting } = player.template
  let lastPanel: Element | null = null

  const resize = () => {
    const control = player.controls.setting
    if (!control || !setting.show) return

    const width = Artplayer.SETTING_WIDTH
    const playerStyle = getComputedStyle($player)
    const padding = px(playerStyle.getPropertyValue('--art-padding'), 14)
    $setting.style.width = `${width}px`

    const panel = $setting.querySelector<HTMLElement>('.art-setting-panel.art-current')
    if (panel) {
      if (lastPanel && lastPanel !== panel) $setting.scrollTop = 0
      lastPanel = panel

      const settingStyle = getComputedStyle($setting)
      const rect = panel.getBoundingClientRect()
      const { height, overflow } = settingHeight({
        panelHeight: Math.max(
          panel.scrollHeight,
          panel.offsetHeight,
          player.isRotate ? rect.width : rect.height,
        ),
        paddingY: px(settingStyle.paddingTop) + px(settingStyle.paddingBottom),
        borderY: px(settingStyle.borderTopWidth) + px(settingStyle.borderBottomWidth),
        maxHeight: resolveMaxHeight($player, playerStyle, settingStyle, padding),
      })
      $setting.style.overflowY = overflow ? 'auto' : 'hidden'
      $setting.style.height = `${height}px`
    }

    alignSettingHorizontally(player, control, width, padding)
  }

  setting.resize = resize
  player.on('setting', (show: boolean) => {
    if (show) {
      resize()
      return
    }
    lastPanel = null
    $setting.scrollTop = 0
    $setting.style.height = ''
    $setting.style.overflowY = ''
  })
}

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

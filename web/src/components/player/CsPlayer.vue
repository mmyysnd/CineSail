<script setup lang="ts">
import Artplayer from 'artplayer'
import { onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { fillIcons, strokeIcons, type IconName } from '@/components/base/icons'
import { lang, t } from '@/i18n'

/** 要播放的流。key 变了就换流（同一个播放器实例，全屏状态不丢）。 */
export interface PlayerSource {
  key: string
  url: string
  startSeconds: number
  poster?: string
}

/** 一条可以直接显示的文本字幕。 */
export interface PlayerSubtitle {
  ref: string
  label: string
  url: string
}

const props = defineProps<{
  source: PlayerSource
  subtitles: PlayerSubtitle[]
  /** 选中的字幕（ref），off 表示关闭。 */
  subtitle: string
  hasNext: boolean
  hasEpisodes: boolean
  volume: number
  muted: boolean
  rate: number
}>()

const emit = defineEmits<{
  /** 可以播放了：给出时长（秒，量不到时为 0）。 */
  ready: [duration: number]
  /** <video> 报错：code 是 MediaError 的代码（2 网络、3 解码、4 格式或地址不可用）。 */
  failure: [code: number]
  play: []
  pause: []
  seeked: []
  ended: []
  subtitle: [ref: string]
  volume: [volume: number, muted: boolean]
  rate: [rate: number]
  next: []
  episodes: []
  /** 不在全屏时按了 Esc。 */
  escape: []
}>()

const stage = ref<HTMLDivElement | null>(null)
/** 顶部栏所在的层：随控制栏一起显隐。 */
const topHost = shallowRef<HTMLElement | null>(null)
/** 播放器本体：浮在画面上的面板放进这里，全屏时也看得到。 */
const playerHost = shallowRef<HTMLElement | null>(null)
let art: Artplayer | undefined

// 快退、快进一次 10 秒；出错后不自行重连，交给外层决定怎么办。
Artplayer.SEEK_STEP = 10
Artplayer.RECONNECT_TIME_MAX = 0

function icon(name: IconName, size: number): string {
  const head = `<svg width="${size}" height="${size}" viewBox="0 0 24 24" aria-hidden="true"`
  if (name in fillIcons)
    return `${head} fill="currentColor">${fillIcons[name as keyof typeof fillIcons]}</svg>`
  const stroke =
    'fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"'
  return `${head} ${stroke}>${strokeIcons[name as keyof typeof strokeIcons]}</svg>`
}

function escapeHtml(text: string): string {
  return text.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)
}

// ── 字幕
function applySubtitle(ref: string) {
  if (!art) return
  const track = props.subtitles.find((s) => s.ref === ref)
  if (!track) {
    art.subtitle.show = false
    return
  }
  art.subtitle.show = true
  // 字幕由本站转换：已经去掉标签并转义过，这里不再转义一次。
  void art.subtitle.switch(track.url, { type: 'vtt', escape: false }).catch(() => undefined)
}

interface SubtitleChoice {
  html: string
  ref: string
  default: boolean
}

function syncSubtitleSetting() {
  if (!art) return
  if (art.setting.find('cs-subtitle')) art.setting.remove('cs-subtitle')
  if (!props.subtitles.length) return
  const current = props.subtitles.find((s) => s.ref === props.subtitle)
  const choices: SubtitleChoice[] = [
    { html: escapeHtml(t('pl.off')), ref: 'off', default: !current },
    ...props.subtitles.map((s) => ({
      html: escapeHtml(s.label),
      ref: s.ref,
      default: s.ref === current?.ref,
    })),
  ]
  art.setting.add({
    name: 'cs-subtitle',
    html: escapeHtml(t('pl.subs')),
    icon: icon('cc', 20),
    tooltip: escapeHtml(current?.label ?? t('pl.off')),
    selector: choices,
    onSelect(item) {
      const choice = item as unknown as SubtitleChoice
      applySubtitle(choice.ref)
      emit('subtitle', choice.ref)
      return choice.html
    },
  })
}

// ── 控制栏上的"下一集"与"选集"
function syncControls() {
  if (!art) return
  const want = [
    {
      name: 'cs-next',
      on: props.hasNext,
      position: 'left',
      index: 11,
      glyph: 'next',
      tip: t('pl.next'),
      event: 'next',
    },
    {
      name: 'cs-episodes',
      on: props.hasEpisodes,
      position: 'right',
      index: 5,
      glyph: 'list',
      tip: t('pl.episodes'),
      event: 'episodes',
    },
  ] as const
  for (const control of want) {
    const exists = Boolean(art.controls[control.name])
    if (exists && !control.on) art.controls.remove(control.name)
    if (!exists && control.on)
      art.controls.add({
        name: control.name,
        position: control.position,
        index: control.index,
        html: icon(control.glyph, 22),
        tooltip: control.tip,
        click: () => (control.event === 'next' ? emit('next') : emit('episodes')),
      })
  }
}

/** 换流之后：跳到起始位置并开始播放。 */
function begin(start: number) {
  if (!art) return
  if (start > 0) art.currentTime = start
  art.playbackRate = props.rate
  void art.play().catch(() => undefined)
}

function onKey(event: KeyboardEvent) {
  if (!art || event.ctrlKey || event.metaKey || event.altKey) return
  const target = event.target as HTMLElement | null
  if (target && /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName)) return
  switch (event.key.toLowerCase()) {
    case 'f':
      art.fullscreen = !art.fullscreen
      break
    case 'm':
      art.muted = !art.muted
      break
    case 'n':
      if (props.hasNext) emit('next')
      break
    case 'escape':
      // 全屏时浏览器自己退出全屏，这里收不到；收到了说明不在全屏。
      if (!art.fullscreen) emit('escape')
      break
    default:
      return
  }
  event.preventDefault()
}

onMounted(() => {
  if (!stage.value) return
  const top = document.createElement('div')
  const accent = getComputedStyle(stage.value).getPropertyValue('--accent').trim()
  const current = props.subtitles.find((s) => s.ref === props.subtitle)
  art = new Artplayer({
    container: stage.value,
    url: props.source.url,
    poster: props.source.poster ?? '',
    theme: accent,
    lang: lang.value === 'zh-CN' ? 'zh-cn' : 'en',
    volume: props.volume,
    muted: props.muted,
    autoplay: true,
    pip: true,
    setting: true,
    playbackRate: true,
    aspectRatio: true,
    fullscreen: true,
    fullscreenWeb: false,
    hotkey: true,
    miniProgressBar: true,
    mutex: true,
    backdrop: true,
    playsInline: true,
    autoOrientation: true,
    lock: true,
    fastForward: true,
    gesture: true,
    autoMini: false,
    subtitle: current ? { url: current.url, type: 'vtt', encoding: 'utf-8', escape: false, style: {} } : {},
    icons: {
      play: icon('play', 24),
      pause: icon('pause', 24),
      volume: icon('volume', 22),
      volumeClose: icon('mute', 22),
      setting: icon('sliders', 22),
      fullscreenOn: icon('expand', 22),
      fullscreenOff: icon('shrink', 22),
      pip: icon('pip', 22),
      state: `<span class="pl-state">${icon('play', 34)}</span>`,
      loading: '<div class="spin"></div>',
      check: icon('check', 18),
      arrowLeft: icon('chevL', 18),
      arrowRight: icon('chevR', 18),
      lock: icon('lock', 20),
      unlock: icon('unlock', 20),
      playbackRate: icon('gauge', 20),
      aspectRatio: icon('expand', 20),
      config: icon('sliders', 20),
    },
    layers: [{ name: 'top', html: top, style: { position: 'absolute', inset: '0 0 auto 0' } }],
  })
  const player = art
  topHost.value = top
  playerHost.value = player.template.$player
  // 整个页面就是播放器：不用先点一下，快捷键就能用。
  const focus = () => {
    ;(player as unknown as { isFocus: boolean }).isFocus = true
  }
  focus()
  player.on('blur', focus)

  player.on('ready', () => {
    syncSubtitleSetting()
    syncControls()
    begin(props.source.startSeconds)
    emit('ready', Number.isFinite(player.duration) ? player.duration : 0)
  })
  player.on('error', () => emit('failure', player.video.error?.code ?? 0))
  player.on('video:play', () => emit('play'))
  player.on('video:pause', () => emit('pause'))
  player.on('video:seeked', () => emit('seeked'))
  player.on('video:ended', () => emit('ended'))
  player.on('video:volumechange', () => emit('volume', player.volume, player.muted))
  player.on('video:ratechange', () => emit('rate', player.playbackRate))
  document.addEventListener('keydown', onKey)
})

watch(
  () => props.source.key,
  async () => {
    if (!art) return
    const player = art
    const source = props.source
    player.template.$player.classList.remove('art-error')
    player.mask.show = false
    try {
      await player.switchUrl(source.url)
    } catch {
      // 出错由 error 事件报告。
      return
    }
    if (art !== player || props.source.key !== source.key) return
    player.poster = source.poster ?? ''
    syncSubtitleSetting()
    syncControls()
    applySubtitle(props.subtitle)
    begin(source.startSeconds)
    emit('ready', Number.isFinite(player.duration) ? player.duration : 0)
  },
)
watch(() => [props.hasNext, props.hasEpisodes], syncControls)

onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKey)
  topHost.value = null
  playerHost.value = null
  try {
    art?.destroy(false)
  } catch {
    // 播放器还没建好就离开了。
  }
  art = undefined
})

defineExpose({
  /** 当前位置（秒）。 */
  position: () => art?.currentTime ?? 0,
  /** 时长（秒）；量不到时为 0。 */
  duration: () => (art && Number.isFinite(art.duration) ? art.duration : 0),
  paused: () => !art?.playing,
  seek(seconds: number) {
    if (art) art.currentTime = seconds
  },
  pause: () => art?.pause(),
  exitFullscreen() {
    if (art?.fullscreen) art.fullscreen = false
  },
})
</script>

<template>
  <div ref="stage" class="pl-stage" />
  <Teleport v-if="topHost" :to="topHost"><slot name="top" /></Teleport>
  <Teleport v-if="playerHost" :to="playerHost"><slot name="overlay" /></Teleport>
</template>

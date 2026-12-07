<script setup lang="ts">
import Artplayer from 'artplayer'
import { onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import type { PlaybackChoice, PlaybackInfo } from '@/api/types'
import { fillIcons, strokeIcons, type IconName } from '@/components/base/icons'
import { lang, t } from '@/i18n'
import { attachPlayer } from '@/plugins-host'
import { mountCaptions } from './captions'
import { attachSettingLayout, SETTING_ITEM_HEIGHT, syncSettings } from './settings'
import { mountStream, type PlayerSource, type StreamFailure } from './stream'

const props = defineProps<{
  source: PlayerSource
  info: PlaybackInfo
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
  failure: [failure: StreamFailure]
  play: []
  pause: []
  seeked: []
  ended: []
  choice: [choice: PlaybackChoice]
  volume: [volume: number, muted: boolean]
  rate: [rate: number]
  next: []
  episodes: []
  /** 在设置面板里点了“在线搜索字幕”。 */
  subtitleSearch: []
  /** 不在全屏时按了 Esc。 */
  escape: []
}>()

const stage = ref<HTMLDivElement | null>(null)
/** 顶部栏所在的层：随控制栏一起显隐。 */
const topHost = shallowRef<HTMLElement | null>(null)
/** 播放器本体：浮在画面上的面板放进这里，全屏时也看得到。 */
const playerHost = shallowRef<HTMLElement | null>(null)
let art: Artplayer | undefined
let release: (() => void) | undefined
let captions: ReturnType<typeof mountCaptions> | undefined
let activeKey = ''
let readyKey = ''
let offset = 0
const loadingSubs = ref(false)
const overlayNote = ref('')
let noteTimer: number | undefined

// 快退、快进一次 10 秒；出错后不自行重连，交给外层决定怎么办。
// 内置子菜单（播放速度、画面比例）与主菜单同宽，行高与样式一致。
Artplayer.SEEK_STEP = 10
Artplayer.RECONNECT_TIME_MAX = 0
Artplayer.SETTING_ITEM_WIDTH = Artplayer.SETTING_WIDTH
Artplayer.SETTING_ITEM_HEIGHT = SETTING_ITEM_HEIGHT

function icon(name: IconName, size: number): string {
  const head = `<svg width="${size}" height="${size}" viewBox="0 0 24 24" aria-hidden="true"`
  if (name in fillIcons)
    return `${head} fill="currentColor">${fillIcons[name as keyof typeof fillIcons]}</svg>`
  const stroke =
    'fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"'
  return `${head} ${stroke}>${strokeIcons[name as keyof typeof strokeIcons]}</svg>`
}

function refreshMenus() {
  if (art)
    syncSettings(
      art,
      props.info,
      props.subtitle,
      offset,
      (value) => {
        offset = value
        captions?.setOffset(value)
      },
      (choice) => emit('choice', choice),
      icon,
      props.info.subtitleSearch ? () => emit('subtitleSearch') : undefined,
    )
}

// ── 插件：每开始播放一个视频交给它们一次；换下一个或离开时收回它们加的全部东西
let detachPlugins: (() => void) | undefined
let pluginItem = 0

function syncPlugins() {
  if (!art || pluginItem === props.info.item.id) return
  detachPlugins?.()
  pluginItem = props.info.item.id
  detachPlugins = attachPlayer({ art, info: () => props.info, notice })
}

function releasePlugins() {
  detachPlugins?.()
  detachPlugins = undefined
  pluginItem = 0
}

function applySubtitle() {
  captions?.close()
  captions = undefined
  loadingSubs.value = false
  const track = props.info.subtitles.tracks.find((entry) => entry.ref === props.subtitle)
  if (!art || !track?.url || props.info.subtitles.burned) return
  loadingSubs.value = true
  art.subtitle.show = true
  captions = mountCaptions(art.video, art.template.$subtitle, track.url, offset, (ok) => {
    loadingSubs.value = false
    if (!ok) notice(t('pl.subtitleFailed'))
  })
}

function notice(text: string) {
  overlayNote.value = text
  window.clearTimeout(noteTimer)
  noteTimer = window.setTimeout(() => (overlayNote.value = ''), 3200)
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
  art = new Artplayer({
    container: stage.value,
    url: props.source.url,
    type: 'cinesail',
    customType: {
      cinesail(video, url) {
        const source = props.source
        if (!art || url !== source.url) return
        release?.()
        activeKey = source.key
        release = mountStream(video, source, (failure) => {
          if (activeKey === source.key) emit('failure', failure)
        })
      },
    },
    poster: props.source.poster ?? '',
    theme: accent,
    lang: lang.value === 'zh-CN' ? 'zh-cn' : 'en',
    volume: props.volume,
    muted: props.muted,
    autoplay: false,
    isLive: props.source.live,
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
  attachSettingLayout(player)
  // 右键菜单里不放播放器库自带的版本信息一项。手机上没有右键菜单，这一项本来就不存在。
  if (player.contextmenu.version) player.contextmenu.remove('version')
  // 整个页面就是播放器：不用先点一下，快捷键就能用。
  const focus = () => {
    ;(player as unknown as { isFocus: boolean }).isFocus = true
  }
  focus()
  player.on('blur', focus)

  player.on('video:loadedmetadata', () => {
    const { key, startSeconds, live } = props.source
    if (activeKey !== key || !startSeconds || live) return
    player.currentTime = Number.isFinite(player.duration)
      ? Math.min(startSeconds, player.duration)
      : startSeconds
  })
  player.on('video:canplay', () => {
    const source = props.source
    if (activeKey !== source.key || readyKey === source.key) return
    readyKey = source.key
    refreshMenus()
    syncControls()
    syncPlugins()
    applySubtitle()
    player.playbackRate = props.rate
    if (!source.paused) void player.play().catch(() => undefined)
    emit('ready', Number.isFinite(player.duration) ? player.duration : 0)
  })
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
  () => {
    if (!art) return
    const player = art
    const source = props.source
    release?.()
    release = undefined
    activeKey = ''
    readyKey = ''
    player.pause()
    player.template.$player.classList.remove('art-error')
    player.mask.show = false
    player.poster = source.poster ?? ''
    player.url = source.url
  },
)
watch(() => [props.hasNext, props.hasEpisodes], syncControls)
watch(
  () => [props.info, props.subtitle],
  () => {
    refreshMenus()
    if (readyKey === props.source.key) applySubtitle()
  },
)
watch(
  () => props.info.item.id,
  () => {
    offset = 0
    releasePlugins()
  },
)

onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKey)
  window.clearTimeout(noteTimer)
  releasePlugins()
  release?.()
  captions?.close()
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
  refreshMenus,
  notice,
  /** 当前位置（秒）。 */
  position: () => art?.currentTime ?? 0,
  /** 时长（秒）；量不到时为 0。 */
  duration: () => (art && Number.isFinite(art.duration) ? art.duration : 0),
  paused: () => art?.video.paused ?? true,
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
  <Teleport v-if="playerHost" :to="playerHost">
    <div v-if="loadingSubs || overlayNote" class="pl-resume glass" role="status">
      {{ loadingSubs ? t('pl.subtitleLoading') : overlayNote }}
    </div>
    <slot name="overlay" :show-tip="!loadingSubs && !overlayNote" />
  </Teleport>
</template>

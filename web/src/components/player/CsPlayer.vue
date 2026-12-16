<script setup lang="ts">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  shallowRef,
  toRef,
  watch,
  type ObjectDirective,
} from 'vue'
import type { PlaybackChoice, PlaybackInfo } from '@/api/types'
import Icon from '@/components/base/Icon.vue'
import IconBtn from '@/components/base/IconBtn.vue'
import { t } from '@/i18n'
import { attachPlayer, createExtensions } from '@/plugins-host'
import type { SeekStep } from '@/stores/prefs'
import { mountCaptions } from './captions'
import { useDisplay } from './display'
import { bufferedRanges, changeVolume, finiteDuration, openSource, play, seek } from './media'
import PlayerControls from './PlayerControls.vue'
import PlayerSettings from './PlayerSettings.vue'
import { aspectStyle, type Aspect } from './settings'
import type { PlayerSource, StreamFailure } from './stream'
import { useInput } from './useInput'

const seekStep = defineModel<SeekStep>('seekStep', { required: true })
const props = defineProps<{
  fullscreenRoot: HTMLElement | null
  source: PlayerSource
  info: PlaybackInfo
  subtitle: string
  hasNext: boolean
  hasEpisodes: boolean
  panelOpen: boolean
  volume: number
  muted: boolean
  rate: number
}>()

const emit = defineEmits<{
  ready: [duration: number]
  reveal: [key: string]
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
  subtitleSearch: []
  closePanel: []
  escape: []
}>()

const stage = ref<HTMLElement | null>(null)
const video = ref<HTMLVideoElement | null>(null)
const captionLayer = ref<HTMLElement | null>(null)
const paused = ref(true)
const ready = ref(false)
const waiting = ref(true)
const time = ref(0)
const duration = ref(0)
const buffered = shallowRef<ReturnType<typeof bufferedRanges>>([])
const settings = ref(false)
const more = ref(false)
const panel = computed(() => (props.panelOpen || more.value ? 'drawer' : settings.value ? 'settings' : ''))
const aspect = ref<Aspect>('auto')
const offset = ref(0)
const canAdjustVolume = ref(true)
const loadingSubs = ref(false)
const overlayNote = ref('')
let noteTimer: ReturnType<typeof setTimeout>
let release: (() => void) | undefined
let captions: ReturnType<typeof mountCaptions> | undefined
const extensions = createExtensions()
let detach: (() => void) | undefined

function notice(text: string) {
  overlayNote.value = text
  clearTimeout(noteTimer)
  noteTimer = setTimeout(() => (overlayNote.value = ''), 3200)
}

const { fullscreen, canPip, pip, togglePip, exitFullscreen, toggleFullscreen } = useDisplay(
  toRef(props, 'fullscreenRoot'),
  video,
  notice,
)
const {
  width,
  height,
  brightness,
  layout,
  drawer,
  hud,
  locked,
  touchWide,
  visible,
  awake,
  hovering,
  focusing,
  dragging,
  focus,
  down,
  move,
  up,
  activity,
  inputType,
  reset,
  toggleLock,
  wake,
} = useInput({
  video,
  stage,
  fullscreen,
  paused,
  panel,
  live: () => props.source.live,
  seekStep: () => seekStep.value,
  togglePlay,
  toggleFullscreen,
  toggleMute,
  setVolume,
  seek: jump,
  next: () => {
    if (props.hasNext) emit('next')
  },
  escape: () => emit('escape'),
})
const picture = computed(() => ({
  ...aspectStyle(aspect.value, width.value, height.value),
  filter: brightness.value < 1 ? `brightness(${brightness.value})` : undefined,
}))

const beside = computed(() => (layout.value === 'sheet' ? '' : panel.value))
const captionWrap = ref('')
watch(beside, async (side, _, onCleanup) => {
  // 收起时先移回画面中央，再放宽换行范围，避免长字幕的行首滑出屏幕。
  if (!side && layout.value !== 'sheet') {
    let cancelled = false
    onCleanup(() => (cancelled = true))
    await nextTick()
    const motion = captionLayer.value?.getAnimations() ?? []
    await Promise.allSettled(motion.map((animation) => animation.finished))
    if (cancelled) return
  }
  captionWrap.value = side
})

function jump(seconds: number) {
  if (video.value && ready.value) seek(video.value, seconds, props.source.live)
}
function togglePlay() {
  const el = video.value
  if (!el || !ready.value) return
  if (el.paused) play(el)
  else el.pause()
  wake()
}
function toggleMute() {
  const el = video.value!
  if (!el.volume) setVolume(0.7)
  else el.muted = !el.muted
}
function setVolume(value: number) {
  const el = video.value!
  if (!canAdjustVolume.value || !changeVolume(el, value)) {
    canAdjustVolume.value = false
    return false
  }
  el.muted = value === 0
  return true
}
function syncVolume() {
  const el = video.value
  if (!el) return
  emit('volume', canAdjustVolume.value ? el.volume : props.volume, el.muted)
}
function setRate(rate: number) {
  video.value!.playbackRate = rate
  // 只有主动选择写入偏好。换源和长按同样会触发原生 ratechange。
  emit('rate', rate)
}
function syncTime() {
  // load() 在销毁时也会异步派发最后一次 timeupdate。
  const el = video.value
  if (!el) return
  time.value = el.currentTime
  duration.value = finiteDuration(el)
  if (!props.source.live) buffered.value = bufferedRanges(el.buffered, duration.value)
}
function onSeeked() {
  syncTime()
  if (ready.value) emit('seeked')
}
function syncPlayback() {
  const el = video.value
  // 解码失败有时会触发浏览器自己的暂停，降级时应保留出错前的意图。
  if (!el || el.error) return
  paused.value = el.paused
  if (!ready.value) return
  if (el.paused) {
    waiting.value = false
    emit('pause')
  } else emit('play')
}
function applySubtitle() {
  captions?.close()
  captions = undefined
  loadingSubs.value = false
  const track = props.info.subtitles.tracks.find((entry) => entry.ref === props.subtitle)
  if (!ready.value || !track?.url || props.info.subtitles.burned) return
  loadingSubs.value = true
  captions = mountCaptions(video.value!, captionLayer.value!, track.url, offset.value, (ok) => {
    loadingSubs.value = false
    if (!ok) notice(t('pl.subtitleFailed'))
  })
}
function closeMenus() {
  settings.value = false
  more.value = false
}
function closePanel() {
  if (props.panelOpen) emit('closePanel')
  else closeMenus()
}

// 等选集或字幕搜索接管后再关闭原菜单，切换期间控件显隐和焦点保持连续。
watch(
  () => props.panelOpen,
  (open) => {
    if (open) closeMenus()
  },
)

function load() {
  const el = video.value!
  reset()
  closeMenus()
  paused.value = waiting.value = true
  ready.value = false
  time.value = duration.value = 0
  buffered.value = []
  applySubtitle()
  release?.()
  const source = props.source
  release = openSource(
    el,
    source,
    props.rate,
    () => {
      ready.value = true
      waiting.value = false
      syncTime()
      if (!detach) {
        detach = attachPlayer({
          video: el,
          extensions,
          fullscreen,
          controls: visible,
          info: () => props.info,
          notice,
        }).detach
      }
      applySubtitle()
      emit('ready', duration.value)
    },
    (error) => {
      if (props.source.key === source.key) emit('failure', error)
    },
    () => emit('reveal', source.key),
  )
}

// 插件拥有浮层元素，Vue 管理宿主壳、层叠、交互权限与生命周期。
function placeLayer(host: HTMLElement, element: HTMLElement) {
  if (host.firstChild !== element) host.replaceChildren(element)
}
const vLayer: ObjectDirective<HTMLElement, HTMLElement> = {
  mounted: (el, binding) => placeLayer(el, binding.value),
  updated: (el, binding) => placeLayer(el, binding.value),
}

watch(
  () => props.info.item.id,
  () => {
    detach?.()
    detach = undefined
    offset.value = 0
    overlayNote.value = ''
    if (locked.value) toggleLock()
  },
)
watch(() => props.source.key, load)
watch([() => props.info, () => props.subtitle], () => {
  if (ready.value) applySubtitle()
})
watch(offset, (value) => captions?.setOffset(value))

onMounted(() => {
  const el = video.value!
  canAdjustVolume.value = changeVolume(el, props.volume)
  el.muted = props.muted
  load()
})

onBeforeUnmount(() => {
  ready.value = false
  clearTimeout(noteTimer)
  detach?.()
  captions?.close()
  release?.()
})

defineExpose({
  notice,
  position: () => video.value?.currentTime ?? 0,
  duration: () => duration.value,
  paused: () => (video.value?.error ? paused.value : (video.value?.paused ?? true)),
  seek: jump,
  pause: () => video.value?.pause(),
  exitFullscreen,
})
</script>

<template>
  <div
    ref="stage"
    class="pl-stage"
    data-theme="dark"
    :data-layout="layout"
    :class="{ 'pl-idle': !visible }"
    @pointermove="activity"
    @pointerdown.capture="inputType"
    @pointerleave="hovering = false"
    @focusin="focus"
    @focusout="focusing = false"
    @contextmenu.prevent
  >
    <video
      ref="video"
      :style="picture"
      :poster="source.poster"
      playsinline
      preload="auto"
      @timeupdate="syncTime"
      @progress="syncTime"
      @durationchange="syncTime"
      @play="syncPlayback"
      @pause="syncPlayback"
      @waiting="waiting = true"
      @playing="waiting = false"
      @canplay="waiting = false"
      @volumechange="syncVolume"
      @ended="emit('ended')"
      @seeked="onSeeked"
    />
    <div class="pl-surface" @pointerdown="down" @pointermove="move" @pointerup="up" @pointercancel="reset" />
    <div ref="captionLayer" class="pl-captions" :data-wrap="captionWrap" :class="{ aside: beside }" />
    <div
      v-for="[name, layer] in extensions.layers"
      :key="name"
      v-layer="layer.element"
      class="pl-plugin"
      :class="{ interactive: layer.interactive }"
      :inert="locked || !layer.interactive"
    />

    <Transition name="pl-feedback">
      <div v-if="hud" class="pl-hud" role="status">
        <Icon :name="hud.icon" :size="23" />{{ hud.text }}<small v-if="hud.detail">{{ hud.detail }}</small>
      </div>
      <div v-else-if="waiting" class="pl-buffer" role="status" :aria-label="t('state.loading')">
        <div class="spin" />
      </div>
      <div v-else-if="paused && !locked && !panel && !dragging" class="pl-state">
        <Icon name="play" :size="34" />
      </div>
    </Transition>

    <div class="pl-top" :inert="!visible">
      <slot name="top" />
    </div>
    <PlayerControls
      v-model:more="more"
      :visible="visible"
      :paused="paused"
      :has-next="hasNext"
      :has-episodes="hasEpisodes"
      :live="source.live"
      :source-key="source.key"
      :time="time"
      :duration="duration"
      :buffered="buffered"
      :volume="volume"
      :muted="muted || volume === 0"
      :can-adjust-volume="canAdjustVolume"
      :fullscreen="fullscreen"
      :pip="pip"
      :can-pip="canPip"
      :controls="extensions.controls"
      :settings="settings"
      @play="togglePlay"
      @next="emit('next')"
      @seek="jump"
      @dragging="dragging = $event"
      @mute="toggleMute"
      @volume="setVolume"
      @episodes="emit('episodes')"
      @settings="settings = true"
      @fullscreen="toggleFullscreen"
      @pip="togglePip"
    />
    <IconBtn
      v-if="touchWide && (visible || (locked && awake))"
      class="pl-lock"
      glassy
      :icon="locked ? 'unlock' : 'lock'"
      :label="t(locked ? 'pl.unlock' : 'pl.lock')"
      @touchend.prevent="toggleLock"
      @click="toggleLock"
    />

    <div v-if="loadingSubs || overlayNote" class="pl-resume glass" role="status">
      {{ loadingSubs ? t('pl.subtitleLoading') : overlayNote }}
    </div>
    <div class="pl-dismiss" :class="{ open: panel, shaded: drawer }" @click="closePanel" />
    <PlayerSettings
      :open="settings"
      :seek-step="seekStep"
      :info="info"
      :rate="rate"
      :aspect="aspect"
      :subtitle="subtitle"
      :offset="offset"
      :settings="extensions.settings"
      @close="closePanel"
      @search="emit('subtitleSearch')"
      @choice="emit('choice', $event)"
      @rate="setRate"
      @seek-step="seekStep = $event"
      @aspect="aspect = $event"
      @offset="offset = $event"
    />
    <slot name="overlay" :show-tip="!locked && !loadingSubs && !overlayNote" />
  </div>
</template>

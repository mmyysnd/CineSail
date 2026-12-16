import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue'
import type { IconName } from '@/components/base/icons'
import { t } from '@/i18n'
import { clock } from '@/utils/playback'
import { createGestures } from './gestures'
import { isDrawer, panelLayout, stepLabel, type PlayerPanelKind } from './settings'

interface InputOptions {
  video: Ref<HTMLVideoElement | null>
  stage: Ref<HTMLElement | null>
  fullscreen: Ref<boolean>
  paused: Ref<boolean>
  panel: Ref<PlayerPanelKind>
  live: () => boolean
  seekStep: () => number
  togglePlay(): void
  toggleFullscreen(): void
  toggleMute(): void
  setVolume(level: number): boolean
  seek(seconds: number): void
  next(): void
  escape(): void
}

export function useInput(options: InputOptions) {
  const { stage, video, fullscreen, paused, panel } = options
  const width = ref(window.innerWidth)
  const height = ref(window.innerHeight)
  const coarse = matchMedia('(pointer: coarse)').matches
  const touch = ref(coarse)
  const layout = computed(() => panelLayout(width.value, height.value, coarse || touch.value))
  const drawer = computed(() => isDrawer(panel.value, layout.value))
  const touchWide = computed(() => touch.value && (width.value > height.value || fullscreen.value))
  const locked = ref(false)
  const awake = ref(true)
  const hovering = ref(false)
  const focusing = ref(false)
  const dragging = ref(false)
  const pinned = computed(
    () => !!panel.value || paused.value || hovering.value || focusing.value || dragging.value,
  )
  const visible = computed(() => !locked.value && !drawer.value && (awake.value || pinned.value))
  const brightness = ref(1)
  const hud = ref<{ icon: IconName; text: string; detail?: string }>()
  let idleTimer: ReturnType<typeof setTimeout>
  let hudTimer: ReturnType<typeof setTimeout>

  function wake() {
    clearTimeout(idleTimer)
    awake.value = true
    if (!pinned.value || locked.value) idleTimer = setTimeout(() => (awake.value = false), 2600)
  }
  function toggleLock() {
    locked.value = !locked.value
    hovering.value = focusing.value = false
    reset()
    wake()
  }
  function feedback(icon: IconName, text: string, detail?: string, keep = false) {
    clearTimeout(hudTimer)
    hud.value = { icon, text, detail }
    if (!keep) hudTimer = setTimeout(() => (hud.value = undefined), 850)
  }
  function clear() {
    clearTimeout(hudTimer)
    hud.value = undefined
  }
  function skip(delta: number) {
    if (options.live() || !video.value) return
    options.seek(video.value.currentTime + delta)
    feedback(delta > 0 ? 'forward' : 'rewind', (delta > 0 ? '+' : '') + stepLabel(delta))
  }
  function adjust(kind: 'brightness' | 'volume', value: number) {
    if (kind === 'brightness') brightness.value = value
    else if (!options.setVolume(value)) return feedback('volume', t('pl.deviceVolume'))
    feedback(
      kind === 'brightness' ? 'sun' : value === 0 ? 'mute' : 'volume',
      t('pl.percent', { n: Math.round(value * 100) }),
    )
  }

  const gestures = createGestures({
    togglePlay: options.togglePlay,
    toggleControls() {
      if (!visible.value) wake()
      else if (!pinned.value) awake.value = false
    },
    fullscreen: options.toggleFullscreen,
    showUnlock: wake,
    skip,
    hold(rate, active) {
      if (video.value) video.value.playbackRate = rate
      if (active) feedback('forward', t('pl.speed', { n: '2.0' }), undefined, true)
    },
    preview(target, delta) {
      feedback(
        delta < 0 ? 'rewind' : 'forward',
        clock(target),
        (delta < 0 ? '−' : '+') + clock(Math.abs(delta)),
        true,
      )
    },
    seek: options.seek,
    adjust,
    // 音量与亮度反馈在抬手后短暂停留。
    clear() {
      if (hud.value?.icon === 'forward' || hud.value?.icon === 'rewind') clear()
    },
  })

  function reset() {
    gestures.cancel()
    clear()
  }

  function point(e: PointerEvent) {
    const box = stage.value!.getBoundingClientRect()
    return {
      x: e.clientX - box.left,
      y: e.clientY - box.top,
      touch: e.pointerType !== 'mouse',
      id: e.pointerId,
    }
  }
  function down(e: PointerEvent) {
    if (!e.isPrimary) return reset()
    const el = video.value
    if (e.button !== 0 || !el || panel.value || dragging.value) return
    const p = point(e)
    if (!locked.value) touch.value = p.touch
    if (p.touch) {
      hovering.value = focusing.value = false
      // 顶底栏隐藏时同样留出它们的热区，左右安全区由画面层的 CSS inset 排除。
      if (!locked.value && touchWide.value) {
        const top = stage.value?.querySelector<HTMLElement>('.pl-top')?.offsetHeight ?? 0
        const bottom = stage.value?.querySelector<HTMLElement>('.pl-bottom')?.offsetHeight ?? 0
        if (p.y < top || p.y > height.value - bottom) return
      }
    }
    const surface = e.currentTarget as HTMLElement
    surface.setPointerCapture(e.pointerId)
    gestures.down(p, {
      width: width.value,
      height: height.value,
      touchWide: touchWide.value,
      locked: locked.value,
      live: options.live(),
      time: el.currentTime,
      duration: Number.isFinite(el.duration) ? el.duration : 0,
      volume: el.muted ? 0 : el.volume,
      brightness: brightness.value,
      rate: el.playbackRate,
      seekStep: options.seekStep(),
    })
  }
  function move(e: PointerEvent) {
    gestures.move(point(e))
  }
  function up(e: PointerEvent) {
    gestures.up(point(e))
  }
  function activity(e: PointerEvent) {
    if (e.pointerType !== 'mouse' || locked.value) return
    touch.value = false
    hovering.value = !!(e.target as Element).closest('.pl-top, .pl-bottom, .pl-resume, .pl-plugin')
    wake()
  }
  function inputType(e: PointerEvent) {
    if (!locked.value) touch.value = e.pointerType !== 'mouse'
    if (!e.isPrimary) reset()
    else if (!(e.target as Element).closest('.pl-surface')) {
      reset()
      wake()
    }
  }
  function focus(e: FocusEvent) {
    focusing.value = !!(e.target as HTMLElement)?.matches(':focus-visible')
    if (focusing.value) wake()
  }

  // 在控制栏变为 inert 前记录入口。连续切换面板时，等最后一个关闭再归还焦点。
  let opener: HTMLElement | null = null
  watch(
    () => !!panel.value,
    async (open) => {
      if (open) {
        hovering.value = false
        const active = document.activeElement
        opener = active instanceof HTMLElement && stage.value?.contains(active) ? active : null
        return
      }
      const button = opener
      opener = null
      // 点击空白遮罩已移走焦点，强行聚焦会让浏览器沿用上一次键盘操作的焦点环。
      if (!button || !stage.value?.contains(document.activeElement)) return
      await nextTick()
      if (panel.value || !visible.value) return
      // 转屏或插件变化可能让「更多操作」入口消失。
      const target = button.isConnected ? button : stage.value?.querySelector<HTMLElement>('.pl-gear')
      target?.focus({ preventScroll: true })
    },
  )

  function onKey(e: KeyboardEvent) {
    if (e.altKey || e.metaKey || e.ctrlKey || e.defaultPrevented || panel.value || e.isComposing) return
    if (locked.value) {
      if (e.key === 'Escape') toggleLock()
      else if (e.key === 'Tab') wake()
      return
    }
    const el = video.value
    const target = e.target as HTMLElement | null
    if (!el || target?.closest('input, textarea, select, [contenteditable], .pl-plugin')) return
    if (e.key === 'Tab') return wake()
    switch (e.key.toLowerCase()) {
      case ' ':
        if (target?.closest('button, a')) return
        if (!e.repeat) options.togglePlay()
        break
      case 'k':
        if (!e.repeat) options.togglePlay()
        break
      case 'arrowleft':
        skip(-options.seekStep())
        break
      case 'arrowright':
        skip(options.seekStep())
        break
      case 'arrowup':
      case 'arrowdown':
        adjust(
          'volume',
          Math.min(1, Math.max(0, (el.muted ? 0 : el.volume) + (e.key === 'ArrowUp' ? 0.05 : -0.05))),
        )
        break
      case 'f':
        if (!e.repeat) options.toggleFullscreen()
        break
      case 'm':
        if (!e.repeat) options.toggleMute()
        break
      case 'n':
        if (!e.repeat) options.next()
        break
      case 'escape':
        if (fullscreen.value) options.toggleFullscreen()
        else options.escape()
        break
      default:
        return
    }
    e.preventDefault()
    wake()
  }

  const observer = new ResizeObserver(() => {
    if (!stage.value) return
    width.value = stage.value.clientWidth
    height.value = stage.value.clientHeight
    reset()
  })
  watch(touchWide, (enabled) => {
    if (!enabled && locked.value) toggleLock()
  })
  watch([fullscreen, panel], reset)
  watch(pinned, wake)
  onMounted(() => {
    observer.observe(stage.value!)
    document.addEventListener('keydown', onKey)
    document.addEventListener('visibilitychange', reset)
    window.addEventListener('blur', reset)
    wake()
  })
  onBeforeUnmount(() => {
    reset()
    clearTimeout(idleTimer)
    observer.disconnect()
    document.removeEventListener('keydown', onKey)
    document.removeEventListener('visibilitychange', reset)
    window.removeEventListener('blur', reset)
  })

  return {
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
  }
}

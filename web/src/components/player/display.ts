import { onBeforeUnmount, onMounted, ref, type Ref } from 'vue'
import { t } from '@/i18n'

interface WebkitVideo extends HTMLVideoElement {
  webkitEnterFullscreen?(): void
  webkitExitFullscreen?(): void
  webkitDisplayingFullscreen?: boolean
  webkitSupportsPresentationMode?(mode: string): boolean
  webkitSetPresentationMode?(mode: string): void
  webkitPresentationMode?: string
}
interface WebkitStage extends HTMLElement {
  webkitRequestFullscreen?(): Promise<void> | void
}
type WebkitDocument = Document & {
  webkitFullscreenElement?: Element
  webkitExitFullscreen?(): Promise<void> | void
}

// 方向锁属于整个文档。用播放器的 signal 标记当前仍需要横屏的实例。
let landscapeOwner: AbortSignal | undefined

export function isIOS() {
  return (
    /iP(hone|od|ad)/.test(navigator.userAgent) ||
    (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1)
  )
}

export function useDisplay(
  fullscreenRoot: Readonly<Ref<WebkitStage | null>>,
  video: Ref<WebkitVideo | null>,
  notice: (text: string) => void,
) {
  const fullscreen = ref(false)
  const pip = ref(false)
  const canPip = ref(false)
  const doc = document as WebkitDocument
  const listeners = new AbortController()
  const { signal } = listeners
  let pageHidden = false

  async function lockLandscape() {
    if (landscapeOwner === signal) return
    try {
      const orientation = screen.orientation
      if (typeof orientation?.lock !== 'function' || typeof orientation.unlock !== 'function') return
      landscapeOwner = signal
      await orientation.lock('landscape')
      // 迟到的锁定需要补解锁，但不能打断已经再次进入的全屏。
      if (!landscapeOwner) orientation.unlock()
    } catch {
      // 拒绝方向锁不影响全屏。旧请求仍可能成功，统一在退出时清理。
    }
  }

  function releaseLandscape() {
    if (landscapeOwner !== signal) return
    landscapeOwner = undefined
    try {
      screen.orientation.unlock()
    } catch {
      // 页面离开时浏览器可能已经收回方向控制权。
    }
  }

  function syncFullscreen() {
    if (signal.aborted || pageHidden) return
    const element = doc.fullscreenElement ?? doc.webkitFullscreenElement
    const inPlayer = !!element && element === fullscreenRoot.value
    fullscreen.value = inPlayer || !!video.value?.webkitDisplayingFullscreen
    if (inPlayer) void lockLandscape()
    else releaseLandscape()
  }

  function onPageHide() {
    pageHidden = true
    releaseLandscape()
  }

  function onPageShow() {
    pageHidden = false
    syncFullscreen()
  }

  function syncPip() {
    const el = video.value
    if (!el) return
    canPip.value = !!(
      (doc.pictureInPictureEnabled &&
        typeof el.requestPictureInPicture === 'function' &&
        !el.disablePictureInPicture) ||
      (el.webkitSetPresentationMode && el.webkitSupportsPresentationMode?.('picture-in-picture'))
    )
    pip.value = doc.pictureInPictureElement === el || el.webkitPresentationMode === 'picture-in-picture'
  }

  async function exitFullscreen() {
    try {
      if (doc.fullscreenElement) await doc.exitFullscreen()
      else if (doc.webkitFullscreenElement) await doc.webkitExitFullscreen?.()
      else if (fullscreen.value) video.value?.webkitExitFullscreen?.()
    } catch {
      // 退出可能被拒绝，以浏览器实际的全屏元素为准。
    }
    syncFullscreen()
  }

  async function toggleFullscreen() {
    if (fullscreen.value) return exitFullscreen()
    const root = fullscreenRoot.value
    if (!root) return
    try {
      if (root.requestFullscreen && doc.fullscreenEnabled !== false) await root.requestFullscreen()
      else if (root.webkitRequestFullscreen) await root.webkitRequestFullscreen()
      else throw new Error('fullscreen')
    } catch {
      // 只有 iOS 允许退回系统视频全屏，其他设备必须把所有覆盖层一起带入全屏。
      if (isIOS() && video.value?.webkitEnterFullscreen) {
        try {
          video.value.webkitEnterFullscreen()
          return
        } catch {
          // 元数据尚未就绪或浏览器策略不允许。
        }
      }
      notice(t('pl.fullscreenFailed'))
      return
    }
    syncFullscreen()
  }

  async function togglePip() {
    const el = video.value
    if (!el) return
    try {
      if (doc.pictureInPictureElement === el) await doc.exitPictureInPicture()
      else if (doc.pictureInPictureEnabled && typeof el.requestPictureInPicture === 'function')
        await el.requestPictureInPicture()
      else el.webkitSetPresentationMode?.(pip.value ? 'inline' : 'picture-in-picture')
    } catch {
      notice(t('pl.pipFailed'))
    }
  }

  onMounted(() => {
    const el = video.value!
    for (const type of ['fullscreenchange', 'webkitfullscreenchange'])
      doc.addEventListener(type, syncFullscreen, { signal })
    window.addEventListener('pagehide', onPageHide, { signal })
    window.addEventListener('pageshow', onPageShow, { signal })
    el.addEventListener('webkitbeginfullscreen', () => (fullscreen.value = true), { signal })
    el.addEventListener('webkitendfullscreen', () => (fullscreen.value = false), { signal })
    for (const type of [
      'loadedmetadata',
      'enterpictureinpicture',
      'leavepictureinpicture',
      'webkitpresentationmodechanged',
    ])
      el.addEventListener(type, syncPip, { signal })
    syncPip()
  })
  onBeforeUnmount(() => {
    listeners.abort()
    releaseLandscape()
  })
  return { fullscreen, canPip, pip, togglePip, exitFullscreen, toggleFullscreen }
}

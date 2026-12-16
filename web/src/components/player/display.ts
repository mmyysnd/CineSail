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

  function syncFullscreen() {
    fullscreen.value =
      (doc.fullscreenElement ?? doc.webkitFullscreenElement) === fullscreenRoot.value ||
      !!video.value?.webkitDisplayingFullscreen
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
      syncFullscreen()
    }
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
    }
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
  onBeforeUnmount(() => listeners.abort())
  return { fullscreen, canPip, pip, togglePip, exitFullscreen, toggleFullscreen }
}

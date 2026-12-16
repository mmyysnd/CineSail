import { afterEach, describe, expect, it, vi } from 'vitest'
import { onBeforeUnmount, onMounted, shallowRef } from 'vue'
import { useDisplay } from '@/components/player/display'

vi.mock('vue', async (load) => ({
  ...(await load<typeof import('vue')>()),
  onMounted: vi.fn(),
  onBeforeUnmount: vi.fn(),
}))

function player() {
  const orientation = {
    lock: vi.fn<ScreenOrientation['lock']>().mockResolvedValue(undefined),
    unlock: vi.fn(),
  }
  const doc = Object.assign(new EventTarget(), {
    fullscreenElement: null as Element | null,
    webkitFullscreenElement: null as Element | null,
    exitFullscreen: vi.fn(async () => {
      doc.fullscreenElement = null
    }),
  })
  const root = Object.assign({} as HTMLElement, {
    requestFullscreen: vi.fn(async () => {
      doc.fullscreenElement = root
    }),
  })
  const video = Object.assign(new EventTarget() as HTMLVideoElement, {
    videoWidth: 720,
    videoHeight: 1280,
    webkitEnterFullscreen: vi.fn(),
  })
  vi.stubGlobal('window', new EventTarget())
  vi.stubGlobal('document', doc)
  vi.stubGlobal('screen', { orientation })
  vi.stubGlobal('navigator', { userAgent: 'Android' })
  const notice = vi.fn()
  const display = useDisplay(shallowRef(root), shallowRef(video), notice)
  vi.mocked(onMounted).mock.lastCall![0]()
  const unmount = vi.mocked(onBeforeUnmount).mock.lastCall![0]
  function delayLock() {
    let finish!: () => void
    let reject!: () => void
    const pending = new Promise<void>((resolve, fail) => {
      finish = resolve
      reject = fail
    })
    orientation.lock.mockReturnValueOnce(pending)
    return { finish, reject }
  }
  return { ...display, doc, root, video, notice, unmount, delayLock, ...orientation }
}

afterEach(() => {
  vi.mocked(onBeforeUnmount).mock.lastCall?.[0]()
  vi.clearAllMocks()
  vi.unstubAllGlobals()
})

describe('播放器全屏方向', () => {
  it('竖版视频也在容器全屏后请求双向横屏，重复事件和换源不重复锁定', async () => {
    const p = player()
    const entering = p.toggleFullscreen()
    expect(p.lock).not.toHaveBeenCalled()
    await entering
    p.doc.dispatchEvent(new Event('fullscreenchange'))
    p.doc.dispatchEvent(new Event('webkitfullscreenchange'))
    p.video.dispatchEvent(new Event('loadedmetadata'))
    expect(p.fullscreen.value).toBe(true)
    expect(p.lock).toHaveBeenCalledExactlyOnceWith('landscape')
    expect(p.unlock).not.toHaveBeenCalled()

    await p.toggleFullscreen()
    expect(p.fullscreen.value).toBe(false)
    expect(p.unlock).toHaveBeenCalledTimes(1)
    p.doc.dispatchEvent(new Event('fullscreenchange'))
    p.unmount()
    expect(p.unlock).toHaveBeenCalledTimes(1)
  })

  it('系统返回和 WebKit 容器全屏以实际全屏元素为准', () => {
    const p = player()
    p.doc.webkitFullscreenElement = p.video
    p.doc.dispatchEvent(new Event('webkitfullscreenchange'))
    expect(p.lock).not.toHaveBeenCalled()
    p.doc.webkitFullscreenElement = p.root
    p.doc.dispatchEvent(new Event('webkitfullscreenchange'))
    expect(p.lock).toHaveBeenCalledExactlyOnceWith('landscape')
    p.doc.webkitFullscreenElement = null
    p.doc.dispatchEvent(new Event('webkitfullscreenchange'))
    expect(p.unlock).toHaveBeenCalledTimes(1)
  })

  it.each(['卸载', 'pagehide'])('%s 时立即解锁，迟到的锁定成功后再次清理', async (exit) => {
    const p = player()
    const { finish } = p.delayLock()
    await p.toggleFullscreen()
    if (exit === '卸载') p.unmount()
    else window.dispatchEvent(new Event('pagehide'))
    expect(p.unlock).toHaveBeenCalledTimes(1)
    p.doc.dispatchEvent(new Event('fullscreenchange'))
    finish()
    await Promise.resolve()
    expect(p.lock).toHaveBeenCalledTimes(1)
    expect(p.unlock).toHaveBeenCalledTimes(2)
  })

  it('离开播放页后全屏请求才完成，不再锁定方向', async () => {
    const p = player()
    const entering = p.toggleFullscreen()
    p.unmount()
    await entering
    expect(p.lock).not.toHaveBeenCalled()
  })

  it('从页面缓存返回后重新读取全屏状态，仍可再次进入', async () => {
    const p = player()
    await p.toggleFullscreen()
    window.dispatchEvent(new Event('pagehide'))
    p.doc.fullscreenElement = null
    window.dispatchEvent(new Event('pageshow'))
    expect(p.fullscreen.value).toBe(false)
    expect(p.unlock).toHaveBeenCalledTimes(1)
    await p.toggleFullscreen()
    expect(p.lock).toHaveBeenCalledTimes(2)
  })

  it('快速退出再进入时，旧请求完成不会解开新锁', async () => {
    const p = player()
    const { finish } = p.delayLock()
    await p.toggleFullscreen()
    p.doc.fullscreenElement = null
    p.doc.dispatchEvent(new Event('fullscreenchange'))
    await p.toggleFullscreen()
    finish()
    await Promise.resolve()
    expect(p.lock).toHaveBeenCalledTimes(2)
    expect(p.unlock).toHaveBeenCalledTimes(1)
    await p.exitFullscreen()
    expect(p.unlock).toHaveBeenCalledTimes(2)
  })

  it('上一轮锁定迟到成功、下一轮被拒绝时，退出仍会清理方向', async () => {
    const p = player()
    const { finish } = p.delayLock()
    const { reject } = p.delayLock()
    await p.toggleFullscreen()
    await p.exitFullscreen()
    await p.toggleFullscreen()
    finish()
    reject()
    await Promise.resolve()
    expect(p.unlock).toHaveBeenCalledTimes(1)
    await p.exitFullscreen()
    expect(p.unlock).toHaveBeenCalledTimes(2)
    expect(p.notice).not.toHaveBeenCalled()
  })

  it('旧播放器的请求完成时，新播放器仍需要横屏', async () => {
    const first = player()
    const { finish } = first.delayLock()
    await first.toggleFullscreen()
    first.unmount()
    const next = player()
    await next.toggleFullscreen()
    finish()
    await Promise.resolve()
    expect(first.unlock).toHaveBeenCalledTimes(1)
    expect(next.unlock).not.toHaveBeenCalled()
    await next.exitFullscreen()
    expect(next.unlock).toHaveBeenCalledTimes(1)
  })

  it.each(['缺少接口', '同步抛错', '异步拒绝', '解锁抛错'])('方向%s 不影响全屏或触发提示', async (mode) => {
    const p = player()
    const fail = () => {
      throw new Error('unsupported')
    }
    if (mode === '缺少接口') vi.stubGlobal('screen', {})
    if (mode === '同步抛错') p.lock.mockImplementation(fail)
    if (mode === '异步拒绝') p.lock.mockRejectedValue(new Error('denied'))
    if (mode === '解锁抛错') p.unlock.mockImplementation(fail)
    await p.toggleFullscreen()
    expect(p.fullscreen.value).toBe(true)
    await p.toggleFullscreen()
    expect(p.fullscreen.value).toBe(false)
    expect(p.notice).not.toHaveBeenCalled()
  })

  it('网页全屏失败时仅 iOS 回退到系统视频全屏，两者都不锁方向', async () => {
    const p = player()
    p.root.requestFullscreen.mockRejectedValue(new Error('denied'))
    await p.toggleFullscreen()
    expect(p.notice).toHaveBeenCalledTimes(1)
    vi.stubGlobal('navigator', { userAgent: 'iPhone' })
    await p.toggleFullscreen()
    p.video.dispatchEvent(new Event('webkitbeginfullscreen'))
    expect(p.video.webkitEnterFullscreen).toHaveBeenCalledTimes(1)
    expect(p.fullscreen.value).toBe(true)
    expect(p.lock).not.toHaveBeenCalled()
    expect(p.notice).toHaveBeenCalledTimes(1)
  })
})

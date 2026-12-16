import { afterEach, describe, expect, it, vi } from 'vitest'
import { bufferedRanges, changeVolume, openSource, seek } from '@/components/player/media'
import { aspectStyle, controlLayout, isDrawer, panelLayout } from '@/components/player/settings'
import type { PlayerSource } from '@/components/player/stream'

function media() {
  return Object.assign(new EventTarget(), {
    duration: 100,
    currentTime: 0,
    playbackRate: 1,
    volume: 1,
    play: vi.fn(async () => undefined),
    pause: vi.fn(),
    load: vi.fn(),
    removeAttribute: vi.fn(),
  }) as unknown as HTMLVideoElement
}

const source: PlayerSource = {
  key: 'one',
  type: 'file',
  url: '/movie.mp4',
  startSeconds: 35,
  live: false,
  paused: false,
}

describe('播放内核', () => {
  it('换源时移除旧回调，每个源仅一次定位和起播，暂停切源仍然暂停', () => {
    const video = media()
    const ready = vi.fn()
    const fail = vi.fn()
    openSource(video, source, 1.25, ready, fail)()
    const release = openSource(
      video,
      { ...source, key: 'two', paused: true, startSeconds: 120 },
      1.5,
      ready,
      fail,
    )
    video.dispatchEvent(new Event('loadedmetadata'))
    expect(video.currentTime).toBe(100)
    video.currentTime = 12
    video.dispatchEvent(new Event('loadedmetadata'))
    video.dispatchEvent(new Event('canplay'))
    video.dispatchEvent(new Event('canplay'))
    expect(video.currentTime).toBe(12)
    expect(video.playbackRate).toBe(1.5)
    expect(ready).toHaveBeenCalledTimes(1)
    expect(video.play).not.toHaveBeenCalled()
    release()
    openSource(video, source, 1, ready, fail)
    video.dispatchEvent(new Event('loadedmetadata'))
    video.dispatchEvent(new Event('canplay'))
    video.dispatchEvent(new Event('canplay'))
    expect(video.currentTime).toBe(35)
    expect(video.play).toHaveBeenCalledTimes(1)
    video.dispatchEvent(new Event('error'))
    video.dispatchEvent(new Event('error'))
    expect(fail).toHaveBeenCalledTimes(1)
  })
  it('直播不恢复位置、不接受寻址，点播拒绝无效跳点', () => {
    const video = media()
    openSource(video, { ...source, live: true }, 1, vi.fn(), vi.fn())
    video.dispatchEvent(new Event('loadedmetadata'))
    seek(video, 22, true)
    expect(video.currentTime).toBe(0)
    seek(video, 101, false)
    seek(video, NaN, false)
    expect(video.currentTime).toBe(100)
    seek(video, -3, false)
    expect(video.currentTime).toBe(0)
  })
  it('跨段拖动时保留未缓冲空隙，时长未知时不计算比例', () => {
    const ranges = { length: 2, start: (n: number) => (n ? 50 : 0), end: (n: number) => (n ? 101 : 20) }
    expect(bufferedRanges(ranges, 100)).toEqual([
      { start: 0, end: 0.2 },
      { start: 0.5, end: 1 },
    ])
    expect(bufferedRanges(ranges, 0)).toEqual([])
  })
  it('设备拒绝网页调音时不报告虚假音量', () => {
    const video = media()
    expect(changeVolume(video, 0.4)).toBe(true)
    Object.defineProperty(video, 'volume', { get: () => 1, set: () => undefined })
    expect(changeVolume(video, 0.4)).toBe(false)
  })
})

describe('加载层首帧', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  function start() {
    vi.useFakeTimers()
    const video = Object.assign(media(), {
      paused: false,
      videoWidth: 1920,
      requestVideoFrameCallback: vi.fn<HTMLVideoElement['requestVideoFrameCallback']>().mockReturnValue(7),
      cancelVideoFrameCallback: vi.fn(),
    })
    const ready = vi.fn()
    const reveal = vi.fn()
    const release = openSource(video, source, 1, ready, vi.fn(), reveal)
    video.dispatchEvent(new Event('canplay'))
    const frame = video.requestVideoFrameCallback.mock.calls[0]![0]
    return { video, ready, reveal, release, frame }
  }

  it('canplay 即可启播，首帧提交后只撤下加载层一次', () => {
    const { video, ready, reveal, frame } = start()
    expect(ready).toHaveBeenCalledOnce()
    expect(video.play).toHaveBeenCalledOnce()
    expect(reveal).not.toHaveBeenCalled()
    frame(0, {} as VideoFrameCallbackMetadata)
    expect(reveal).toHaveBeenCalledOnce()
    video.dispatchEvent(new Event('pause'))
    vi.runAllTimers()
    expect(reveal).toHaveBeenCalledOnce()
  })

  it.each(['pause', 'timeout', 'error', 'release'])('等待期间遇到 %s 会清理帧回调和计时器', (reason) => {
    const { video, reveal, release, frame } = start()
    if (reason === 'release') release()
    else if (reason === 'timeout') {
      vi.advanceTimersByTime(999)
      expect(reveal).not.toHaveBeenCalled()
      vi.advanceTimersByTime(1)
    } else video.dispatchEvent(new Event(reason))
    expect(video.cancelVideoFrameCallback).toHaveBeenCalledWith(7)
    expect(vi.getTimerCount()).toBe(0)
    frame(0, {} as VideoFrameCallbackMetadata)
    expect(reveal).toHaveBeenCalledTimes(reason === 'pause' || reason === 'timeout' ? 1 : 0)
  })

  it.each([true, false])('暂停切源或浏览器没有帧接口时立即显示控件（暂停 %s）', (paused) => {
    const request = vi.fn()
    const video = Object.assign(
      media(),
      { paused, videoWidth: 1920 },
      paused ? { requestVideoFrameCallback: request } : {},
    )
    const reveal = vi.fn()
    openSource(video, { ...source, paused }, 1, vi.fn(), vi.fn(), reveal)
    video.dispatchEvent(new Event('canplay'))
    expect(request).not.toHaveBeenCalled()
    expect(reveal).toHaveBeenCalledOnce()
  })
})

describe('播放器布局', () => {
  it.each(['popover', 'side', 'sheet'] as const)('在 %s 布局下仅抽屉收起控制栏', (layout) => {
    expect(isDrawer('', layout)).toBe(false)
    expect(isDrawer('settings', layout)).toBe(layout !== 'popover')
    expect(isDrawer('drawer', layout)).toBe(true)
  })
  it('空间不足时收起音量滑块，临界宽度能放下完整的更多按钮时恢复', () => {
    const layout = (width: number) => controlLayout(width, 40, true, true, [40], 64)
    expect(layout(96)).toEqual({ volume: false, episodes: true, pip: false, plugins: 0, more: true })
    expect(layout(103).volume).toBe(false)
    expect(layout(104)).toEqual({ volume: true, episodes: false, pip: false, plugins: 0, more: true })
    expect(layout(184)).toEqual({ volume: true, episodes: true, pip: true, plugins: 1, more: false })
  })
  it('只有文字插件时也预留更多按钮，没有额外操作时不预留', () => {
    expect(controlLayout(96, 40, false, false, [120], 64)).toMatchObject({ volume: false, more: true })
    expect(controlLayout(96, 40, false, false, [], 64)).toMatchObject({ volume: true, more: false })
  })
  it('中间区按完整热区分配，能放下时不显示更多按钮', () => {
    expect(controlLayout(176, 44, true, true, [44, 44])).toEqual({
      volume: false,
      episodes: true,
      pip: true,
      plugins: 2,
      more: false,
    })
    expect(controlLayout(176, 44, true, true, [44, 44, 44, 44, 44, 44])).toEqual({
      volume: false,
      episodes: true,
      pip: true,
      plugins: 1,
      more: true,
    })
    expect(controlLayout(88, 44, false, false, [44, 44, 44])).toEqual({
      volume: false,
      episodes: false,
      pip: false,
      plugins: 1,
      more: true,
    })
  })
  it('文字插件按实际宽度分配，不把不同操作挤成相同的省略号', () => {
    expect(controlLayout(146, 44, true, true, [56])).toMatchObject({ plugins: 1, more: false })
    expect(controlLayout(146, 44, true, true, [70])).toMatchObject({ plugins: 0, more: true })
    expect(controlLayout(180, 44, false, false, [80, 50, 100])).toMatchObject({ plugins: 2, more: true })
  })
  it('极窄屏给更多操作留出完整按钮，先收起画中画，再收起选集', () => {
    expect(controlLayout(96, 40, true, true, [40])).toEqual({
      volume: false,
      episodes: true,
      pip: false,
      plugins: 0,
      more: true,
    })
    expect(controlLayout(56, 40, true, true, [40])).toEqual({
      volume: false,
      episodes: false,
      pip: false,
      plugins: 0,
      more: true,
    })
    expect(controlLayout(96, 40, true, true, [])).toEqual({
      volume: false,
      episodes: true,
      pip: true,
      plugins: 0,
      more: false,
    })
  })
  it.each([
    [1440, 900, false, 'popover'],
    [1024, 768, true, 'popover'],
    [820, 1180, true, 'popover'],
    [390, 844, true, 'sheet'],
    [320, 568, true, 'sheet'],
    [844, 390, true, 'side'],
    [932, 430, true, 'side'],
    [900, 420, false, 'popover'],
  ] as const)('在 %i × %i 上适配触摸状态 %s', (w, h, touch, expected) => {
    expect(panelLayout(w, h, touch)).toBe(expected)
  })
  it('指定比例在画面内等比内接，自动和铺满分别保留原始比例和裁切', () => {
    expect(aspectStyle('auto', 360, 800)).toEqual({ objectFit: 'contain' })
    expect(aspectStyle('fill', 800, 360)).toEqual({ objectFit: 'cover' })
    expect(aspectStyle('4:3', 800, 360)).toMatchObject({ width: '480px', height: '360px' })
    expect(aspectStyle('16:9', 320, 800)).toMatchObject({ width: '320px', height: '180px' })
  })
})

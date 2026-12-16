import { mountStream, type PlayerSource, type StreamFailure } from './stream'

export function clamp(n: number, max = 1, min = 0) {
  return Math.min(max, Math.max(min, n))
}

export function finiteDuration(video: HTMLVideoElement) {
  return Number.isFinite(video.duration) ? video.duration : 0
}

/** 分段保留缓冲空隙，尤其是 HLS 跨段跳转后。 */
export function bufferedRanges(ranges: TimeRanges, duration: number) {
  const result: { start: number; end: number }[] = []
  if (duration > 0) {
    for (let i = 0; i < ranges.length; i++) {
      result.push({ start: clamp(ranges.start(i) / duration), end: clamp(ranges.end(i) / duration) })
    }
  }
  return result
}

export function seek(video: HTMLVideoElement, seconds: number, live: boolean) {
  if (live || !Number.isFinite(seconds)) return
  video.currentTime = clamp(seconds, finiteDuration(video) || Infinity)
}

export function changeVolume(video: HTMLVideoElement, value: number) {
  const next = clamp(value)
  try {
    video.volume = next
    // iOS 可能接受赋值却不改变实际音量。
    return Math.abs(video.volume - next) < 0.001
  } catch {
    return false
  }
}

export function play(video: HTMLVideoElement) {
  // 自动播放被拒时保留可点击的播放按钮，下一次用户操作可直接重试。
  void video.play().catch(() => undefined)
}

/** canplay 后等浏览器提交画面。暂停、自动播放受限或没有帧接口时，直接让用户操作。 */
function waitForFrame(video: HTMLVideoElement, reveal: () => void) {
  if (video.paused || !video.videoWidth || typeof video.requestVideoFrameCallback !== 'function') {
    reveal()
    return
  }
  // 后台标签页、解码中断等情况可能不再交付下一帧，加载层不能一直挡住控件。
  const deadline = setTimeout(finish, 1000)
  let frame: number | undefined = video.requestVideoFrameCallback(finish)
  video.addEventListener('pause', finish)

  function cancel() {
    if (frame === undefined) return
    video.cancelVideoFrameCallback(frame)
    frame = undefined
    clearTimeout(deadline)
    video.removeEventListener('pause', finish)
  }
  function finish() {
    if (frame === undefined) return
    cancel()
    reveal()
  }
  return cancel
}

/** 只替换数据源，保留全屏容器、video、插件引用。每个源只恢复位置和播放状态一次。 */
export function openSource(
  video: HTMLVideoElement,
  source: PlayerSource,
  rate: number,
  ready: () => void,
  fail: (error: StreamFailure) => void,
  reveal?: () => void,
) {
  let cancelFrame: (() => void) | undefined
  function resume() {
    if (source.startSeconds > 0) seek(video, source.startSeconds, source.live)
  }
  function start() {
    video.playbackRate = rate
    ready()
    if (!source.paused) play(video)
    if (reveal) cancelFrame = waitForFrame(video, reveal)
  }
  video.addEventListener('loadedmetadata', resume, { once: true })
  video.addEventListener('canplay', start, { once: true })
  const release = mountStream(video, source, (error) => {
    cancelFrame?.()
    fail(error)
  })
  return () => {
    cancelFrame?.()
    video.removeEventListener('loadedmetadata', resume)
    video.removeEventListener('canplay', start)
    video.pause()
    release()
    video.removeAttribute('src')
    video.load()
  }
}

import type { Capabilities, VideoCap } from '@/api/types'

/** 探测时用到的浏览器接口。单独列出来，归纳的规则可以脱离浏览器测试。 */
export interface Probe {
  /** <video> 能不能直接播放这种类型。 */
  canPlay(type: string): boolean
  /** MediaSource 能不能接收这种类型；没有 MSE 时恒为假。 */
  canStream(type: string): boolean
  /** 屏幕能不能显示高动态范围。 */
  hdrDisplay: boolean
  /** 屏幕的物理像素尺寸（长边、短边）。 */
  screen: { long: number; short: number }
}

// 以 MP4 封装为准；VP8 / VP9 也可在 WebM 里直接播放。
const VIDEO: { codec: string; base: string[]; deep: string[]; dv?: string[] }[] = [
  { codec: 'h264', base: ['video/mp4; codecs="avc1.640028"'], deep: [] },
  {
    codec: 'hevc',
    base: ['video/mp4; codecs="hvc1.1.6.L120.90"', 'video/mp4; codecs="hev1.1.6.L120.90"'],
    deep: ['video/mp4; codecs="hvc1.2.4.L153.B0"', 'video/mp4; codecs="hev1.2.4.L153.B0"'],
    dv: ['video/mp4; codecs="dvh1.05.06"', 'video/mp4; codecs="dvhe.05.06"'],
  },
  {
    codec: 'av1',
    base: ['video/mp4; codecs="av01.0.08M.08"'],
    deep: ['video/mp4; codecs="av01.0.12M.10"'],
  },
  {
    codec: 'vp9',
    base: ['video/webm; codecs="vp09.00.40.08"', 'video/mp4; codecs="vp09.00.40.08"'],
    deep: ['video/webm; codecs="vp09.02.40.10"', 'video/mp4; codecs="vp09.02.40.10"'],
  },
  { codec: 'vp8', base: ['video/webm; codecs="vp8"'], deep: [] },
]

const AUDIO: { codec: string; types: string[] }[] = [
  { codec: 'aac', types: ['audio/mp4; codecs="mp4a.40.2"'] },
  { codec: 'mp3', types: ['audio/mpeg', 'audio/mp4; codecs="mp3"'] },
  { codec: 'opus', types: ['audio/webm; codecs="opus"', 'audio/mp4; codecs="opus"'] },
  { codec: 'flac', types: ['audio/flac', 'audio/mp4; codecs="flac"'] },
  { codec: 'ac3', types: ['audio/mp4; codecs="ac-3"'] },
  { codec: 'eac3', types: ['audio/mp4; codecs="ec-3"'] },
]

export function summarize(probe: Probe): Capabilities {
  const any = (types: string[]) => types.some((type) => probe.canPlay(type) || probe.canStream(type))
  const containers: string[] = []
  if (probe.canPlay('video/mp4')) containers.push('mp4')
  if (probe.canPlay('video/webm')) containers.push('webm')
  if (probe.canPlay('application/vnd.apple.mpegurl')) containers.push('hls-native')
  if (
    [
      'video/mp4; codecs="avc1.42E01E,mp4a.40.2"',
      'video/mp4; codecs="av01.0.01M.08"',
      'video/mp4; codecs="vp09.00.50.08"',
      'audio/mp4; codecs="mp4a.40.2"',
      'audio/mp4; codecs="fLaC"',
    ].some(probe.canStream)
  )
    containers.push('mse')

  const video: VideoCap[] = []
  for (const entry of VIDEO) {
    if (!any(entry.base)) continue
    const deep = entry.deep.length > 0 && any(entry.deep)
    video.push({
      codec: entry.codec,
      maxBitDepth: deep ? 10 : 8,
      // 能解 10 位、屏幕又是高动态范围的，才算能播 HDR。
      hdr: deep && probe.hdrDisplay,
      dv: deep && probe.hdrDisplay && Boolean(entry.dv && any(entry.dv)),
    })
  }
  const audio = AUDIO.filter((entry) => any(entry.types)).map((entry) => entry.codec)
  // 屏幕再小也按 4K 报：高于屏幕分辨率的画面浏览器照样能解码显示，只有超出解码能力的才需要服务器缩小。
  const long = Math.max(Math.round(probe.screen.long), 3840)
  return { containers, video, audio, maxWidth: long, maxHeight: long }
}

function browserProbe(): Probe {
  const element = document.createElement('video')
  const platform = globalThis as typeof globalThis & {
    ManagedMediaSource?: typeof MediaSource
    WebKitMediaSource?: typeof MediaSource
  }
  const source = platform.MediaSource ?? platform.ManagedMediaSource ?? platform.WebKitMediaSource
  const ratio = globalThis.devicePixelRatio || 1
  const width = (globalThis.screen?.width ?? 1920) * ratio
  const height = (globalThis.screen?.height ?? 1080) * ratio
  return {
    canPlay: (type) => element.canPlayType(type) !== '',
    canStream: (type) => Boolean(source?.isTypeSupported?.(type)),
    hdrDisplay: Boolean(globalThis.matchMedia?.('(dynamic-range: high)').matches),
    screen: { long: Math.max(width, height), short: Math.min(width, height) },
  }
}

async function probeCapabilities(): Promise<Capabilities> {
  const probe = browserProbe()
  const caps = summarize(probe)
  const type = VIDEO.flatMap((video) => video.base).find(probe.canPlay)
  if (!type || !navigator.mediaCapabilities?.decodingInfo) return caps
  let timer: ReturnType<typeof setTimeout> | undefined
  try {
    const sizes = [...new Set([caps.maxWidth, 3840, 1920, 1280, 854])]
    const supported = await Promise.race([
      Promise.all(
        sizes.map(async (width) => {
          const result = await navigator.mediaCapabilities.decodingInfo({
            type: 'file',
            video: {
              contentType: type,
              width,
              height: Math.round((width * 9) / 16),
              bitrate: width * 3500,
              framerate: 30,
            },
          })
          return result.supported ? width : 0
        }),
      ),
      new Promise<number[]>((resolve) => {
        timer = setTimeout(() => resolve([]), 350)
      }),
    ])
    const long = Math.max(0, ...supported)
    return long ? { ...caps, maxWidth: long, maxHeight: long } : caps
  } catch {
    return caps
  } finally {
    clearTimeout(timer)
  }
}

let cached: Promise<Capabilities> | undefined

/** 当前浏览器的播放能力。探测一次，之后都用同一份。 */
export function useCapabilities(): Promise<Capabilities> {
  cached ??= probeCapabilities()
  return cached
}

import type Hls from 'hls.js'
import type { ErrorData } from 'hls.js'
import type { PlaybackInfo } from '@/api/types'
import { localStream, nativeHLS, streamError } from '@/utils/playback'

export interface PlayerSource {
  key: string
  url: string
  type: PlaybackInfo['stream']['type']
  live: boolean
  startSeconds: number
  paused: boolean
  poster?: string
}

export type StreamFailure = { kind: 'media' | 'network'; code?: string }

function responseCode(data: ErrorData): string | undefined {
  const xhr = data.networkDetails
  if (xhr instanceof XMLHttpRequest && localStream(xhr.responseURL, location.origin) && xhr.status >= 400) {
    return streamError(xhr.response)
  }
  return undefined
}

export function mountStream(
  video: HTMLVideoElement,
  source: PlayerSource,
  fail: (failure: StreamFailure) => void,
): () => void {
  let engine: Hls | undefined
  let disposed = false
  let failed = false
  function report(failure: StreamFailure) {
    if (!failed && !disposed) {
      failed = true
      fail(failure)
    }
  }
  const reportNative = () => {
    if (video.error?.code === 1) return
    report({ kind: video.error?.code === 2 ? 'network' : 'media' })
  }
  video.addEventListener('error', reportNative)
  if (
    source.type !== 'hls' ||
    nativeHLS(
      Boolean(video.canPlayType('application/vnd.apple.mpegurl')),
      typeof MediaSource !== 'undefined',
      navigator.userAgent,
    )
  ) {
    video.src = source.url
  } else {
    void import('hls.js')
      .then(({ default: Hls }) => {
        if (disposed) return
        if (!Hls.isSupported()) {
          if (video.canPlayType('application/vnd.apple.mpegurl')) video.src = source.url
          else report({ kind: 'media', code: 'unsupported' })
          return
        }
        const loadPolicy = {
          default: {
            maxTimeToFirstByteMs: 25000,
            maxLoadTimeMs: 35000,
            timeoutRetry: null,
            errorRetry: null,
          },
        }
        engine = new Hls({
          enableWorker: false,
          startPosition: source.live ? -1 : source.startSeconds,
          backBufferLength: 60,
          manifestLoadPolicy: loadPolicy,
          playlistLoadPolicy: loadPolicy,
          fragLoadPolicy: loadPolicy,
        })
        engine.on(Hls.Events.ERROR, (_, data) => {
          const code = responseCode(data)
          if (code || data.fatal)
            report({ code, kind: data.type === Hls.ErrorTypes.NETWORK_ERROR ? 'network' : 'media' })
        })
        engine.loadSource(source.url)
        engine.attachMedia(video)
      })
      .catch(() => report({ kind: 'network' }))
  }
  return () => {
    disposed = true
    video.removeEventListener('error', reportNative)
    engine?.destroy()
  }
}

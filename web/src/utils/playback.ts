import type { MessageKey } from '@/i18n'
import type { PlaybackPicture, PlayMode } from '@/api/types'
import { codecLabel } from './format'

/** 失败层上的说明：每个错误代码对应哪一句。没列出的代码用通用的一句。 */
const reasons: Record<string, MessageKey> = {
  source_missing: 'pl.errD',
  source_unreachable: 'pl.errD',
  unresolvable: 'pl.err.unresolvable',
  resolver_failed: 'pl.err.resolver_failed',
  transcode_required: 'pl.err.transcode_required',
  proxy_required: 'pl.err.proxy_required',
  busy: 'pl.err.busy',
  stream_limit: 'pl.err.stream_limit',
  ffmpeg_missing: 'pl.err.ffmpeg_missing',
  transcode_failed: 'pl.err.transcode_failed',
  unsupported: 'pl.err.unsupported',
  media_error: 'pl.err.media_error',
  network: 'pl.err.network',
  not_found: 'pl.err.not_found',
  session_terminated: 'pl.err.session_terminated',
  rate_limited: 'pl.err.busy',
  internal: 'pl.err.other',
}

export function playErrorKey(code: string): MessageKey {
  return reasons[code] ?? 'pl.err.other'
}

export const modeLabels: Record<PlayMode, MessageKey> = {
  direct: 'pl.direct',
  remux: 'pl.remux',
  audio: 'pl.audioMode',
  video: 'pl.videoMode',
}

export function nativeHLS(native: boolean, mse: boolean, userAgent: string): boolean {
  return (
    native &&
    (!mse ||
      /iP(?:hone|ad|od)/.test(userAgent) ||
      (/Safari\//.test(userAgent) && !/(?:Chrome|Chromium|Edg|OPR|Android)\//.test(userAgent)))
  )
}

export function localStream(url: string, origin: string): boolean {
  try {
    const target = new URL(url, origin)
    return target.origin === origin && target.pathname.startsWith('/api/stream/')
  } catch {
    return false
  }
}

export function streamError(body: unknown): string | undefined {
  try {
    const text =
      body instanceof ArrayBuffer && body.byteLength <= 8192 ? new TextDecoder().decode(body) : body
    if (typeof text !== 'string' || text.length > 8192) return undefined
    const code: unknown = JSON.parse(text)?.error?.code
    return typeof code === 'string' && Object.hasOwn(reasons, code) ? code : undefined
  } catch {
    return undefined
  }
}

export function canFallback(mode: PlayMode, attempts: number): boolean {
  return mode !== 'video' && attempts < 2
}

/** 播放方式胶囊里的规格：4K　HEVC。还不知道画面规格时为空。 */
export function pictureTag(video: PlaybackPicture | undefined): string {
  if (!video?.codec) return ''
  const size = video.width >= 3800 || video.height >= 2100 ? '4K' : video.height ? `${video.height}p` : ''
  return [size, codecLabel(video.codec)].filter(Boolean).join('　')
}

/** 播放器里的时间：12:34，超过一小时写成 1:02:03。 */
export function clock(seconds: number): string {
  const total = Math.max(0, Math.floor(seconds))
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = String(total % 60).padStart(2, '0')
  return h ? `${h}:${String(m).padStart(2, '0')}:${s}` : `${m}:${s}`
}

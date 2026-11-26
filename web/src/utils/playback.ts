import type { MessageKey } from '@/i18n'
import type { PlaybackPicture } from '@/api/types'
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
  rate_limited: 'pl.err.busy',
}

export function playErrorKey(code: string): MessageKey {
  return reasons[code] ?? 'pl.err.other'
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

import type { Messages } from '../../types'
import type base from '../zh-CN/player'

const messages: Messages<typeof base> = {
  'pl.direct': 'Direct play',
  'pl.transcode': 'Transcoding',
  'pl.errT': 'This video cannot be played',
  'pl.errD':
    'The media source is not responding. The file may have been moved or deleted, or the remote address has expired.',
  'pl.retry': 'Try again',
  'pl.backDetail': 'Back to details',
  'pl.stillFail': 'Still unable to reach the media source',
  'pl.next': 'Next episode',
  'pl.episodes': 'Episodes',
  'pl.subs': 'Subtitles',
  'pl.off': 'Off',
  'pl.dual': 'Bilingual',
  'pl.audio': 'Audio',
  'pl.quality': 'Quality',
  'pl.original': 'Original',
  'pl.transcoding': 'Switching quality',
  'pl.resumed': 'Resumed from {t}',
  'pl.restart': 'Start over',
  'pl.upNext': 'Next episode coming up',
  'pl.playing': 'Now playing',
  'pl.upNextIn': 'Next episode in {n} s',
  'pl.playNow': 'Play now',
  'pl.err.unresolvable': 'This link needs an additional resolver plugin before it can be played.',
  'pl.err.resolver_failed': 'The playback link could not be resolved. Please try again later.',
  'pl.err.transcode_required':
    'This video needs transcoding to play on this device, and your account is not allowed to use it.',
  'pl.err.proxy_required':
    'This video can only be played through the server relay, and your account is not allowed to use it.',
  'pl.err.busy': 'The server is busy. Please try again later.',
  'pl.err.stream_limit':
    'Too many devices are playing at the same time. Stop playback on another device first.',
  'pl.err.ffmpeg_missing': 'The server is missing a component needed to play this video.',
  'pl.err.transcode_failed': 'The video could not be processed.',
  'pl.err.unsupported': 'The format of this video is not recognized.',
  'pl.err.media_error': 'This browser cannot play this video.',
  'pl.err.network': 'The network connection was lost. Playback resumes automatically once it is back.',
  'pl.err.not_found': 'This video does not exist or has been removed.',
  'pl.err.other': 'Playback did not succeed. Please try again later.',
}

export default messages

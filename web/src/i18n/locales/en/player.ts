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
}

export default messages

import type { Messages } from '../../types'
import type base from '../zh-CN/player'

const messages: Messages<typeof base> = {
  'pl.direct': 'Direct play',
  'pl.remux': 'Remux',
  'pl.audioMode': 'Audio transcode',
  'pl.videoMode': 'Video transcode',
  'pl.live': 'Live',
  'pl.transcode': 'Transcoding',
  'pl.errT': 'This video cannot be played',
  'pl.err.source_missing':
    'The media file cannot be read. Check that the drive is connected and the file is still in place. Stay on this page to resume when it is available.',
  'pl.err.source_unreachable':
    'The remote source is not responding. Try again later, or ask the administrator to check the source address.',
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
  'pl.auto': 'Auto',
  'pl.versionN': 'Version {n}',
  'pl.subtitleLoading': 'Loading subtitles…',
  'pl.externalSubtitle': 'External',
  'pl.embeddedSubtitle': 'Embedded',
  'pl.subtitleFailed': 'Subtitles could not be loaded.',
  'pl.subtitleDropped': 'These subtitles need video transcoding. Playback will continue without them.',
  'pl.subtitleOffset': 'Subtitle timing',
  'pl.offsetSeconds': '{n} s',
  'pl.switchAudio': 'Switching audio',
  'pl.switchSubtitle': 'Switching subtitles',
  'pl.switchVersion': 'Switching version',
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
  'pl.err.session_terminated': 'An administrator ended this playback.',
  'pl.err.other': 'Playback did not succeed. Please try again later.',
  'pl.hint.source':
    'To troubleshoot: make sure the file is still on the server, the media folder is mounted, or the remote address in the .strm file still works. Then rescan the library in the Console.',
  'pl.hint.policy': 'To troubleshoot: check this account’s playback settings under Users in the Console.',
  'pl.hint.busy':
    'To troubleshoot: the Console overview shows what is playing now. Concurrent transcodes and the cache limit are under Transcoding in Playback.',
  'pl.hint.streams':
    'To troubleshoot: adjust this account’s simultaneous streams under Users in the Console.',
  'pl.hint.ffmpeg':
    'To troubleshoot: FFmpeg was not found on the server. Install it and restart CineSail. The About section of Console Settings shows the detected version.',
  'pl.hint.transcode':
    'To troubleshoot: the cause is recorded in the server log. Try switching to software-only encoding under Transcoding in Console Playback.',
  'pl.hint.unsupported':
    'To troubleshoot: the media information of this file cannot be read. Run “Re-read everything” for its library in the Console.',
  'pl.subSearch': 'Search subtitles online',
  'pl.subSearching': 'Searching for subtitles…',
  'pl.subSearchFailed': 'Subtitles could not be searched right now. Please try again later.',
  'pl.subNone': 'No matching subtitles were found.',
  'pl.subUnknownLang': 'Unknown language',
  'pl.subDownloadFailed': 'This subtitle could not be downloaded. Please try another one.',
}

export default messages

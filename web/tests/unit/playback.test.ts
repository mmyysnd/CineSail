import type Artplayer from 'artplayer'
import type { Setting } from 'artplayer'
import { describe, expect, it } from 'vitest'
import type { PlaybackChoice, PlaybackInfo } from '@/api/types'
import { summarize, type Probe } from '@/composables/useCapabilities'
import { parsePrefs } from '@/stores/prefs'
import { settingHeight, subtitleEntries, syncSettings } from '@/components/player/settings'
import { ensureNamespace } from '@/i18n'
import {
  canFallback,
  clock,
  localStream,
  nativeHLS,
  pictureTag,
  adminHintKey,
  playErrorKey,
  streamError,
} from '@/utils/playback'

function probe(play: string[], stream: string[] = [], hdr = false): Probe {
  return {
    canPlay: (type) => play.some((p) => (p.includes('/') ? p === type : type.includes(p))),
    canStream: (type) => stream.some((p) => type.includes(p)),
    hdrDisplay: hdr,
    screen: { long: 1920, short: 1080 },
  }
}

describe('summarize', () => {
  it('只上报浏览器能播的容器与编码', () => {
    const caps = summarize(probe(['video/mp4', 'avc1', 'mp4a']))
    expect(caps.containers).toEqual(['mp4'])
    expect(caps.video).toEqual([{ codec: 'h264', maxBitDepth: 8, hdr: false, dv: false }])
    expect(caps.audio).toEqual(['aac'])
  })

  it('分别上报分片解码与原生 HLS 能力', () => {
    expect(summarize(probe(['video/mp4'], ['avc1'])).containers).toContain('mse')
    expect(summarize(probe(['video/mp4'])).containers).not.toContain('mse')
    expect(summarize(probe(['video/mp4', 'application/vnd.apple.mpegurl'])).containers).toContain(
      'hls-native',
    )
  })

  it('能解 10 位且屏幕是高动态范围才算能播 HDR', () => {
    const types = ['video/mp4', 'hvc1.1.6', 'hvc1.2.4']
    expect(summarize(probe(types, [], false)).video[0]).toMatchObject({
      codec: 'hevc',
      maxBitDepth: 10,
      hdr: false,
    })
    expect(summarize(probe(types, [], true)).video[0]).toMatchObject({ hdr: true, dv: false })
    expect(summarize(probe([...types, 'dvh1'], [], true)).video[0]).toMatchObject({ dv: true })
  })

  it('屏幕再小也按 4K 上报', () => {
    expect(summarize(probe([])).maxWidth).toBe(3840)
  })
})

describe('parsePrefs', () => {
  it('没有保存过或内容不对时用默认值', () => {
    const fallback = { volume: 0.7, muted: false, rate: 1, subtitleLang: '', audioLang: '', quality: '' }
    expect(parsePrefs(null)).toEqual(fallback)
    expect(parsePrefs('{oops')).toEqual(fallback)
    expect(parsePrefs('{"volume":7,"rate":"fast","muted":1}')).toEqual(fallback)
  })

  it('读出保存的偏好', () => {
    const saved = parsePrefs('{"volume":0.3,"muted":true,"rate":1.5,"subtitleLang":"off"}')
    expect(saved).toMatchObject({ volume: 0.3, muted: true, rate: 1.5, subtitleLang: 'off' })
  })

  it('不把过时或无效的画质传给播放接口', () => {
    expect(parsePrefs('{"quality":"720p"}').quality).toBe('720p')
    expect(parsePrefs('{"quality":"4K"}').quality).toBe('')
  })
})

describe('HLS 播放', () => {
  it('同语言同格式的内嵌字幕与外挂字幕仍然分得清', async () => {
    await ensureNamespace('player')
    const track = {
      language: 'en',
      format: 'subrip',
      text: true,
      isDefault: false,
      external: false,
      forced: false,
      url: '/sub',
    }
    const entries = subtitleEntries([
      { ...track, ref: 'e:2' },
      { ...track, ref: 'x:6', external: true },
      { ...track, ref: 'e:4', url: undefined },
    ])
    expect(entries.map((entry) => entry.id)).toEqual(['e:2', 'x:6'])
    expect(entries[0]?.label).not.toEqual(entries[1]?.label)
  })

  it('播放器设置菜单在单字幕与多字幕下都能正常切换和关闭，无可用字幕时隐藏', async () => {
    await ensureNamespace('player')
    const baseInfo = (tracks: PlaybackInfo['subtitles']['tracks'], selected: string): PlaybackInfo => ({
      sessionId: 'sid',
      versionId: 1,
      quality: 'auto',
      mode: 'direct',
      remote: false,
      proxied: false,
      live: false,
      stream: { type: 'file', url: '/file' },
      startMs: 0,
      item: { id: 1, type: 'movie', title: 'Test', art: {}, externalIds: {} },
      audio: { index: 0, tracks: [] },
      subtitles: { selected, burned: false, tracks },
      subtitleSearch: false,
      versions: [{ id: 1, label: '1080p' }],
      qualities: [{ id: 'original', available: true }],
      heartbeatSec: 10,
    })
    const makePlayer = () => {
      const items = new Map<string, Setting>()
      const player = {
        setting: {
          find: (name: string) => items.get(name),
          remove: (name: string) => items.delete(name),
          add: (opt: Setting) => items.set(opt.name!, opt),
        },
      } as unknown as Artplayer
      return { player, items }
    }

    // 无可用字幕：不显示字幕菜单。
    const empty = makePlayer()
    syncSettings(
      empty.player,
      baseInfo([], 'off'),
      'off',
      0,
      () => {},
      () => {},
      () => '',
    )
    expect(empty.items.has('cs-subtitle')).toBe(false)

    const pick = (menu: Setting | undefined, index: number, player: Artplayer) => {
      const item = menu?.selector?.[index] as Parameters<NonNullable<Setting['onSelect']>>[0]
      menu?.onSelect?.call(player, item, {} as HTMLDivElement, new Event('click'))
    }

    // 单字幕：显示"关闭"和该字幕两项，可从字幕切到关闭，也可从关闭切回该字幕。
    const singleTrack = {
      ref: 'x:1',
      language: 'zh-Hans',
      format: 'srt',
      text: true,
      isDefault: true,
      forced: false,
      external: true,
      url: '/sub/x:1.vtt',
    }
    const picked: PlaybackChoice[] = []
    const single = makePlayer()
    syncSettings(
      single.player,
      baseInfo([singleTrack], 'x:1'),
      'x:1',
      0,
      () => {},
      (choice) => picked.push(choice),
      () => '',
    )
    const subMenu = single.items.get('cs-subtitle')
    expect(subMenu?.selector?.map((s) => ({ value: s.value, default: s.default }))).toEqual([
      { value: 'off', default: false },
      { value: 'x:1', default: true },
    ])
    pick(subMenu, 0, single.player)
    expect(picked).toEqual([{ subtitle: 'off' }])

    // 切到关闭后再刷新菜单，再切回该字幕。
    syncSettings(
      single.player,
      baseInfo([singleTrack], 'off'),
      'off',
      0,
      () => {},
      (choice) => picked.push(choice),
      () => '',
    )
    const subMenuOff = single.items.get('cs-subtitle')
    expect(subMenuOff?.selector?.map((s) => ({ value: s.value, default: s.default }))).toEqual([
      { value: 'off', default: true },
      { value: 'x:1', default: false },
    ])
    expect(single.items.has('cs-offset')).toBe(false)
    pick(subMenuOff, 1, single.player)
    expect(picked).toEqual([{ subtitle: 'off' }, { subtitle: 'x:1' }])

    // 多字幕：在多条字幕与关闭之间切换。
    const secondTrack = { ...singleTrack, ref: 'e:3', language: 'en', external: false, url: '/sub/e:3.vtt' }
    const multi = makePlayer()
    const multiPicked: PlaybackChoice[] = []
    syncSettings(
      multi.player,
      baseInfo([singleTrack, secondTrack], 'x:1'),
      'x:1',
      0,
      () => {},
      (choice) => multiPicked.push(choice),
      () => '',
    )
    const multiMenu = multi.items.get('cs-subtitle')
    expect(multiMenu?.selector?.map((s) => s.value)).toEqual(['off', 'x:1', 'e:3'])
    pick(multiMenu, 2, multi.player)
    pick(multiMenu, 0, multi.player)
    expect(multiPicked).toEqual([{ subtitle: 'e:3' }, { subtitle: 'off' }])
  })
  it('Safari 与 iOS 浏览器走原生，Chrome 和 Firefox 有 MSE 时走 hls.js', () => {
    expect(nativeHLS(true, true, 'Macintosh Version/18 Safari/605.1')).toBe(true)
    expect(nativeHLS(true, true, 'iPhone CriOS/120 Mobile Safari/604')).toBe(true)
    expect(nativeHLS(true, true, 'Chrome/155.0 Safari/537.36')).toBe(false)
    expect(nativeHLS(false, true, 'Firefox/159')).toBe(false)
    expect(nativeHLS(true, false, 'other')).toBe(true)
  })

  it('只有本站播放响应中的已知错误能够说明失败原因', () => {
    const origin = 'https://sail.example'
    expect(localStream('/api/stream/abc/hls/index.m3u8', origin)).toBe(true)
    expect(localStream('//other.example/api/stream/abc/bad', origin)).toBe(false)
    expect(localStream('/elsewhere', origin)).toBe(false)
    expect(streamError('{"error":{"code":"busy"}}')).toBe('busy')
    expect(streamError(new TextEncoder().encode('{"error":{"code":"transcode_failed"}}').buffer)).toBe(
      'transcode_failed',
    )
    expect(streamError('not a response')).toBeUndefined()
    expect(streamError('{"error":{"code":"arbitrary"}}')).toBeUndefined()
  })

  it('同一次播放最多升级两次，视频转码已经是最后一级', () => {
    expect(canFallback('direct', 0)).toBe(true)
    expect(canFallback('remux', 1)).toBe(true)
    expect(canFallback('audio', 2)).toBe(false)
    expect(canFallback('video', 0)).toBe(false)
  })
})

describe('播放器里的文字', () => {
  it('每个错误代码有对应的说明，没列出的用通用的一句', () => {
    expect(playErrorKey('transcode_required')).toBe('pl.err.transcode_required')
    expect(playErrorKey('source_unreachable')).toBe('pl.err.source_unreachable')
    expect(playErrorKey('source_missing')).toBe('pl.err.source_missing')
    expect(playErrorKey('whatever')).toBe('pl.err.other')
  })

  it('管理员的排查提示：有可排查之处的错误才有', () => {
    expect(adminHintKey('transcode_required')).toBe('pl.hint.policy')
    expect(adminHintKey('source_missing')).toBe('pl.hint.source')
    expect(adminHintKey('ffmpeg_missing')).toBe('pl.hint.ffmpeg')
    expect(adminHintKey('network')).toBeUndefined()
    expect(adminHintKey('session_terminated')).toBeUndefined()
    expect(adminHintKey('whatever')).toBeUndefined()
  })

  it('画面规格与时间的写法', () => {
    expect(pictureTag({ codec: 'hevc', width: 3840, height: 2160, hdr: 'hdr10' })).toBe('4K　HEVC')
    expect(pictureTag({ codec: 'h264', width: 1920, height: 1080, hdr: 'sdr' })).toBe('1080p　H.264')
    expect(pictureTag(undefined)).toBe('')
    expect(clock(754)).toBe('12:34')
    expect(clock(3723)).toBe('1:02:03')
  })
})

describe('播放器设置面板高度', () => {
  it('内容未超上限时按真实内容加留白与边框向上取整，不出滚动条', () => {
    expect(settingHeight({ panelHeight: 210, paddingY: 12, borderY: 1, maxHeight: 360 })).toEqual({
      height: 223,
      overflow: false,
    })
    expect(settingHeight({ panelHeight: 214.5, paddingY: 12, borderY: 1, maxHeight: 360 })).toEqual({
      height: 228,
      overflow: false,
    })
  })

  it('内容超过上限时钳在上限并开启滚动', () => {
    expect(settingHeight({ panelHeight: 550, paddingY: 12, borderY: 1, maxHeight: 360 })).toEqual({
      height: 360,
      overflow: true,
    })
  })

  it('横屏等窄高度画面按可用上限收紧，未超上限仍不滚动', () => {
    expect(settingHeight({ panelHeight: 298, paddingY: 12, borderY: 1, maxHeight: 289 })).toEqual({
      height: 289,
      overflow: true,
    })
    expect(settingHeight({ panelHeight: 172, paddingY: 12, borderY: 1, maxHeight: 289 })).toEqual({
      height: 185,
      overflow: false,
    })
  })
})

import { describe, expect, it } from 'vitest'
import { summarize, type Probe } from '@/composables/useCapabilities'
import { parsePrefs } from '@/stores/prefs'
import { clock, pictureTag, playErrorKey } from '@/utils/playback'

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

  it('不上报 mse，原生支持 HLS 时才上报 hls-native', () => {
    expect(summarize(probe(['video/mp4'], ['avc1'])).containers).not.toContain('mse')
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
})

describe('播放器里的文字', () => {
  it('每个错误代码有对应的说明，没列出的用通用的一句', () => {
    expect(playErrorKey('transcode_required')).toBe('pl.err.transcode_required')
    expect(playErrorKey('source_unreachable')).toBe('pl.errD')
    expect(playErrorKey('whatever')).toBe('pl.err.other')
  })

  it('画面规格与时间的写法', () => {
    expect(pictureTag({ codec: 'hevc', width: 3840, height: 2160, hdr: 'hdr10' })).toBe('4K　HEVC')
    expect(pictureTag({ codec: 'h264', width: 1920, height: 1080, hdr: 'sdr' })).toBe('1080p　H.264')
    expect(pictureTag(undefined)).toBe('')
    expect(clock(754)).toBe('12:34')
    expect(clock(3723)).toBe('1:02:03')
  })
})

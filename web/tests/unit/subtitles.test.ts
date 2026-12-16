import { beforeEach, describe, expect, it } from 'vitest'
import type { SubtitleTrack, Version } from '@/api/types'
import { setLang } from '@/i18n'
import { preferredTrack } from '@/utils/language'
import {
  defaultSubtitle,
  defaultVersion,
  formatSubtitleOptions,
  isSelectableSubtitle,
  parseSubtitleQuery,
  selectableSubtitles,
} from '@/utils/subtitles'

function track(over: Partial<SubtitleTrack>): SubtitleTrack {
  return {
    ref: 'x:1',
    format: 'srt',
    text: true,
    isDefault: false,
    forced: false,
    external: true,
    ...over,
  }
}

function version(over: Partial<Version>): Version {
  return {
    id: 10,
    label: '1080p',
    isDefault: true,
    remote: false,
    probed: true,
    audio: [],
    subtitles: [],
    ...over,
  }
}

describe('subtitles', () => {
  beforeEach(async () => {
    await setLang('zh-CN', false)
  })

  it('prefers the requested script for audio and falls back in track order', () => {
    const audio = ['zh-Hans', 'zh', 'zh-Hant', 'zh-HK', 'en-US'].map((language, index) => ({
      language,
      index,
    }))
    expect(preferredTrack(audio, 'ZH_TW')?.index).toBe(2)
    expect(preferredTrack(audio, 'zh-MO')?.index).toBe(2)
    expect(preferredTrack([...audio].reverse(), 'zh-SG')?.index).toBe(0)
    expect(preferredTrack(audio.slice(0, 2), 'zh-Hant')?.index).toBe(1)
    expect(preferredTrack(audio.slice(0, 1), 'zh-Hant')?.index).toBe(0)
    expect(preferredTrack(audio, 'zh')?.index).toBe(0)
    expect(preferredTrack(audio, 'EN')?.index).toBe(4)
    expect(preferredTrack(audio, 'ja')).toBeUndefined()
    expect(preferredTrack(audio, '')).toBeUndefined()
  })

  it('matches a selectable script before generic Chinese and respects history', () => {
    const hans = track({ ref: 'x:1', language: 'zh-SG', isDefault: true })
    const zh = track({ ref: 'x:2', language: 'zh' })
    const hant = track({ ref: 'e:3', language: 'ZH_Hant_CN', external: false })
    const v = version({ subtitles: [hans, zh, hant] })
    expect(defaultSubtitle(v, undefined, undefined, 'zh-HK')).toBe('e:3')
    expect(defaultSubtitle(v, v.id, 'x:1', 'zh-TW')).toBe('x:1')
    expect(defaultSubtitle({ ...v, remote: true }, undefined, undefined, 'zh-TW')).toBe('x:2')
    expect(defaultSubtitle({ ...v, subtitles: [hant, hans] }, undefined, undefined, 'zh-Hans-TW')).toBe('x:1')
  })

  it('filters selectable subtitles to match playback capabilities', () => {
    const extText = track({ ref: 'x:1', external: true, text: true, format: 'srt' })
    const embText = track({ ref: 'e:2', external: false, text: true, format: 'subrip' })
    const embPgs = track({ ref: 'e:3', external: false, text: false, format: 'hdmv_pgs_subtitle' })
    const embUnknown = track({ ref: 'e:4', external: false, text: false, format: 'xsub' })

    expect(isSelectableSubtitle(extText, false)).toBe(true)
    expect(isSelectableSubtitle(embText, false)).toBe(true)
    expect(isSelectableSubtitle(embPgs, false)).toBe(true)
    expect(isSelectableSubtitle(embUnknown, false)).toBe(false)

    // 远端片源：外挂字幕可选，内嵌文本字幕 1.0 不支持提取。
    expect(isSelectableSubtitle(extText, true)).toBe(true)
    expect(isSelectableSubtitle(embText, true)).toBe(false)
    expect(isSelectableSubtitle(embPgs, true)).toBe(true)

    const list = selectableSubtitles(
      version({ remote: true, subtitles: [embText, embPgs, embUnknown, extText] }),
    )
    expect(list.map((s) => s.ref)).toEqual(['e:3', 'x:1'])
  })

  it('formats unique and duplicate subtitle options consistently', () => {
    const labels = { external: '外挂', embedded: '内嵌' }
    // 单条字幕不加来源后缀。
    expect(formatSubtitleOptions([track({ ref: 'x:1', language: 'zh-Hans' })], labels)).toEqual([
      { value: 'x:1', label: '简体中文　SRT' },
    ])

    // 同语言同格式的内嵌与外挂可区分；同来源再重名时按序编号。
    const dup = formatSubtitleOptions(
      [
        track({ ref: 'e:2', language: 'zh-Hans', external: false, format: 'subrip' }),
        track({ ref: 'x:5', language: 'zh-Hans', external: true, format: 'srt' }),
        track({ ref: 'x:6', language: 'zh-Hans', external: true, format: 'srt' }),
        track({ ref: 'x:7', language: 'en', external: true, format: 'ass' }),
      ],
      labels,
    )
    expect(dup).toEqual([
      { value: 'e:2', label: '简体中文　SRT　内嵌' },
      { value: 'x:5', label: '简体中文　SRT　外挂 1' },
      { value: 'x:6', label: '简体中文　SRT　外挂 2' },
      { value: 'x:7', label: '英语　ASS' },
    ])
  })

  it('picks the default version in playback order', () => {
    const v1 = version({ id: 1, isDefault: false })
    const v2 = version({ id: 2, isDefault: true })
    const v3 = version({ id: 3, isDefault: false })

    expect(defaultVersion([v1, v2, v3], 3)?.id).toBe(3)
    expect(defaultVersion([v1, v2, v3], 999)?.id).toBe(2)
    expect(defaultVersion([v1, v3])?.id).toBe(1)
    expect(defaultVersion([])).toBeUndefined()
  })

  it('picks the default subtitle in playback decision order', () => {
    const zhEmb = track({ ref: 'e:2', language: 'zh', external: false, isDefault: true })
    const enExt = track({ ref: 'x:3', language: 'en', external: true, isDefault: true })
    const zhExt = track({ ref: 'x:4', language: 'zh-Hans', external: true, isDefault: false })
    const v = version({ id: 10, subtitles: [zhEmb, enExt, zhExt] })

    // 1. 该条目上次明确选了关闭：优先于偏好与默认字幕。
    expect(defaultSubtitle(v, 10, 'off', 'zh')).toBe('off')
    expect(defaultSubtitle(v, 99, 'off', 'zh')).toBe('off')

    // 2. 该条目同版本上次选了某条字幕。
    expect(defaultSubtitle(v, 10, 'x:4', 'en')).toBe('x:4')
    // 切换了别的版本时，不再沿用旧版本的 ref，改为走语言偏好与默认规则。
    expect(defaultSubtitle(v, 99, 'x:4', 'en')).toBe('x:3')

    // 3. 本机偏好为关闭：优先于默认外挂字幕。
    expect(defaultSubtitle(v, undefined, undefined, 'off')).toBe('off')

    // 4. 指定简体时优先简体，未指定脚本时沿用原顺序。
    expect(defaultSubtitle(v, undefined, undefined, 'zh-CN')).toBe('x:4')
    expect(defaultSubtitle(v, undefined, undefined, 'zh')).toBe('e:2')

    // 5. 标记为默认的外挂字幕（内嵌 isDefault 不自动开启）。
    expect(defaultSubtitle(v, undefined, undefined, '')).toBe('x:3')

    // 6. 没有默认外挂字幕也没有偏好时默认关闭。
    const single = version({
      id: 11,
      subtitles: [track({ ref: 'x:9', language: 'zh-Hans', external: true, isDefault: false })],
    })
    expect(defaultSubtitle(single, undefined, undefined, '')).toBe('off')
    expect(defaultSubtitle(single, undefined, undefined, 'zh')).toBe('x:9')
  })

  it('parses only valid subtitle query values', () => {
    expect(parseSubtitleQuery('off')).toBe('off')
    expect(parseSubtitleQuery('x:12')).toBe('x:12')
    expect(parseSubtitleQuery('e:0')).toBe('e:0')
    expect(parseSubtitleQuery(['x:5', 'off'])).toBe('x:5')
    expect(parseSubtitleQuery('')).toBeUndefined()
    expect(parseSubtitleQuery('x:abc')).toBeUndefined()
    expect(parseSubtitleQuery('bad')).toBeUndefined()
    expect(parseSubtitleQuery(undefined)).toBeUndefined()
  })
})

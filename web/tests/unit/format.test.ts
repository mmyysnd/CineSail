import { beforeEach, describe, expect, it } from 'vitest'
import type { AudioTrack, ItemCard, SubtitleTrack, Version, VideoInfo } from '@/api/types'
import { setLang } from '@/i18n'
import {
  audioLabel,
  badgeLabel,
  cardSubtitle,
  channelLabel,
  dayLabel,
  codecLabel,
  episodeCode,
  episodeLabel,
  formatBitrate,
  formatBytes,
  formatDuration,
  handle,
  hdrLabel,
  initial,
  languageName,
  minutesLeft,
  nameHue,
  personInitial,
  progressPercent,
  resolutionLabel,
  resumeSubtitle,
  seasonLabel,
  shouldShowVersionCards,
  subtitleLabel,
  versionCodecs,
  versionFile,
  videoLabel,
} from '@/utils/format'

const MIN = 60_000
const GB = 1024 ** 3

function card(over: Partial<ItemCard>): ItemCard {
  return { id: 1, type: 'movie', libraryId: 1, title: '长夜将明', badges: [], art: {}, ...over }
}

function audio(over: Partial<AudioTrack>): AudioTrack {
  return { index: 1, codec: 'aac', channels: 2, isDefault: false, ...over }
}

function subtitle(over: Partial<SubtitleTrack>): SubtitleTrack {
  return {
    ref: 'e:1',
    format: 'subrip',
    text: true,
    isDefault: false,
    forced: false,
    external: false,
    ...over,
  }
}

const uhd: VideoInfo = { codec: 'hevc', width: 3840, height: 2160, hdr: 'dv', bitDepth: 10, fps: 23.976 }
const hd: VideoInfo = { codec: 'h264', width: 1920, height: 1080, hdr: '', bitDepth: 8, fps: 24 }

function version(over: Partial<Version>): Version {
  return { id: 1, label: '', isDefault: true, remote: false, probed: true, audio: [], subtitles: [], ...over }
}

describe('format', () => {
  beforeEach(async () => {
    await setLang('zh-CN', false)
  })

  it('writes durations in hours and minutes', async () => {
    expect(formatDuration(112 * MIN)).toBe('1 小时 52 分钟')
    expect(formatDuration(45 * MIN)).toBe('45 分钟')
    expect(formatDuration(20_000)).toBe('1 分钟')
    await setLang('en', false)
    expect(formatDuration(112 * MIN)).toBe('1 h 52 min')
    expect(formatDuration(45 * MIN)).toBe('45 min')
  })

  it('rounds the remaining time up and never reports zero', () => {
    expect(minutesLeft({ positionMs: 0, durationMs: 90 * MIN })).toBe(90)
    expect(minutesLeft({ positionMs: 89 * MIN + 1000, durationMs: 90 * MIN })).toBe(1)
    expect(minutesLeft({ positionMs: 90 * MIN, durationMs: 90 * MIN })).toBe(1)
  })

  it('keeps progress between 0 and 100', () => {
    expect(progressPercent({ positionMs: 30 * MIN, durationMs: 120 * MIN })).toBe(25)
    expect(progressPercent({ positionMs: 500 * MIN, durationMs: 120 * MIN })).toBe(100)
    expect(progressPercent({ positionMs: -5, durationMs: 120 * MIN })).toBe(0)
    expect(progressPercent({ positionMs: 10, durationMs: 0 })).toBe(0)
  })

  it('describes a card by its type', () => {
    expect(cardSubtitle(card({ year: 2024, genres: ['剧情', '悬疑'] }))).toBe('2024　剧情')
    expect(cardSubtitle(card({ year: 2024 }))).toBe('2024')
    expect(cardSubtitle(card({ type: 'series', year: 2022, seasonCount: 3 }))).toBe('2022　3 季')
    expect(cardSubtitle(card({ type: 'video', runtimeMs: 12 * MIN }))).toBe('12 分钟')
    expect(cardSubtitle(card({ type: 'video' }))).toBe('')
  })

  it('describes a resume card with the episode and the time left', () => {
    const user = { favorite: false, played: false, positionMs: 19 * MIN, durationMs: 46 * MIN }
    expect(resumeSubtitle(card({ user }))).toBe('剩余 27 分钟')
    const series = { id: 9, title: '北纬三十度', season: 2, episode: 5, episodeTitle: '归途' }
    expect(resumeSubtitle(card({ type: 'episode', series, user }))).toBe('S2 E5　归途　剩余 27 分钟')
    expect(resumeSubtitle(card({ year: 2024 }))).toBe('2024')
  })

  it('writes episode codes, initials and handles', () => {
    expect(episodeCode(1, 12)).toBe('S1 E12')
    expect(initial('  lin xia')).toBe('L')
    expect(initial('林夏')).toBe('林')
    expect(initial('😀 smile')).toBe('😀')
    expect(initial('')).toBe('')
    expect(handle('linxia')).toBe('@linxia')
  })

  it('picks the avatar text of a person by how the name is written', () => {
    // 不分词的名字取最后一个字；有间隔号的取间隔号之前那一段的最后一个字。
    expect(personInitial('林知夏')).toBe('夏')
    expect(personInitial('阿依古丽·买买提')).toBe('丽')
    expect(personInitial('宮﨑・駿')).toBe('﨑')
    // 按空格分词的名字取前两个词的首字母。
    expect(personInitial('Lin Zhixia')).toBe('LZ')
    expect(personInitial('tess harper')).toBe('TH')
    expect(personInitial('  Mary   Ann  Evans ')).toBe('MA')
    expect(personInitial('Cher')).toBe('C')
    expect(personInitial('Élodie')).toBe('É')
    expect(personInitial('Анна Каренина')).toBe('АК')
    expect(personInitial('宫崎 骏')).toBe('宫骏')
    expect(personInitial('   ')).toBe('')
  })

  it('writes file sizes and bitrates', () => {
    expect(formatBytes(43 * GB)).toBe('43.0 GB')
    expect(formatBytes(1.26 * GB)).toBe('1.3 GB')
    expect(formatBytes(700 * 1024 ** 2)).toBe('700 MB')
    expect(formatBytes(10)).toBe('1 MB')
    expect(formatBitrate(47_000_000)).toBe('47.0 Mbps')
    expect(formatBitrate(640_000)).toBe('640 kbps')
    expect(formatBitrate(10)).toBe('1 kbps')
  })

  it('names badges, dynamic range, codecs and channel layouts', () => {
    expect(badgeLabel('dv')).toBe('Dolby Vision')
    expect(badgeLabel('4k')).toBe('4K')
    expect(hdrLabel('dv')).toBe('Dolby Vision')
    expect(hdrLabel('hdr10plus')).toBe('HDR10+')
    expect(hdrLabel('hdr10')).toBe('HDR10')
    expect(hdrLabel('hlg')).toBe('HLG')
    expect(hdrLabel('')).toBe('SDR')
    expect(codecLabel('hevc')).toBe('HEVC')
    expect(codecLabel('EAC3')).toBe('E-AC-3')
    expect(codecLabel('pcm_s24le')).toBe('PCM')
    expect(codecLabel('hdmv_pgs_subtitle')).toBe('PGS')
    expect(codecLabel('prores')).toBe('PRORES')
    expect(channelLabel(8)).toBe('7.1')
    expect(channelLabel(6)).toBe('5.1')
    expect(channelLabel(2)).toBe('2.0')
    expect(channelLabel(0)).toBe('')
  })

  it('names languages in the interface language and stays quiet about unknown ones', async () => {
    expect(languageName('en')).toBe('英语')
    expect(languageName(undefined)).toBe('')
    expect(languageName('und')).toBe('')
    expect(languageName('not a language tag')).toBe('')
    await setLang('en', false)
    expect(languageName('en')).toBe('English')
  })

  it('describes audio and subtitle tracks', async () => {
    await setLang('en', false)
    expect(audioLabel(audio({ codec: 'truehd', channels: 8, language: 'en', atmos: true }))).toBe(
      'English　TrueHD Atmos 7.1',
    )
    // 没有语言时用轨道自己的名字；两样都没有就只写规格。
    expect(audioLabel(audio({ title: 'Commentary' }))).toBe('Commentary　AAC 2.0')
    expect(audioLabel(audio({ codec: 'ac3', channels: 6 }))).toBe('AC3 5.1')
    expect(subtitleLabel(subtitle({ language: 'en' }))).toBe('English　SRT')
    expect(subtitleLabel(subtitle({ language: 'en', format: 'hdmv_pgs_subtitle', forced: true }))).toBe(
      'English　PGS　Forced',
    )
    await setLang('zh-CN', false)
    expect(subtitleLabel(subtitle({ title: '导演评论', format: 'ass', forced: true }))).toBe(
      '导演评论　ASS　强制',
    )
  })

  it('summarizes a version and its picture', () => {
    const full = version({
      container: 'mkv',
      sizeBytes: 43 * GB,
      bitrate: 47_000_000,
      video: uhd,
      // 第二行写的是默认音轨，不是排在最前面的那一条。
      audio: [
        audio({ codec: 'ac3', channels: 6 }),
        audio({ codec: 'truehd', channels: 8, atmos: true, isDefault: true }),
      ],
    })
    expect(versionCodecs(full)).toBe('HEVC　TrueHD Atmos 7.1')
    expect(versionFile(full)).toBe('43.0 GB　47.0 Mbps　MKV')
    expect(resolutionLabel(uhd)).toBe('3840 × 2160')
    expect(videoLabel(uhd)).toBe('3840 × 2160　HEVC　Dolby Vision')
    // 普通画面不写动态范围。
    expect(videoLabel(hd)).toBe('1920 × 1080　H.264')
    // 还没读到媒体信息的版本：有什么写什么，不留多余的间隔。
    const bare = version({ probed: false, container: 'mkv' })
    expect(versionCodecs(bare)).toBe('')
    expect(versionFile(bare)).toBe('MKV')
    expect(resolutionLabel({ ...hd, width: 0, height: 0 })).toBe('')
  })

  it('decides when to render version cards on the detail page', () => {
    expect(shouldShowVersionCards([])).toBe(false)
    expect(shouldShowVersionCards([version({ label: 'Avatar' })])).toBe(false)
    expect(shouldShowVersionCards([version({ label: '1080p', explicitLabel: true })])).toBe(true)
    expect(shouldShowVersionCards([version({ label: 'Part 1', partNumber: 1 })])).toBe(true)
    expect(
      shouldShowVersionCards([
        version({ id: 1, label: '晨钟暮鼓1' }),
        version({ id: 2, label: '晨钟暮鼓2' }),
      ]),
    ).toBe(true)
  })

  it('labels episodes and seasons', async () => {
    expect(episodeLabel({ episode: 3 })).toBe('第 3 集')
    expect(episodeLabel({ episode: 1, episodeEnd: 2 })).toBe('第 1–2 集')
    expect(episodeLabel({ episode: 4, episodeEnd: 4 })).toBe('第 4 集')
    expect(seasonLabel(2)).toBe('第 2 季')
    expect(seasonLabel(0)).toBe('特别篇')
    await setLang('en', false)
    expect(episodeLabel({ episode: 1, episodeEnd: 2 })).toBe('Episodes 1–2')
    expect(seasonLabel(0)).toBe('Specials')
  })

  it('gives a name a stable hue', () => {
    expect(nameHue('林知夏')).toBe(nameHue('林知夏'))
    expect(nameHue('林知夏')).not.toBe(nameHue('周屿'))
    for (const name of ['', 'a', '林知夏', 'Lin Zhixia', '😀']) {
      const hue = nameHue(name)
      expect(Number.isInteger(hue)).toBe(true)
      expect(hue).toBeGreaterThanOrEqual(0)
      expect(hue).toBeLessThan(360)
    }
  })

  it('labels a day of the watch history relative to today', async () => {
    // 2026 年 3 月 10 日 15:00（本地时间）。
    const now = new Date(2026, 2, 10, 15, 0, 0)
    const at = (y: number, m: number, d: number, h = 12) =>
      Math.floor(new Date(y, m - 1, d, h).getTime() / 1000)
    expect(dayLabel(at(2026, 3, 10, 0), now)).toBe('今天')
    expect(dayLabel(at(2026, 3, 10, 23), now)).toBe('今天')
    expect(dayLabel(at(2026, 3, 9, 23), now)).toBe('昨天')
    expect(dayLabel(at(2026, 3, 8), now)).toBe('2 天前')
    expect(dayLabel(at(2026, 3, 4), now)).toBe('6 天前')
    // 满一周起写具体日期；不是今年的带上年份。
    expect(dayLabel(at(2026, 3, 3), now)).toBe('3月3日')
    expect(dayLabel(at(2025, 12, 31), now)).toBe('2025年12月31日')
    await setLang('en', false)
    expect(dayLabel(at(2026, 3, 9), now)).toBe('Yesterday')
    expect(dayLabel(at(2026, 3, 8), now)).toBe('2 days ago')
    expect(dayLabel(at(2026, 3, 3), now)).toBe('March 3')
    expect(dayLabel(at(2025, 12, 31), now)).toBe('December 31, 2025')
  })
})

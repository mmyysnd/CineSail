import { beforeEach, describe, expect, it } from 'vitest'
import type { ItemCard } from '@/api/types'
import { setLang } from '@/i18n'
import {
  cardSubtitle,
  episodeCode,
  formatDuration,
  handle,
  initial,
  minutesLeft,
  progressPercent,
  resumeSubtitle,
} from '@/utils/format'

const MIN = 60_000

function card(over: Partial<ItemCard>): ItemCard {
  return { id: 1, type: 'movie', libraryId: 1, title: '长夜将明', badges: [], art: {}, ...over }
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
})

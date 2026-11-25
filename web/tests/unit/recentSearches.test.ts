import { beforeEach, describe, expect, it, vi } from 'vitest'
import { addRecent, clearRecent, readRecent, RECENT_MAX } from '@/utils/recentSearches'

/** 测试环境没有浏览器的本地存储，用一个内存里的替身。 */
function memoryStorage() {
  const data = new Map<string, string>()
  return {
    data,
    getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => void data.set(key, value),
    removeItem: (key: string) => void data.delete(key),
  }
}

describe('recentSearches', () => {
  let storage: ReturnType<typeof memoryStorage>

  beforeEach(() => {
    storage = memoryStorage()
    vi.stubGlobal('localStorage', storage)
  })

  it('最近的在前，同一个词只留一次', () => {
    addRecent(1, '流浪地球')
    addRecent(1, 'Alpha')
    expect(addRecent(1, '  流浪地球 ')).toEqual(['流浪地球', 'Alpha'])
    expect(addRecent(1, 'ALPHA')).toEqual(['ALPHA', '流浪地球'])
    expect(readRecent(1)).toEqual(['ALPHA', '流浪地球'])
  })

  it('空白的不记，多余的空白收成一个', () => {
    expect(addRecent(1, '   ')).toEqual([])
    expect(addRecent(1, 'the   long \n dawn')).toEqual(['the long dawn'])
  })

  it('只留最近的几条，太长的截短', () => {
    for (let i = 0; i < RECENT_MAX + 4; i++) addRecent(1, `q${i}`)
    const list = readRecent(1)
    expect(list).toHaveLength(RECENT_MAX)
    expect(list[0]).toBe(`q${RECENT_MAX + 3}`)
    expect(Array.from(addRecent(1, '长'.repeat(100))[0] ?? '')).toHaveLength(64)
  })

  it('每个账户各记各的，清除只清自己的', () => {
    addRecent(1, 'one')
    addRecent(2, 'two')
    addRecent(null, 'guest')
    expect(readRecent(1)).toEqual(['one'])
    expect(readRecent(2)).toEqual(['two'])
    expect(readRecent(null)).toEqual(['guest'])
    clearRecent(1)
    expect(readRecent(1)).toEqual([])
    expect(readRecent(2)).toEqual(['two'])
  })

  it('存的内容不对时当作没有', () => {
    storage.setItem('cs_recent_searches:1', '{oops')
    expect(readRecent(1)).toEqual([])
    storage.setItem('cs_recent_searches:1', '{"a":1}')
    expect(readRecent(1)).toEqual([])
    storage.setItem('cs_recent_searches:1', '["ok", 3, "", null]')
    expect(readRecent(1)).toEqual(['ok'])
  })
})

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  defaultFilter,
  filterQuery,
  hasFilterQuery,
  isDefaultFilter,
  parseFilter,
  readSavedFilter,
  saveFilter,
  sortsFor,
} from '@/utils/libraryFilter'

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

describe('libraryFilter', () => {
  let storage: ReturnType<typeof memoryStorage>

  beforeEach(() => {
    storage = memoryStorage()
    vi.stubGlobal('localStorage', storage)
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('offers rating as a sort order except for plain videos', () => {
    expect(sortsFor('movie')).toEqual(['added', 'year', 'rating', 'name'])
    expect(sortsFor('series')).toEqual(['added', 'year', 'rating', 'name'])
    expect(sortsFor('video')).toEqual(['added', 'year', 'name'])
  })

  it('reads the filter from the address', () => {
    expect(parseFilter({})).toEqual(defaultFilter)
    expect(parseFilter({ genre: '科幻', uhd: '1', sort: 'rating' })).toEqual({
      genre: '科幻',
      uhd: true,
      sort: 'rating',
    })
    // 同一个参数写了多次时取第一个。
    expect(parseFilter({ genre: ['悬疑', '科幻'], sort: ['name', 'year'] })).toEqual({
      genre: '悬疑',
      uhd: false,
      sort: 'name',
    })
  })

  it('falls back to the default for values it does not recognize', () => {
    expect(parseFilter({ sort: 'size' }).sort).toBe('added')
    expect(parseFilter({ sort: null }).sort).toBe('added')
    // 4K 筛选只认 1。
    expect(parseFilter({ uhd: 'true' }).uhd).toBe(false)
    expect(parseFilter({ uhd: '0' }).uhd).toBe(false)
    expect(parseFilter({ genre: '  科幻  ' }).genre).toBe('科幻')
    expect(parseFilter({ genre: '长'.repeat(300) }).genre).toHaveLength(100)
  })

  it('writes only what differs from the default back to the address', () => {
    expect(filterQuery(defaultFilter)).toEqual({})
    expect(filterQuery({ genre: '科幻', uhd: true, sort: 'year' })).toEqual({
      genre: '科幻',
      uhd: '1',
      sort: 'year',
    })
    expect(filterQuery({ genre: '', uhd: false, sort: 'name' })).toEqual({ sort: 'name' })
    expect(isDefaultFilter(defaultFilter)).toBe(true)
    expect(isDefaultFilter({ ...defaultFilter, uhd: true })).toBe(false)
    // 读出来再写回去，结果不变。
    const filter = { genre: '科幻', uhd: true, sort: 'rating' } as const
    expect(parseFilter(filterQuery(filter))).toEqual(filter)
  })

  it('tells whether the address carries any filter at all', () => {
    expect(hasFilterQuery({})).toBe(false)
    expect(hasFilterQuery({ page: '2' })).toBe(false)
    expect(hasFilterQuery({ sort: 'added' })).toBe(true)
    expect(hasFilterQuery({ uhd: '1' })).toBe(true)
    expect(hasFilterQuery({ genre: '' })).toBe(true)
  })

  it('remembers the filter of each library separately', () => {
    expect(readSavedFilter(1)).toBeNull()
    saveFilter(1, { genre: '科幻', uhd: true, sort: 'year' })
    saveFilter(2, { genre: '', uhd: false, sort: 'name' })
    expect(storage.data.has('cs_lib_1')).toBe(true)
    expect(readSavedFilter(1)).toEqual({ genre: '科幻', uhd: true, sort: 'year' })
    expect(readSavedFilter(2)).toEqual({ genre: '', uhd: false, sort: 'name' })
    expect(readSavedFilter(3)).toBeNull()
  })

  it('forgets a saved filter once it is back to the default', () => {
    saveFilter(1, { genre: '科幻', uhd: false, sort: 'added' })
    saveFilter(1, defaultFilter)
    expect(storage.data.has('cs_lib_1')).toBe(false)
    expect(readSavedFilter(1)).toBeNull()
  })

  it('does not trust what is in local storage', () => {
    storage.data.set('cs_lib_1', 'not json')
    expect(readSavedFilter(1)).toBeNull()
    storage.data.set('cs_lib_1', JSON.stringify({ genre: 42, uhd: 'yes', sort: 'size' }))
    expect(readSavedFilter(1)).toEqual(defaultFilter)
    storage.data.set('cs_lib_1', JSON.stringify({ genre: '  科幻 ', uhd: true, sort: 'rating' }))
    expect(readSavedFilter(1)).toEqual({ genre: '科幻', uhd: true, sort: 'rating' })
  })

  it('keeps working when local storage is unavailable', () => {
    vi.stubGlobal('localStorage', {
      getItem: () => {
        throw new Error('blocked')
      },
      setItem: () => {
        throw new Error('blocked')
      },
      removeItem: () => {
        throw new Error('blocked')
      },
    })
    expect(readSavedFilter(1)).toBeNull()
    expect(() => saveFilter(1, { genre: '科幻', uhd: true, sort: 'year' })).not.toThrow()
    expect(() => saveFilter(1, defaultFilter)).not.toThrow()
  })
})

import type { LocationQuery } from 'vue-router'
import type { Kind, LibrarySort } from '@/api/types'
import type { LibraryFilter } from '@/api/library'
import { readPref, writePref } from './storage'

// 分类页的筛选与排序：写在地址参数里，并按分类记在本地，下次进来还是上次的样子。

const SORTS: readonly LibrarySort[] = ['added', 'year', 'rating', 'name']

export const defaultFilter: Readonly<LibraryFilter> = { genre: '', uhd: false, sort: 'added' }

/** 这个分类能用的排序方式：普通视频没有评分。 */
export function sortsFor(kind: Kind): LibrarySort[] {
  return SORTS.filter((sort) => !(kind === 'video' && sort === 'rating'))
}

function text(value: unknown): string {
  const first: unknown = Array.isArray(value) ? value[0] : value
  return typeof first === 'string' ? first : ''
}

function clean(genre: string, uhd: boolean, sort: string): LibraryFilter {
  return {
    genre: genre.trim().slice(0, 100),
    uhd,
    sort: (SORTS as readonly string[]).includes(sort) ? (sort as LibrarySort) : defaultFilter.sort,
  }
}

/** 从地址参数读出筛选条件；认不出的值按默认处理。 */
export function parseFilter(query: LocationQuery): LibraryFilter {
  return clean(text(query.genre), text(query.uhd) === '1', text(query.sort))
}

/** 写回地址的参数：与默认值相同的不写，地址保持干净。 */
export function filterQuery(filter: LibraryFilter): Record<string, string> {
  const query: Record<string, string> = {}
  if (filter.genre) query.genre = filter.genre
  if (filter.uhd) query.uhd = '1'
  if (filter.sort !== defaultFilter.sort) query.sort = filter.sort
  return query
}

export function isDefaultFilter(filter: LibraryFilter): boolean {
  return Object.keys(filterQuery(filter)).length === 0
}

/** 地址里是否带了筛选参数（哪怕只有一个）。 */
export function hasFilterQuery(query: LocationQuery): boolean {
  return 'genre' in query || 'uhd' in query || 'sort' in query
}

const storageKey = (libraryId: number) => `cs_lib_${libraryId}`

export function readSavedFilter(libraryId: number): LibraryFilter | null {
  const raw = readPref(storageKey(libraryId))
  if (!raw) return null
  try {
    const saved = JSON.parse(raw) as Partial<Record<keyof LibraryFilter, unknown>>
    return clean(text(saved.genre), saved.uhd === true, text(saved.sort))
  } catch {
    return null
  }
}

export function saveFilter(libraryId: number, filter: LibraryFilter): void {
  writePref(storageKey(libraryId), isDefaultFilter(filter) ? null : JSON.stringify(filter))
}

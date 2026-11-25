import type { Episode, Home, ItemCard, ItemDetail, LibraryInfo, LibrarySort, Page } from './types'
import { request } from './client'

/** 分类页每次取多少个条目。 */
export const PAGE_SIZE = 60

export interface LibraryFilter {
  /** 空字符串表示不按类型筛选。 */
  genre: string
  uhd: boolean
  sort: LibrarySort
}

export function fetchHome(signal?: AbortSignal): Promise<Home> {
  return request<Home>('/api/home', { signal })
}

export function fetchLibrary(id: number, signal?: AbortSignal): Promise<LibraryInfo> {
  return request<LibraryInfo>(`/api/libraries/${id}`, { signal })
}

export function fetchLibraryItems(
  id: number,
  filter: LibraryFilter,
  offset: number,
  signal?: AbortSignal,
): Promise<Page<ItemCard>> {
  const query = new URLSearchParams({ offset: String(offset), limit: String(PAGE_SIZE), sort: filter.sort })
  if (filter.genre) query.set('genre', filter.genre)
  if (filter.uhd) query.set('uhd', '1')
  return request<Page<ItemCard>>(`/api/libraries/${id}/items?${query}`, { signal })
}

export function fetchItem(id: number, signal?: AbortSignal): Promise<ItemDetail> {
  return request<ItemDetail>(`/api/items/${id}`, { signal })
}

export async function fetchEpisodes(
  seriesId: number,
  season: number,
  signal?: AbortSignal,
): Promise<Episode[]> {
  const data = await request<{ items: Episode[] }>(`/api/items/${seriesId}/episodes?season=${season}`, {
    signal,
  })
  return data.items
}

export async function fetchRelated(id: number, signal?: AbortSignal): Promise<ItemCard[]> {
  const data = await request<{ items: ItemCard[] }>(`/api/items/${id}/related`, { signal })
  return data.items
}

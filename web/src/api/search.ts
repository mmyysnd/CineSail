import { request } from './client'
import { PAGE_SIZE } from './library'
import type { SearchResult, SearchSort, SearchType, Suggest } from './types'

/** 查询文字最多这么长，更长的部分服务端不参与匹配。 */
export const MAX_QUERY = 64

export interface SearchFilter {
  type: SearchType
  sort: SearchSort
}

/** 搜索下拉预览。 */
export function fetchSuggest(q: string, signal?: AbortSignal): Promise<Suggest> {
  return request<Suggest>(`/api/search/suggest?${new URLSearchParams({ q })}`, { signal })
}

/** 搜索结果页的一页。 */
export function fetchSearch(
  q: string,
  filter: SearchFilter,
  offset: number,
  signal?: AbortSignal,
): Promise<SearchResult> {
  const query = new URLSearchParams({
    q,
    type: filter.type,
    sort: filter.sort,
    offset: String(offset),
    limit: String(PAGE_SIZE),
  })
  return request<SearchResult>(`/api/search?${query}`, { signal })
}

/** "大家在搜"的几个片名。 */
export async function fetchTrending(signal?: AbortSignal): Promise<string[]> {
  const data = await request<{ items: string[] }>('/api/search/trending', { signal })
  return data.items
}

/** 记一次"从搜索结果点进了这个条目"。只用来统计"大家在搜"，成不成功都不影响使用。 */
export function reportHit(itemId: number): void {
  // keepalive：点击后马上换页，请求也照样发完。
  request<void>('/api/search/hit', {
    method: 'POST',
    body: JSON.stringify({ itemId }),
    keepalive: true,
  }).catch(() => undefined)
}

import { request } from './client'
import { PAGE_SIZE } from './library'
import type { ItemCard, Page } from './types'

/** 收藏或取消收藏。只有登录用户可用。 */
export function saveFavorite(itemId: number, favorite: boolean): Promise<void> {
  return request<void>(`/api/me/favorites/${itemId}`, { method: favorite ? 'PUT' : 'DELETE' })
}

/** 标记为已看或未看。对剧集、季操作时作用于其下全部分集。 */
export function savePlayed(itemId: number, played: boolean): Promise<void> {
  return request<void>(`/api/me/played/${itemId}`, { method: 'PUT', body: JSON.stringify({ played }) })
}

/** 我的收藏，最近收藏的在前。 */
export function fetchFavorites(
  offset: number,
  signal?: AbortSignal,
  limit = PAGE_SIZE,
): Promise<Page<ItemCard>> {
  return request<Page<ItemCard>>(`/api/me/favorites?offset=${offset}&limit=${limit}`, { signal })
}

/** 我的观看历史，最近看的在前。条目是电影、分集或普通视频。 */
export function fetchHistory(
  offset: number,
  signal?: AbortSignal,
  limit = PAGE_SIZE,
): Promise<Page<ItemCard>> {
  return request<Page<ItemCard>>(`/api/me/history?offset=${offset}&limit=${limit}`, { signal })
}

/** 从观看历史里移除一条，同时清除它的续播位置。 */
export function removeHistory(itemId: number): Promise<void> {
  return request<void>(`/api/me/history/${itemId}`, { method: 'DELETE' })
}

/** 清空观看历史。 */
export function clearHistory(): Promise<void> {
  return request<void>('/api/me/history', { method: 'DELETE' })
}

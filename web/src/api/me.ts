import { request } from './client'

/** 收藏或取消收藏。只有登录用户可用。 */
export function saveFavorite(itemId: number, favorite: boolean): Promise<void> {
  return request<void>(`/api/me/favorites/${itemId}`, { method: favorite ? 'PUT' : 'DELETE' })
}

/** 标记为已看或未看。对剧集、季操作时作用于其下全部分集。 */
export function savePlayed(itemId: number, played: boolean): Promise<void> {
  return request<void>(`/api/me/played/${itemId}`, { method: 'PUT', body: JSON.stringify({ played }) })
}

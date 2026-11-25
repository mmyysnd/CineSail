import type { Wall } from './types'
import { request } from './client'

/** 登录页海报墙用的海报地址；没有可用的海报时是空数组。 */
export async function fetchWall(signal?: AbortSignal): Promise<string[]> {
  const data = await request<Wall>('/api/wall', { signal })
  return data.posters
}

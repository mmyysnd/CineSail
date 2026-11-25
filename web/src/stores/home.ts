import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'
import { fetchHome } from '@/api/library'
import type { Home, ItemCard, UserState } from '@/api/types'
import { useAuthStore } from './auth'
import { useSiteStore } from './site'

/** 首页内容在内存里留多久：这段时间内回到首页直接显示，不重新请求。 */
const FRESH_MS = 60_000

/**
 * 首页的内容。离开首页后仍留在内存里，回来时先显示上次的内容，过期了再在后台静默刷新，
 * 这样不会每次回首页都闪一遍骨架。
 */
export const useHomeStore = defineStore('home', () => {
  const data = ref<Home | null>(null)
  /** 没有内容可显示、正在取第一份。 */
  const loading = ref(false)
  const error = shallowRef<unknown>(null)
  let loadedAt = 0
  /** 这份内容是给谁看的：换了账户或可见分类变了就不能再用。 */
  let owner = ''
  let controller: AbortController | undefined

  function viewer(): string {
    const ids = useSiteStore()
      .libraries.map((l) => l.id)
      .join(',')
    return `${useAuthStore().user?.id ?? 0}:${ids}`
  }

  async function load(force = false): Promise<void> {
    const who = viewer()
    if (who !== owner) {
      data.value = null
      owner = who
      loadedAt = 0
    }
    if (data.value && !force && Date.now() - loadedAt < FRESH_MS) return
    controller?.abort()
    const current = new AbortController()
    controller = current
    loading.value = data.value === null
    error.value = null
    try {
      const result = await fetchHome(current.signal)
      if (current.signal.aborted) return
      data.value = result
      loadedAt = Date.now()
    } catch (reason) {
      // 有旧内容时刷新失败不打扰使用者，下次进入首页再试。
      if (!current.signal.aborted && data.value === null) error.value = reason
    } finally {
      if (controller === current) loading.value = false
    }
  }

  /** 离开首页时取消还没回来的请求。 */
  function cancel(): void {
    controller?.abort()
    controller = undefined
    loading.value = false
  }

  /** 别处改了收藏或已看之后，把首页里同一个条目也改过来，并让下次进入首页时重新取一份。 */
  function patch(itemId: number, change: Partial<UserState>): void {
    loadedAt = 0
    const home = data.value
    if (!home) return
    const apply = (item: ItemCard) => {
      if (item.id === itemId && item.user) Object.assign(item.user, change)
    }
    home.hero.forEach(apply)
    for (const row of home.rows) row.items.forEach(apply)
  }

  /** 观看历史被移除或清空之后："继续观看"一行已经不对了，丢掉这份内容，下次进入首页重新取。 */
  function drop(): void {
    cancel()
    data.value = null
    loadedAt = 0
  }

  return { data, loading, error, load, cancel, patch, drop }
})

import { computed, getCurrentScope, onScopeDispose, ref, shallowRef } from 'vue'
import type { Page } from '@/api/types'

/** 内容来得很快时不显示骨架：先等这么久，还没到再换成骨架，免得闪一下。 */
const SKELETON_DELAY_MS = 140

/**
 * 分页列表：首屏加载、触底加载下一页、到底标记、出错重试。
 * fetchPage 按偏移量取一页；筛选条件变了就调用 reset 从头再来，旧的请求随即取消。
 */
export function useInfiniteList<T>(fetchPage: (offset: number, signal: AbortSignal) => Promise<Page<T>>) {
  const items = shallowRef<T[]>([])
  /** 符合条件的条目总数；第一页回来之前不知道。 */
  const total = ref<number | null>(null)
  /** 正在取第一页。 */
  const loading = ref(false)
  /** 第一页迟迟没回来，该显示骨架了。 */
  const waiting = ref(false)
  const loadingMore = ref(false)
  /** 第一页失败：整块显示错误状态。 */
  const error = shallowRef<unknown>(null)
  /** 后续某一页失败：已有内容保留，底部给出重试。 */
  const moreError = shallowRef<unknown>(null)
  /** 每次从头加载完成后加一，界面据此重新播放进入动画。 */
  const round = ref(0)
  /** 最近一页的第一项在列表里的位置，进入动画从它开始错开。 */
  const pageStart = ref(0)
  const ended = ref(false)
  const done = computed(() => ended.value || (total.value !== null && items.value.length >= total.value))

  let controller: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined

  function cancel() {
    controller?.abort()
    controller = undefined
    clearTimeout(timer)
  }

  async function reset(): Promise<void> {
    cancel()
    const current = new AbortController()
    controller = current
    loading.value = true
    loadingMore.value = false
    error.value = null
    moreError.value = null
    // 没有旧内容可以垫着时立刻显示骨架。
    waiting.value = items.value.length === 0
    timer = setTimeout(() => {
      waiting.value = true
    }, SKELETON_DELAY_MS)
    try {
      const page = await fetchPage(0, current.signal)
      if (current.signal.aborted) return
      ended.value = page.items.length === 0
      pageStart.value = 0
      items.value = page.items
      total.value = page.total
      round.value++
    } catch (reason) {
      if (current.signal.aborted) return
      items.value = []
      total.value = null
      error.value = reason
    } finally {
      if (controller === current) {
        clearTimeout(timer)
        loading.value = false
        waiting.value = false
      }
    }
  }

  /** 清空：取消还没回来的请求，回到什么都没取过的样子（换了一个完全不同的查询时用）。 */
  function clear(): void {
    cancel()
    items.value = []
    total.value = null
    loading.value = false
    waiting.value = false
    loadingMore.value = false
    error.value = null
    moreError.value = null
    ended.value = false
    pageStart.value = 0
  }

  async function more(): Promise<void> {
    if (loading.value || loadingMore.value || done.value || error.value) return
    const current = controller ?? new AbortController()
    controller = current
    loadingMore.value = true
    moreError.value = null
    try {
      const page = await fetchPage(items.value.length, current.signal)
      if (current.signal.aborted) return
      // 一页也没取到就当作到底了，避免总数与内容对不上时没完没了地请求。
      ended.value = page.items.length === 0
      pageStart.value = items.value.length
      items.value = items.value.concat(page.items)
      total.value = page.total
    } catch (reason) {
      if (!current.signal.aborted) moreError.value = reason
    } finally {
      if (controller === current) loadingMore.value = false
    }
  }

  if (getCurrentScope()) onScopeDispose(cancel)

  return {
    items,
    total,
    loading,
    waiting,
    loadingMore,
    error,
    moreError,
    done,
    round,
    pageStart,
    reset,
    more,
    clear,
  }
}

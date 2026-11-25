import { nextTick, onBeforeUnmount, onMounted, watch, type Ref } from 'vue'

/** 离列表末尾还有这么远就开始取下一页。 */
const NEAR_PX = 800

/** useInfiniteList 返回的东西里，这里用得到的那几样。 */
interface Pageable {
  loading: Readonly<Ref<boolean>>
  loadingMore: Readonly<Ref<boolean>>
  done: Readonly<Ref<boolean>>
  error: Readonly<Ref<unknown>>
  moreError: Ref<unknown>
  round: Readonly<Ref<number>>
  more: () => Promise<void>
}

/**
 * 滚动到底部自动取下一页。sentinel 是放在列表后面的一个空元素（要一直在页面里）。
 * 一页没有铺满屏幕时接着取，直到铺满或者到底；某一页失败后不再自动重试，由 retryMore 重新开始。
 */
export function useAutoMore(list: Pageable, sentinel: Readonly<Ref<HTMLElement | null>>) {
  let watcher: IntersectionObserver | undefined

  function nearEnd(): boolean {
    const el = sentinel.value
    return el !== null && el.getBoundingClientRect().top < window.innerHeight + NEAR_PX
  }

  async function pull(): Promise<void> {
    if (
      list.loading.value ||
      list.loadingMore.value ||
      list.done.value ||
      list.error.value ||
      list.moreError.value
    )
      return
    await list.more()
    await nextTick()
    if (nearEnd()) void pull()
  }

  // 从头加载完成后看一眼：第一页没铺满屏幕就接着取。
  watch(list.round, async () => {
    await nextTick()
    if (nearEnd()) void pull()
  })

  async function retryMore(): Promise<void> {
    list.moreError.value = null
    await pull()
  }

  onMounted(() => {
    if (typeof IntersectionObserver !== 'function' || !sentinel.value) return
    watcher = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) void pull()
      },
      { rootMargin: `${NEAR_PX}px 0px` },
    )
    watcher.observe(sentinel.value)
  })
  onBeforeUnmount(() => watcher?.disconnect())

  return { retryMore }
}

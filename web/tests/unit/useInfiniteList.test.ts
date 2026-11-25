import { effectScope } from 'vue'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Page } from '@/api/types'
import { useInfiniteList } from '@/composables/useInfiniteList'

interface Call {
  offset: number
  signal: AbortSignal
  resolve: (page: Page<number>) => void
  reject: (reason: unknown) => void
}

/** 一个由测试决定何时返回、返回什么的取数函数。 */
function setup() {
  const calls: Call[] = []
  const list = useInfiniteList<number>(
    (offset, signal) =>
      new Promise<Page<number>>((resolve, reject) => {
        calls.push({ offset, signal, resolve, reject })
      }),
  )
  function call(index: number): Call {
    const found = calls[index]
    if (!found) throw new Error(`request #${index} was never made`)
    return found
  }
  return { calls, call, list }
}

/** 从 from 开始的 count 个连续编号，当作一页内容。 */
function page(from: number, count: number, total: number): Page<number> {
  return { items: Array.from({ length: count }, (_, i) => from + i), total }
}

afterEach(() => {
  vi.useRealTimers()
})

describe('useInfiniteList', () => {
  it('loads the first page', async () => {
    const { calls, call, list } = setup()
    expect(list.total.value).toBeNull()
    expect(list.done.value).toBe(false)

    const pending = list.reset()
    expect(list.loading.value).toBe(true)
    expect(calls).toHaveLength(1)
    expect(call(0).offset).toBe(0)

    call(0).resolve(page(0, 3, 7))
    await pending
    expect(list.items.value).toEqual([0, 1, 2])
    expect(list.total.value).toBe(7)
    expect(list.loading.value).toBe(false)
    expect(list.error.value).toBeNull()
    expect(list.done.value).toBe(false)
    expect(list.round.value).toBe(1)
    expect(list.pageStart.value).toBe(0)
  })

  it('appends the following pages until everything is loaded', async () => {
    const { calls, call, list } = setup()
    const first = list.reset()
    call(0).resolve(page(0, 3, 7))
    await first

    const second = list.more()
    expect(list.loadingMore.value).toBe(true)
    expect(call(1).offset).toBe(3)
    call(1).resolve(page(3, 3, 7))
    await second
    expect(list.items.value).toEqual([0, 1, 2, 3, 4, 5])
    expect(list.pageStart.value).toBe(3)
    expect(list.loadingMore.value).toBe(false)
    expect(list.done.value).toBe(false)
    // 接着往下加载不算"从头再来"，进入动画不重播。
    expect(list.round.value).toBe(1)

    const third = list.more()
    expect(call(2).offset).toBe(6)
    call(2).resolve(page(6, 1, 7))
    await third
    expect(list.items.value).toHaveLength(7)
    expect(list.pageStart.value).toBe(6)
    expect(list.done.value).toBe(true)

    // 到底以后不再请求。
    await list.more()
    expect(calls).toHaveLength(3)
  })

  it('follows the total when it changes between pages', async () => {
    const { call, list } = setup()
    const first = list.reset()
    call(0).resolve(page(0, 3, 7))
    await first
    const second = list.more()
    call(1).resolve(page(3, 1, 4))
    await second
    expect(list.total.value).toBe(4)
    expect(list.done.value).toBe(true)
  })

  it('does not ask for more while a request is under way', async () => {
    const { calls, call, list } = setup()
    const first = list.reset()
    // 第一页还没回来。
    await list.more()
    expect(calls).toHaveLength(1)
    call(0).resolve(page(0, 3, 7))
    await first

    const second = list.more()
    // 下一页还没回来。
    await list.more()
    expect(calls).toHaveLength(2)
    call(1).resolve(page(3, 3, 7))
    await second
  })

  it('stops when a page comes back empty, whatever the total says', async () => {
    const { calls, call, list } = setup()
    const first = list.reset()
    call(0).resolve(page(0, 3, 7))
    await first
    const second = list.more()
    call(1).resolve(page(3, 0, 7))
    await second
    expect(list.items.value).toEqual([0, 1, 2])
    expect(list.done.value).toBe(true)
    await list.more()
    expect(calls).toHaveLength(2)
  })

  it('treats an empty first page as a finished, empty list', async () => {
    const { calls, call, list } = setup()
    const first = list.reset()
    call(0).resolve(page(0, 0, 0))
    await first
    expect(list.items.value).toEqual([])
    expect(list.total.value).toBe(0)
    expect(list.done.value).toBe(true)
    expect(list.error.value).toBeNull()
    await list.more()
    expect(calls).toHaveLength(1)
  })

  it('reports a failed first page and recovers on the next try', async () => {
    const { calls, call, list } = setup()
    const failure = new Error('offline')
    const first = list.reset()
    call(0).reject(failure)
    await first
    expect(list.error.value).toBe(failure)
    expect(list.items.value).toEqual([])
    expect(list.total.value).toBeNull()
    expect(list.loading.value).toBe(false)
    expect(list.round.value).toBe(0)
    // 第一页都没有，谈不上"下一页"。
    await list.more()
    expect(calls).toHaveLength(1)

    const again = list.reset()
    expect(list.error.value).toBeNull()
    call(1).resolve(page(0, 3, 3))
    await again
    expect(list.items.value).toEqual([0, 1, 2])
    expect(list.error.value).toBeNull()
    expect(list.done.value).toBe(true)
  })

  it('clears what was shown when a reload fails', async () => {
    const { call, list } = setup()
    const first = list.reset()
    call(0).resolve(page(0, 3, 7))
    await first
    const second = list.reset()
    // 重新加载期间旧内容还在。
    expect(list.items.value).toEqual([0, 1, 2])
    call(1).reject(new Error('offline'))
    await second
    expect(list.items.value).toEqual([])
    expect(list.error.value).toBeInstanceOf(Error)
  })

  it('keeps what is loaded when a later page fails, and retries from the same place', async () => {
    const { call, list } = setup()
    const failure = new Error('offline')
    const first = list.reset()
    call(0).resolve(page(0, 3, 7))
    await first

    const second = list.more()
    call(1).reject(failure)
    await second
    expect(list.moreError.value).toBe(failure)
    expect(list.error.value).toBeNull()
    expect(list.items.value).toEqual([0, 1, 2])
    expect(list.loadingMore.value).toBe(false)
    expect(list.done.value).toBe(false)

    const retry = list.more()
    expect(list.moreError.value).toBeNull()
    expect(call(2).offset).toBe(3)
    call(2).resolve(page(3, 3, 7))
    await retry
    expect(list.items.value).toEqual([0, 1, 2, 3, 4, 5])
    expect(list.moreError.value).toBeNull()
  })

  it('cancels the request under way when starting over, and ignores its answer', async () => {
    const { call, list } = setup()
    const stale = list.reset()
    const fresh = list.reset()
    expect(call(0).signal.aborted).toBe(true)
    expect(call(1).signal.aborted).toBe(false)

    // 旧请求的结果晚到：不采用，也不能把"加载中"提前关掉。
    call(0).resolve(page(100, 3, 3))
    await stale
    expect(list.items.value).toEqual([])
    expect(list.loading.value).toBe(true)
    expect(list.round.value).toBe(0)

    call(1).resolve(page(0, 2, 2))
    await fresh
    expect(list.items.value).toEqual([0, 1])
    expect(list.total.value).toBe(2)
    expect(list.loading.value).toBe(false)
    expect(list.round.value).toBe(1)
  })

  it('ignores a stale failure as well', async () => {
    const { call, list } = setup()
    const stale = list.reset()
    const fresh = list.reset()
    call(0).reject(new Error('cancelled'))
    await stale
    expect(list.error.value).toBeNull()
    call(1).resolve(page(0, 2, 2))
    await fresh
    expect(list.error.value).toBeNull()
    expect(list.items.value).toEqual([0, 1])
  })

  it('drops a following page that arrives after starting over', async () => {
    const { call, list } = setup()
    const first = list.reset()
    call(0).resolve(page(0, 3, 9))
    await first

    const next = list.more()
    const fresh = list.reset()
    expect(call(1).signal.aborted).toBe(true)
    expect(list.loadingMore.value).toBe(false)

    call(1).resolve(page(3, 3, 9))
    await next
    expect(list.items.value).toEqual([0, 1, 2])

    call(2).resolve(page(50, 2, 4))
    await fresh
    expect(list.items.value).toEqual([50, 51])
    expect(list.pageStart.value).toBe(0)
    expect(list.round.value).toBe(2)

    // 从头再来以后，下一页接在新内容后面。
    const more = list.more()
    expect(call(3).offset).toBe(2)
    expect(call(3).signal.aborted).toBe(false)
    call(3).resolve(page(52, 2, 4))
    await more
    expect(list.items.value).toEqual([50, 51, 52, 53])
    expect(list.done.value).toBe(true)
  })

  it('shows the skeleton at once when there is nothing on screen, otherwise only after a delay', async () => {
    vi.useFakeTimers()
    const { call, list } = setup()

    // 页面上还什么都没有：马上显示骨架。
    const first = list.reset()
    expect(list.waiting.value).toBe(true)
    call(0).resolve(page(0, 3, 3))
    await first
    expect(list.waiting.value).toBe(false)

    // 有旧内容垫着，新内容又来得快：不换成骨架，免得闪一下。
    const quick = list.reset()
    expect(list.waiting.value).toBe(false)
    vi.advanceTimersByTime(100)
    expect(list.waiting.value).toBe(false)
    call(1).resolve(page(0, 3, 3))
    await quick
    vi.advanceTimersByTime(1000)
    expect(list.waiting.value).toBe(false)

    // 迟迟没有回来：过一会儿换成骨架，回来以后撤掉。
    const slow = list.reset()
    vi.advanceTimersByTime(139)
    expect(list.waiting.value).toBe(false)
    vi.advanceTimersByTime(1)
    expect(list.waiting.value).toBe(true)
    call(2).resolve(page(0, 3, 3))
    await slow
    expect(list.waiting.value).toBe(false)
  })

  it('does not let the delay of a cancelled load bring the skeleton back', async () => {
    vi.useFakeTimers()
    const { call, list } = setup()
    const first = list.reset()
    call(0).resolve(page(0, 3, 3))
    await first

    const stale = list.reset()
    vi.advanceTimersByTime(100)
    const fresh = list.reset()
    call(2).resolve(page(0, 3, 3))
    await fresh
    // 被取消的那一次原本再过 40 毫秒就要显示骨架。
    vi.advanceTimersByTime(1000)
    expect(list.waiting.value).toBe(false)
    call(1).resolve(page(0, 3, 3))
    await stale
    expect(list.waiting.value).toBe(false)
  })

  it('clears everything and cancels the request under way', async () => {
    const { call, list } = setup()
    const first = list.reset()
    call(0).resolve(page(0, 3, 9))
    await first
    const next = list.more()
    list.clear()
    expect(call(1).signal.aborted).toBe(true)
    expect(list.items.value).toEqual([])
    expect(list.total.value).toBeNull()
    expect(list.loadingMore.value).toBe(false)
    expect(list.done.value).toBe(false)
    call(1).resolve(page(3, 3, 9))
    await next
    expect(list.items.value).toEqual([])
    // 清空之后可以照常从头再取。
    const again = list.reset()
    expect(list.waiting.value).toBe(true)
    call(2).resolve(page(0, 2, 2))
    await again
    expect(list.items.value).toEqual([0, 1])
    expect(list.done.value).toBe(true)
  })

  it('cancels its request when the page that uses it goes away', async () => {
    const scope = effectScope()
    const { call, list } = scope.run(setup) ?? setup()
    const pending = list.reset()
    scope.stop()
    expect(call(0).signal.aborted).toBe(true)
    call(0).resolve(page(0, 3, 3))
    await pending
    expect(list.items.value).toEqual([])
  })
})

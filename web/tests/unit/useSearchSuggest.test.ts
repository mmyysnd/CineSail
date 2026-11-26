import { createPinia, setActivePinia } from 'pinia'
import { effectScope, nextTick } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { SearchItem, SearchPerson, Suggest } from '@/api/types'

// 取数和换页都换成替身：这里只验证"什么时候查、查到的结果怎么用"。
const api = vi.hoisted(() => ({
  fetchSuggest: vi.fn(),
  fetchTrending: vi.fn(),
  reportHit: vi.fn(),
}))
vi.mock('@/api/search', () => ({ ...api, MAX_QUERY: 64 }))

const push = vi.hoisted(() => vi.fn())
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }))

import { useSearchSuggest } from '@/composables/useSearchSuggest'

interface Call {
  q: string
  signal: AbortSignal
  resolve: (data: Suggest) => void
  reject: (reason: unknown) => void
}

function item(id: number, title: string): SearchItem {
  return { id, type: 'movie', libraryId: 1, title, badges: [], art: {}, marks: [] }
}
function person(id: number, name: string): SearchPerson {
  return { id, name, count: 2, marks: [] }
}
function answer(items: SearchItem[], people: SearchPerson[] = [], total = items.length): Suggest {
  return { items, people, total }
}

/** 测试环境没有浏览器的本地存储，用一个内存里的替身。 */
function memoryStorage() {
  const data = new Map<string, string>()
  return {
    getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => void data.set(key, value),
    removeItem: (key: string) => void data.delete(key),
  }
}

describe('useSearchSuggest', () => {
  let calls: Call[]
  let scope: ReturnType<typeof effectScope>

  function start() {
    const search = scope.run(() => useSearchSuggest())
    if (!search) throw new Error('scope is not active')
    return search
  }
  function call(index: number): Call {
    const found = calls[index]
    if (!found) throw new Error(`request #${index} was never made`)
    return found
  }
  /** 输入一段文字并等界面状态更新。 */
  async function type(search: ReturnType<typeof start>, text: string) {
    search.text.value = text
    await nextTick()
  }
  /** 让时间过去，并等已经回来的结果落到状态上。 */
  async function pass(ms: number) {
    await vi.advanceTimersByTimeAsync(ms)
  }

  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('localStorage', memoryStorage())
    setActivePinia(createPinia())
    calls = []
    api.fetchSuggest.mockReset().mockImplementation(
      (q: string, signal: AbortSignal) =>
        new Promise<Suggest>((resolve, reject) => {
          calls.push({ q, signal, resolve, reject })
        }),
    )
    api.fetchTrending.mockReset().mockResolvedValue(['Alpha', 'Bravo'])
    api.reportHit.mockReset()
    push.mockReset()
    scope = effectScope()
  })
  afterEach(() => {
    scope.stop()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('waits for a pause in typing before asking, and asks once', async () => {
    const search = start()
    search.activate()
    await type(search, 'a')
    await pass(100)
    await type(search, 'al')
    await pass(100)
    await type(search, 'alp')
    expect(calls).toHaveLength(0)
    await pass(149)
    expect(calls).toHaveLength(0)
    await pass(1)
    expect(calls.map((c) => c.q)).toEqual(['alp'])
  })

  it('drops the answer to an older query', async () => {
    const search = start()
    search.activate()
    await type(search, 'al')
    await pass(150)
    await type(search, 'alpha')
    expect(call(0).signal.aborted).toBe(true)
    await pass(150)
    call(0).resolve(answer([item(1, 'Old')]))
    await pass(0)
    expect(search.result.value).toBeNull()
    call(1).resolve(answer([item(2, 'Alpha')]))
    await pass(0)
    expect(search.result.value?.items[0]?.title).toBe('Alpha')
    expect(search.answered.value).toBe('alpha')
    expect(search.state.value).toBe('results')
  })

  it('shows what is on hand first, and a skeleton only when the answer is slow', async () => {
    const search = start()
    search.activate()
    expect(search.state.value).toBe('idle')
    await type(search, 'al')
    expect(search.state.value).toBe('idle')
    await pass(399)
    expect(search.state.value).toBe('idle')
    await pass(1)
    expect(search.state.value).toBe('wait')
    call(0).resolve(answer([]))
    await pass(0)
    expect(search.state.value).toBe('none')
  })

  it('reports a failure, then recovers on the next query', async () => {
    const search = start()
    search.activate()
    await type(search, 'al')
    await pass(150)
    call(0).reject(new Error('offline'))
    await pass(0)
    expect(search.state.value).toBe('error')
    await type(search, 'alp')
    await pass(150)
    call(1).resolve(answer([item(1, 'Alpha')]))
    await pass(0)
    expect(search.state.value).toBe('results')
  })

  it('goes back to the starting state when the box is emptied', async () => {
    const search = start()
    search.activate()
    await type(search, 'al')
    await pass(150)
    call(0).resolve(answer([item(1, 'Alpha')]))
    await pass(0)
    await type(search, '   ')
    expect(search.state.value).toBe('idle')
    expect(search.result.value).toBeNull()
    expect(search.options.value).toEqual([])
  })

  it('does not ask while the preview is closed, and asks at once when it opens', async () => {
    const search = start()
    await type(search, 'alpha')
    await pass(1000)
    expect(calls).toHaveLength(0)
    search.activate()
    await pass(0)
    expect(calls.map((c) => c.q)).toEqual(['alpha'])
    // 打开时顺带取"大家在搜"。
    expect(search.trending.value).toEqual(['Alpha', 'Bravo'])
    search.deactivate()
    expect(call(0).signal.aborted).toBe(true)
  })

  it('moves through the results with the arrow keys and wraps around', async () => {
    const search = start()
    search.activate()
    await type(search, 'al')
    await pass(150)
    call(0).resolve(answer([item(1, 'Alpha'), item(2, 'Alto')], [person(9, 'Al Person')], 7))
    await pass(0)
    expect(search.options.value.map((o) => o.kind)).toEqual(['item', 'item', 'person', 'all'])
    expect(search.active.value).toBe(-1)
    search.move(1)
    expect(search.active.value).toBe(0)
    search.move(-1)
    expect(search.active.value).toBe(3)
    search.move(1)
    expect(search.active.value).toBe(0)
    // 接着输入时选中项清掉。
    await type(search, 'alp')
    expect(search.active.value).toBe(-1)
  })

  it('opens the selected result on Enter, counts the click and remembers the search', async () => {
    const search = start()
    search.activate()
    await type(search, 'al')
    await pass(150)
    call(0).resolve(answer([item(1, 'Alpha')], [person(9, 'Al Person')]))
    await pass(0)
    search.move(1)
    expect(search.submit()).toBe(true)
    expect(push).toHaveBeenLastCalledWith('/item/1')
    expect(api.reportHit).toHaveBeenCalledWith(1)
    expect(search.recent.value).toEqual(['al'])

    // 再往下一项是演员：进入这位演员的搜索结果。
    search.move(1)
    expect(search.submit()).toBe(true)
    expect(push).toHaveBeenLastCalledWith({ path: '/search', query: { q: 'Al Person' } })
    expect(search.recent.value).toEqual(['Al Person', 'al'])
    expect(api.reportHit).toHaveBeenCalledTimes(1)
  })

  it('goes to the results page on Enter when nothing is selected', async () => {
    const search = start()
    search.activate()
    expect(search.submit()).toBe(false)
    await type(search, '  流浪 地球 ')
    expect(search.submit()).toBe(true)
    expect(push).toHaveBeenLastCalledWith({ path: '/search', query: { q: '流浪 地球' } })
    expect(search.recent.value[0]).toBe('流浪 地球')
    search.forget()
    expect(search.recent.value).toEqual([])
  })

  it('asks at once for a word picked from the chips', async () => {
    const search = start()
    search.activate()
    search.fill('Bravo')
    await nextTick()
    await pass(0)
    expect(calls.map((c) => c.q)).toEqual(['Bravo'])
    // 之后再打字，仍然先等一等。
    await type(search, 'Bravo 2')
    await pass(149)
    expect(calls).toHaveLength(1)
    await pass(1)
    expect(calls).toHaveLength(2)
  })

  it('cuts an overlong query to the length the server reads', async () => {
    const search = start()
    search.activate()
    await type(search, '长'.repeat(100))
    await pass(150)
    expect(Array.from(call(0).q)).toHaveLength(64)
  })
})

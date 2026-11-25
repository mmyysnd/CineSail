import { effectScope } from 'vue'
import { describe, expect, it } from 'vitest'
import { useAsync } from '@/composables/useAsync'

interface Call {
  signal: AbortSignal
  resolve: (value: string) => void
  reject: (reason: unknown) => void
}

/** 一个由测试决定何时返回、返回什么的取数函数。 */
function setup() {
  const calls: Call[] = []
  const state = useAsync<string>(
    (signal) =>
      new Promise<string>((resolve, reject) => {
        calls.push({ signal, resolve, reject })
      }),
  )
  function call(index: number): Call {
    const found = calls[index]
    if (!found) throw new Error(`request #${index} was never made`)
    return found
  }
  return { calls, call, state }
}

describe('useAsync', () => {
  it('does nothing until asked, then loads', async () => {
    const { calls, call, state } = setup()
    expect(calls).toHaveLength(0)
    expect(state.data.value).toBeUndefined()
    expect(state.loading.value).toBe(false)

    const pending = state.reload()
    expect(state.loading.value).toBe(true)
    call(0).resolve('home')
    await pending
    expect(state.data.value).toBe('home')
    expect(state.loading.value).toBe(false)
    expect(state.error.value).toBeNull()
  })

  it('reports a failure, keeps what it had, and clears the failure on the next try', async () => {
    const { call, state } = setup()
    const first = state.reload()
    call(0).resolve('home')
    await first

    const failure = new Error('offline')
    const second = state.reload()
    call(1).reject(failure)
    await second
    expect(state.error.value).toBe(failure)
    expect(state.data.value).toBe('home')
    expect(state.loading.value).toBe(false)

    const third = state.reload()
    expect(state.error.value).toBeNull()
    expect(state.loading.value).toBe(true)
    call(2).resolve('home again')
    await third
    expect(state.data.value).toBe('home again')
    expect(state.error.value).toBeNull()
  })

  it('lets the latest request win, whichever answer arrives first', async () => {
    const { call, state } = setup()
    const stale = state.reload()
    const fresh = state.reload()
    expect(call(0).signal.aborted).toBe(true)
    expect(call(1).signal.aborted).toBe(false)

    // 旧请求的结果先到：不采用，"加载中"也不提前关掉。
    call(0).resolve('old')
    await stale
    expect(state.data.value).toBeUndefined()
    expect(state.loading.value).toBe(true)

    call(1).resolve('new')
    await fresh
    expect(state.data.value).toBe('new')
    expect(state.loading.value).toBe(false)

    // 旧请求的结果后到：不覆盖新的。
    const slow = state.reload()
    const quick = state.reload()
    call(3).resolve('newest')
    await quick
    call(2).resolve('late')
    await slow
    expect(state.data.value).toBe('newest')
    expect(state.loading.value).toBe(false)
  })

  it('does not report the failure of a request it cancelled', async () => {
    const { call, state } = setup()
    const stale = state.reload()
    const fresh = state.reload()
    call(0).reject(new DOMException('cancelled', 'AbortError'))
    await stale
    expect(state.error.value).toBeNull()
    expect(state.loading.value).toBe(true)
    call(1).resolve('new')
    await fresh
    expect(state.error.value).toBeNull()
    expect(state.data.value).toBe('new')
  })

  it('cancels its request when the page that uses it goes away', async () => {
    const scope = effectScope()
    const { call, state } = scope.run(setup) ?? setup()
    const pending = state.reload()
    scope.stop()
    expect(call(0).signal.aborted).toBe(true)
    call(0).resolve('too late')
    await pending
    expect(state.data.value).toBeUndefined()
    expect(state.error.value).toBeNull()
  })
})

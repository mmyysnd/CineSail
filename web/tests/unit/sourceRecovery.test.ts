import { afterEach, expect, it, vi } from 'vitest'
import { watchForSource } from '@/components/player/sourceRecovery'

afterEach(() => vi.useRealTimers())

it('checks only while waiting and resumes once after the drive returns', async () => {
  vi.useFakeTimers()
  const probe = vi
    .fn()
    .mockResolvedValueOnce(false)
    .mockRejectedValueOnce(new Error())
    .mockResolvedValue(true)
  const recovered = vi.fn()
  const stop = watchForSource(probe, recovered, () => false)
  await vi.advanceTimersByTimeAsync(34000)
  expect(probe).toHaveBeenCalledTimes(2)
  expect(recovered).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(61000)
  expect(probe).toHaveBeenCalledTimes(3)
  expect(recovered).toHaveBeenCalledTimes(1)
  stop()
})

it('cancels an in-flight check when leaving the player and ignores late answers', async () => {
  vi.useFakeTimers()
  let finish!: (ready: boolean) => void
  const result = new Promise<boolean>((resolve) => {
    finish = resolve
  })
  const probe = vi.fn((signal: AbortSignal) => {
    expect(signal.aborted).toBe(false)
    return result
  })
  const recovered = vi.fn()
  const stop = watchForSource(probe, recovered, () => false)
  await vi.advanceTimersByTimeAsync(60000)
  expect(probe).toHaveBeenCalledTimes(1)
  stop()
  expect(probe.mock.calls[0]?.[0].aborted).toBe(true)
  finish(true)
  await vi.advanceTimersByTimeAsync(60000)
  expect(recovered).not.toHaveBeenCalled()
  expect(vi.getTimerCount()).toBe(0)
})

it('does not keep checking a removed or no longer visible item', async () => {
  vi.useFakeTimers()
  const probe = vi.fn().mockRejectedValue(new Error('gone'))
  const failed = vi.fn(() => true)
  watchForSource(probe, vi.fn(), failed)
  await vi.advanceTimersByTimeAsync(60000)
  expect(failed).toHaveBeenCalledOnce()
  expect(probe).toHaveBeenCalledOnce()
})

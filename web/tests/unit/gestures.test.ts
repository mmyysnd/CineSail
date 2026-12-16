import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createGestures, type GestureContext } from '@/components/player/gestures'

function setup(overrides: Partial<GestureContext> = {}) {
  const state = {
    width: 800,
    height: 400,
    touchWide: true,
    locked: false,
    live: false,
    time: 30,
    duration: 200,
    volume: 0.7,
    brightness: 1,
    rate: 1.5,
    seekStep: 10,
    ...overrides,
  }
  const actions = {
    togglePlay: vi.fn(),
    toggleControls: vi.fn(),
    fullscreen: vi.fn(),
    showUnlock: vi.fn(),
    skip: vi.fn(),
    hold: vi.fn(),
    preview: vi.fn(),
    seek: vi.fn(),
    adjust: vi.fn(),
    clear: vi.fn(),
  }
  const gesture = createGestures(actions)
  const point = (x = 200, y = 200, touch = true) => ({ x, y, id: 1, touch })
  const tap = (x = 200, touch = true) => {
    const p = point(x, 200, touch)
    gesture.down(p, state)
    gesture.up(p)
  }
  return { state, actions, gesture, point, tap }
}

describe('画面手势', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })
  it('桌面单击与双击互斥，拖动和按住不触发触屏动作', () => {
    const { state, actions, gesture, point, tap } = setup()
    tap(200, false)
    vi.advanceTimersByTime(300)
    expect(actions.togglePlay).toHaveBeenCalledTimes(1)
    tap(200, false)
    tap(200, false)
    gesture.down(point(200, 200, false), state)
    vi.advanceTimersByTime(600)
    gesture.up(point(400, 200, false))
    expect(actions.fullscreen).toHaveBeenCalledTimes(1)
    expect(actions.togglePlay).toHaveBeenCalledTimes(1)
    expect(actions.hold).not.toHaveBeenCalled()
    expect(actions.seek).not.toHaveBeenCalled()
  })
  it('竖屏先等双击窗口，双击只快进或快退，滑动不触发单击', () => {
    const { state, actions, gesture, point, tap } = setup({ touchWide: false })
    tap()
    expect(actions.toggleControls).not.toHaveBeenCalled()
    vi.advanceTimersByTime(300)
    tap()
    vi.advanceTimersByTime(160)
    tap()
    tap(650)
    tap(650)
    gesture.down(point(), state)
    gesture.up(point(400))
    gesture.down(point(), state)
    gesture.up(point(200, 90))
    vi.runAllTimers()
    expect(actions.toggleControls).toHaveBeenCalledTimes(1)
    expect(actions.skip.mock.calls).toEqual([[-10], [10]])
    expect(actions.seek).not.toHaveBeenCalled()
    expect(actions.adjust).not.toHaveBeenCalled()
  })
  it('触控双击按当前步长跳转，修改后无需重建手势', () => {
    const { state, tap, actions } = setup({ seekStep: 15 })
    tap()
    tap()
    state.seekStep = 300
    tap(650)
    tap(650)
    expect(actions.skip.mock.calls).toEqual([[-15], [300]])
  })
  it('长按后松开、打断、第二指按下均恢复当时的倍速', () => {
    const { state, actions, gesture, point } = setup({ touchWide: false })
    for (const end of [
      () => gesture.up(point()),
      gesture.cancel,
      () => gesture.down({ ...point(), id: 2 }, state),
    ]) {
      gesture.down(point(), state)
      vi.advanceTimersByTime(500)
      gesture.move(point(600))
      end()
    }
    vi.runAllTimers()
    expect(actions.hold.mock.calls).toEqual(
      Array(3)
        .fill([
          [2, true],
          [1.5, false],
        ])
        .flat(),
    )
    expect(actions.toggleControls).not.toHaveBeenCalled()
    expect(actions.seek).not.toHaveBeenCalled()
  })
  it('横滑钳制到边界，按住只预览，松手提交一次，取消不提交', () => {
    const { state, actions, gesture, point } = setup()
    gesture.down(point(), state)
    gesture.move(point(400))
    gesture.move(point(600, 70))
    expect(actions.preview).toHaveBeenLastCalledWith(90, 60)
    expect(actions.seek).not.toHaveBeenCalled()
    gesture.up(point(600, 70))
    gesture.down(point(700), state)
    gesture.move(point(100))
    expect(actions.preview).toHaveBeenLastCalledWith(0, -30)
    gesture.cancel()
    gesture.up(point())
    expect(actions.seek.mock.calls).toEqual([[90]])
    expect(actions.adjust).not.toHaveBeenCalled()
  })
  it('竖滑按起点分左右，锁定方向，忽略斜滑', () => {
    const { state, actions, gesture, point } = setup()
    gesture.down(point(), state)
    gesture.move(point(200, 330))
    gesture.move(point(650, 330))
    gesture.up(point(650, 330))
    gesture.down(point(600), state)
    gesture.move(point(600, 40))
    gesture.up(point(600, 40))
    expect(actions.adjust.mock.calls).toEqual([
      ['brightness', 0.5],
      ['brightness', 0.5],
      ['volume', 1],
    ])
    gesture.down(point(), state)
    gesture.move(point(240, 240))
    gesture.up(point(480, 240))
    expect(actions.seek).not.toHaveBeenCalled()
    expect(actions.adjust).toHaveBeenCalledTimes(3)
  })
  it('短距离斜滑后抬手不触发点击，继续水平滑动可以锁定方向', () => {
    const { state, actions, gesture, point } = setup()
    gesture.down(point(), state)
    gesture.move(point(211, 211))
    gesture.up(point(211, 211))
    vi.runAllTimers()
    expect(actions.toggleControls).not.toHaveBeenCalled()
    expect(actions.seek).not.toHaveBeenCalled()
    gesture.down(point(), state)
    gesture.move(point(211, 211))
    gesture.up(point(400, 215))
    expect(actions.seek).toHaveBeenCalledWith(60)
    expect(actions.adjust).not.toHaveBeenCalled()
  })
  it('锁定后只有轻点唤醒解锁入口，直播不寻址', () => {
    const { state, actions, gesture, point, tap } = setup({ locked: true })
    tap()
    gesture.down(point(), state)
    vi.advanceTimersByTime(600)
    gesture.up(point(600))
    expect(actions.showUnlock).toHaveBeenCalledTimes(1)
    expect(actions.hold).not.toHaveBeenCalled()
    state.locked = false
    state.live = true
    tap()
    tap()
    gesture.down(point(), state)
    gesture.up(point(600))
    expect(actions.skip).not.toHaveBeenCalled()
    expect(actions.seek).not.toHaveBeenCalled()
    expect(actions.preview).not.toHaveBeenCalled()
    expect(actions.toggleControls).not.toHaveBeenCalled()
  })
})

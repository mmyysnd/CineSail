import { clamp } from './media'

const TAP_MS = 280
const HOLD_MS = 450
const SLOP = 12

export interface GestureContext {
  width: number
  height: number
  touchWide: boolean
  locked: boolean
  live: boolean
  time: number
  duration: number
  volume: number
  brightness: number
  rate: number
  seekStep: number
}

interface Point {
  x: number
  y: number
  id: number
  touch: boolean
}

interface Actions {
  togglePlay(): void
  toggleControls(): void
  fullscreen(): void
  showUnlock(): void
  skip(seconds: number): void
  hold(rate: number, active: boolean): void
  preview(target: number, delta: number): void
  seek(target: number): void
  adjust(kind: 'volume' | 'brightness', level: number): void
  clear(): void
}

type Mode = 'pending' | 'direction' | 'hold' | 'seek' | 'brightness' | 'volume' | 'ignored'

function side(x: number, width: number) {
  return x < width / 2 ? 'left' : 'right'
}

/** 坐标来自画面区，边缘由外层排除。每次按下快照起始状态，不把时间更新累加到滑动上。 */
export function createGestures(actions: Actions) {
  let press: (Point & GestureContext & { mode: Mode; double: boolean; target: number }) | undefined
  let tap: Point | undefined
  let timer: ReturnType<typeof setTimeout> | undefined

  function cancel() {
    clearTimeout(timer)
    tap = undefined
    const p = press
    press = undefined
    if (p?.mode === 'hold') actions.hold(p.rate, false)
    if (p) actions.clear()
  }

  function down(point: Point, state: GestureContext) {
    if (press) {
      cancel()
      return
    }
    const double =
      !!tap &&
      tap.touch === point.touch &&
      Math.hypot(tap.x - point.x, tap.y - point.y) <= (point.touch ? 48 : 12) &&
      (!point.touch || side(point.x, state.width) === side(tap.x, state.width))
    clearTimeout(timer)
    tap = undefined
    press = { ...state, ...point, double, mode: 'pending', target: state.time }
    if (point.touch && !state.locked) {
      timer = setTimeout(() => {
        if (press?.mode !== 'pending') return
        press.mode = 'hold'
        actions.hold(2, true)
      }, HOLD_MS)
    }
  }

  function move(point: Point) {
    const p = press
    if (!p || point.id !== p.id || p.mode === 'hold' || p.mode === 'ignored') return
    const dx = point.x - p.x
    const dy = p.y - point.y
    const distance = Math.hypot(dx, dy)
    if (p.mode === 'pending' || p.mode === 'direction') {
      if (distance < SLOP) return
      clearTimeout(timer)
      if (!p.touch || !p.touchWide || p.locked) p.mode = 'ignored'
      else if (Math.abs(dx) > Math.abs(dy) * 1.4) {
        p.mode = !p.live && p.duration > 0 ? 'seek' : 'ignored'
      } else if (Math.abs(dy) > Math.abs(dx) * 1.4) {
        p.mode = side(p.x, p.width) === 'left' ? 'brightness' : 'volume'
      } else {
        // 已经开始滑动但方向还不明朗，即使立刻松手也不算轻点。
        p.mode = distance < SLOP * 2 ? 'direction' : 'ignored'
      }
    }
    if (p.mode === 'seek') {
      p.target = clamp(p.time + (dx / p.width) * Math.min(p.duration, 120), p.duration)
      actions.preview(p.target, p.target - p.time)
    } else if (p.mode === 'brightness' || p.mode === 'volume') {
      actions.adjust(p.mode, clamp(p[p.mode] + dy / (p.height * 0.65), 1, p.mode === 'brightness' ? 0.1 : 0))
    }
  }

  function up(point: Point) {
    const p = press
    if (!p || point.id !== p.id) return
    if (p.mode === 'pending' || p.mode === 'direction' || p.mode === 'seek') move(point)
    clearTimeout(timer)
    press = undefined
    if (p.mode === 'hold') actions.hold(p.rate, false)
    if (p.mode === 'seek') actions.seek(p.target)
    if (p.mode !== 'pending') {
      actions.clear()
      return
    }
    if (p.locked) return actions.showUnlock()
    if (p.double) {
      if (!p.touch) actions.fullscreen()
      else if (!p.live) actions.skip(side(p.x, p.width) === 'left' ? -p.seekStep : p.seekStep)
      return
    }
    tap = point
    timer = setTimeout(() => {
      tap = undefined
      if (p.touch) actions.toggleControls()
      else actions.togglePlay()
    }, TAP_MS)
  }

  return { down, move, up, cancel }
}

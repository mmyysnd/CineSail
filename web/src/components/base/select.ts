// 下拉框（SelectInput）里与界面无关的计算：浮层摆在哪、键盘怎么移动、按键入的字找选项。

/** 浮层与输入框之间的空隙，与 .menu 一致。 */
const GAP = 10
/** 浮层离窗口边缘至少这么远。 */
const EDGE = 12
/** 浮层最高这么高，选项再多就在里面滚动。 */
const MAX_HEIGHT = 320
/** 窗口再矮，浮层也至少留出这么高。 */
const MIN_HEIGHT = 96
/** 翻页键一次移动几项。 */
const PAGE = 8

export interface Anchor {
  left: number
  top: number
  bottom: number
}

export interface Size {
  width: number
  height: number
}

export interface Placement {
  left: number
  /** 向下展开时，浮层顶边到窗口顶边的距离。 */
  top?: number
  /** 向上展开时，浮层底边到窗口底边的距离。 */
  bottom?: number
  maxHeight: number
  up: boolean
}

/**
 * 浮层相对窗口的位置：默认贴着输入框向下展开、左边对齐；下面放不下而上面更宽敞时改为向上。
 * 无论朝哪边都不伸出窗口，放不下的部分在浮层里滚动。
 */
export function placeMenu(anchor: Anchor, menu: Size, viewport: Size): Placement {
  const below = viewport.height - anchor.bottom - GAP - EDGE
  const above = anchor.top - GAP - EDGE
  const up = below < Math.min(menu.height, MAX_HEIGHT) && above > below
  const maxHeight = Math.max(MIN_HEIGHT, Math.min(MAX_HEIGHT, up ? above : below))
  const left = Math.max(EDGE, Math.min(anchor.left, viewport.width - EDGE - menu.width))
  return up
    ? { left, bottom: viewport.height - anchor.top + GAP, maxHeight, up }
    : { left, top: anchor.bottom + GAP, maxHeight, up }
}

/** 方向键、Home、End、翻页键之后指着哪一项：不循环，到头就停住。别的键不动。 */
export function moveActive(key: string, active: number, count: number): number {
  if (count <= 0) return -1
  const last = count - 1
  switch (key) {
    case 'Home':
      return 0
    case 'End':
      return last
    case 'ArrowDown':
      return Math.min(last, active + 1)
    case 'ArrowUp':
      return active < 0 ? last : Math.max(0, active - 1)
    case 'PageDown':
      return Math.min(last, Math.max(0, active) + PAGE)
    case 'PageUp':
      return Math.max(0, active - PAGE)
    default:
      return active
  }
}

/**
 * 按键入的字找选项（不分大小写，按开头匹配），找不到返回 -1。
 * 只按了一个字、或反复按同一个字时，从指着的那一项之后找起，在同一个字开头的几项之间轮换；
 * 连着键入几个不同的字时，从指着的那一项找起。
 */
export function findByText(labels: readonly string[], typed: string, active: number): number {
  const query = typed.toLowerCase()
  const first = query[0]
  if (first === undefined || !labels.length) return -1
  const repeated = [...query].every((ch) => ch === first)
  const needle = repeated ? first : query
  const start = repeated ? active + 1 : Math.max(0, active)
  for (let step = 0; step < labels.length; step++) {
    const at = (start + step) % labels.length
    if (labels[at]?.toLowerCase().startsWith(needle)) return at
  }
  return -1
}

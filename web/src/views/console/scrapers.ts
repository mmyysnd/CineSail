// 分类选用刮削插件时的规则，以及列表拖动排序的位置计算。
// 界面（LibraryDrawer、ScraperList）只管显示和手势，判断都放在这里，便于单独验证。
import type { ScraperPlugin } from '@/api/types'

/** 把列表里的一项从 from 挪到 to，返回新的列表。 */
export function moved<T>(list: readonly T[], from: number, to: number): T[] {
  const next = [...list]
  const [item] = next.splice(from, 1)
  if (item !== undefined) next.splice(to, 0, item)
  return next
}

/** 两个选择是否相同；先后不同也算不同。 */
export function sameScrapers(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((id, index) => id === b[index])
}

/**
 * 抽屉打开时摆出来的选择：单独设置过的分类，取保存的那些里此刻可以选用的，先后不变；
 * 从未设置过的（saved 为 undefined，新建分类也是）使用全部，按「插件」页的顺序。
 */
export function chosenScrapers(
  saved: readonly string[] | undefined,
  plugins: readonly ScraperPlugin[],
): string[] {
  const offered = plugins.map((plugin) => plugin.id)
  if (!saved) return offered
  return saved.filter((id, index) => offered.includes(id) && saved.indexOf(id) === index)
}

/** 列表里各行开始时的先后：选用的在前，按优先顺序；没选用的在后，按「插件」页的顺序。 */
export function scraperRows(chosen: readonly string[], plugins: readonly ScraperPlugin[]): string[] {
  const offered = plugins.map((plugin) => plugin.id)
  const first = chosen.filter((id) => offered.includes(id))
  return [...first, ...offered.filter((id) => !first.includes(id))]
}

/**
 * 保存时发给服务器的选择：界面上选用的在前；保存过、但此刻没法选用（已停用或卸载）的插件
 * 按原来的先后跟在后面。它们现在不起作用，重新启用后照旧生效，不会因为这次保存被悄悄丢掉。
 */
export function scrapersToSave(
  chosen: readonly string[],
  saved: readonly string[] | undefined,
  plugins: readonly ScraperPlugin[],
): string[] {
  const offered = new Set(plugins.map((plugin) => plugin.id))
  const hidden = (saved ?? []).filter((id) => !offered.has(id) && !chosen.includes(id))
  return [...chosen, ...new Set(hidden)]
}

/**
 * 按保存的选择，此刻有没有插件能在"重新读取全部信息"之后把资料刮回来：
 * 选用的插件里要有正在运行、并且提供元数据或海报的。一个都没有时，清掉的资料不会再回来。
 */
export function canRefill(saved: readonly string[] | undefined, plugins: readonly ScraperPlugin[]): boolean {
  return plugins.some(
    (plugin) =>
      plugin.status === 'running' &&
      (!saved || saved.includes(plugin.id)) &&
      plugin.provides.some((point) => point === 'metadata' || point === 'artwork'),
  )
}

// ── 拖动排序：一列高度不一定相同的行

/** 开始拖动时各行顶边的位置、各行的高度，以及相邻两行之间的间隔。 */
export interface RowGeometry {
  tops: readonly number[]
  heights: readonly number[]
  gap: number
}

/** 被拖的那一行排到第 0、1、2…位时，它的顶边各在什么位置。 */
export function dropSlots({ tops, heights, gap }: RowGeometry, from: number): number[] {
  const slots: number[] = []
  let top = tops[0] ?? 0
  heights.forEach((height, index) => {
    if (index === from) return
    slots.push(top)
    top += height + gap
  })
  slots.push(top)
  return slots
}

/** 被拖的行现在的顶边离哪个位置最近，就排到哪个位置。 */
export function nearestSlot(slots: readonly number[], top: number): number {
  let best = 0
  let distance = Infinity
  slots.forEach((slot, index) => {
    const d = Math.abs(slot - top)
    if (d < distance) {
      distance = d
      best = index
    }
  })
  return best
}

/** 把第 from 行挪到第 to 位之后，每一行（按原来的下标）相对原位要移动多少。 */
export function rowShifts({ tops, heights, gap }: RowGeometry, from: number, to: number): number[] {
  const shifts = tops.map(() => 0)
  let top = tops[0] ?? 0
  for (const index of moved(
    tops.map((_, position) => position),
    from,
    to,
  )) {
    shifts[index] = top - (tops[index] ?? 0)
    top += (heights[index] ?? 0) + gap
  }
  return shifts
}

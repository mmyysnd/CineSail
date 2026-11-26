// 搜索高亮：服务端随每条结果给出"哪几段被搜索词命中"（docs/05-api.md 第 6 节），
// 这里只负责照着这些位置把文字切成几段，界面给命中的部分加 <mark>。
// 怎样算命中（不分大小写、全角半角、拼音与首字母等）只在服务端有一份，前端不再重做。

export interface Segment {
  text: string
  hit: boolean
}

/** 一段命中：[起, 止)，是字符串的下标。 */
export type Mark = readonly [start: number, end: number]

/** 把 text 按命中的位置切成几段。位置越界、颠倒或重叠时尽量照样切，不报错。 */
export function segments(text: string, marks: readonly Mark[] | undefined): Segment[] {
  if (!text) return []
  const out: Segment[] = []
  let at = 0
  for (const [from, to] of [...(marks ?? [])].sort((a, b) => a[0] - b[0])) {
    const start = Math.max(at, Math.min(from, text.length))
    const end = Math.min(to, text.length)
    if (end <= start) continue
    if (start > at) out.push({ text: text.slice(at, start), hit: false })
    out.push({ text: text.slice(start, end), hit: true })
    at = end
  }
  if (at < text.length) out.push({ text: text.slice(at), hit: false })
  return out
}

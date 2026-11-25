// 搜索高亮：把一段文字按"哪些部分被搜索词命中"切成几段，界面给命中的部分加 <mark>。
// 比较时的归一化与服务端一致（docs/05-api.md 第 6 节）：不分大小写、全角半角、重音符号，忽略空白与标点。

export interface Segment {
  text: string
  hit: boolean
}

/** 没有对应的分解形式、需要单独换成普通字母的几个字符。 */
const PLAIN: Record<string, string> = {
  ß: 'ss',
  æ: 'ae',
  œ: 'oe',
  ø: 'o',
  đ: 'd',
  ð: 'd',
  þ: 'th',
  ł: 'l',
  ı: 'i',
  ħ: 'h',
  ς: 'σ',
}

// 重音这类附加符号所在的几个区段（与服务端相同）；假名的浊点等不在其中，照常保留。
const DIACRITIC = /[\u0300-\u036f\u1ab0-\u1aff\u1dc0-\u1dff\u20d0-\u20ff\ufe00-\ufe0f\ufe20-\ufe2f]/g
const IGNORED = /[\p{Z}\p{P}\p{S}\p{C}]/u

/** 一个字符归一化之后是哪几个字符；空白、标点这类不参与比较的返回空。 */
function foldChar(char: string): string[] {
  const plain = char.normalize('NFKD').replace(DIACRITIC, '').toLowerCase()
  const out: string[] = []
  for (const c of plain) {
    if (IGNORED.test(c)) continue
    out.push(...(PLAIN[c] ?? c))
  }
  return out
}

/** 归一化后的字符，以及每个字符对应原文里的哪一段。 */
function fold(text: string): { chars: string[]; spans: [start: number, end: number][] } {
  const chars: string[] = []
  const spans: [number, number][] = []
  let at = 0
  for (const char of text) {
    const end = at + char.length
    for (const c of foldChar(char)) {
      chars.push(c)
      spans.push([at, end])
    }
    at = end
  }
  return { chars, spans }
}

/** 搜索词在文字里连续出现的位置；没有时返回 -1。 */
function indexOf(chars: string[], query: string[]): number {
  for (let i = 0; i + query.length <= chars.length; i++) {
    let j = 0
    while (j < query.length && chars[i + j] === query[j]) j++
    if (j === query.length) return i
  }
  return -1
}

/**
 * 把 text 按搜索词切成几段。先找连续出现的那一段（只标第一处）；
 * 没有连续出现、但搜索词的每个字按顺序都在时，逐字标出；都不是就整段不标（比如靠容错才找到的结果）。
 */
export function highlight(text: string, query: string): Segment[] {
  const whole: Segment[] = text ? [{ text, hit: false }] : []
  const q = fold(query).chars
  if (!q.length || !text) return whole
  const { chars, spans } = fold(text)

  let ranges: [number, number][] = []
  const found = indexOf(chars, q)
  if (found >= 0) {
    const first = spans[found]
    const last = spans[found + q.length - 1]
    if (first && last) ranges = [[first[0], last[1]]]
  } else {
    let j = 0
    for (let i = 0; i < chars.length && j < q.length; i++) {
      if (chars[i] !== q[j]) continue
      const span = spans[i]
      if (span) ranges.push(span)
      j++
    }
    if (j < q.length) return whole
  }

  // 相邻或重叠的并成一段（一个字符可能对应归一化后的好几个字符）。
  const merged: [number, number][] = []
  for (const [start, end] of ranges) {
    const prev = merged[merged.length - 1]
    if (prev && start <= prev[1]) prev[1] = Math.max(prev[1], end)
    else merged.push([start, end])
  }
  const segments: Segment[] = []
  let at = 0
  for (const [start, end] of merged) {
    if (start > at) segments.push({ text: text.slice(at, start), hit: false })
    segments.push({ text: text.slice(start, end), hit: true })
    at = end
  }
  if (at < text.length) segments.push({ text: text.slice(at), hit: false })
  return segments
}

import { readPref, writePref } from './storage'

// 最近搜索：只记在这台设备上，每个账户各记各的（没登录的访客合用一份）。最近的在前。

/** 最多留几条。 */
export const RECENT_MAX = 8
/** 一条最长多少个字，与搜索词的长度上限一致。 */
const TEXT_MAX = 64

const key = (userId: number | null) => `cs_recent_searches:${userId ?? 0}`

function tidy(text: string): string {
  return Array.from(text.trim().replace(/\s+/g, ' ')).slice(0, TEXT_MAX).join('')
}

export function readRecent(userId: number | null): string[] {
  try {
    const list: unknown = JSON.parse(readPref(key(userId)) ?? '[]')
    if (!Array.isArray(list)) return []
    return list
      .filter((x): x is string => typeof x === 'string')
      .map(tidy)
      .filter(Boolean)
      .slice(0, RECENT_MAX)
  } catch {
    return []
  }
}

/** 记下一次搜索并返回新的列表：同一个词（不分大小写）只留最新的一次。 */
export function addRecent(userId: number | null, text: string): string[] {
  const query = tidy(text)
  const before = readRecent(userId)
  if (!query) return before
  const same = query.toLocaleLowerCase()
  const list = [query, ...before.filter((x) => x.toLocaleLowerCase() !== same)].slice(0, RECENT_MAX)
  writePref(key(userId), JSON.stringify(list))
  return list
}

export function clearRecent(userId: number | null): void {
  writePref(key(userId), null)
}

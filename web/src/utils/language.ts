/** 界面和媒体轨道共用。中文先看显式脚本，再看地区，裸 zh 不指定字形。 */
export function languageTag(tag?: string) {
  const normalized = (tag ?? '').trim().toLowerCase().replaceAll('_', '-')
  const [primary, ...parts] = normalized.split('-')
  let script = ''
  if (primary === 'zh') {
    for (const part of parts) {
      if (part.length === 1) break // 扩展或私有标签
      if (part === 'hant' || part === 'hans') {
        script = part
        break
      }
      if (part === 'tw' || part === 'hk' || part === 'mo') script = 'hant'
      if (part === 'cn' || part === 'sg') script = 'hans'
    }
  }
  return { normalized, primary, script }
}

/** 与服务端选轨一致。同脚本优先，其次未注明繁简的中文，最后保留主语言回退。 */
export function preferredTrack<T extends { language?: string }>(
  tracks: readonly T[],
  preference: string,
): T | undefined {
  const want = languageTag(preference)
  if (!want.primary) return
  let generic: T | undefined
  let fallback: T | undefined
  for (const track of tracks) {
    const tag = languageTag(track.language)
    if (tag.primary !== want.primary) continue
    if (!want.script || tag.script === want.script) return track
    if (!tag.script) generic ??= track
    fallback ??= track
  }
  return generic ?? fallback
}

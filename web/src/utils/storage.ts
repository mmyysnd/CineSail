/** 本地偏好的读写：统一前缀 cs_，只存偏好。浏览器禁用本地存储时安静地退回默认值。 */

export function readPref(key: string): string | null {
  try {
    return globalThis.localStorage?.getItem(key) ?? null
  } catch {
    return null
  }
}

export function writePref(key: string, value: string | null): void {
  try {
    if (value === null) globalThis.localStorage?.removeItem(key)
    else globalThis.localStorage?.setItem(key, value)
  } catch {
    // 存不进去不影响使用，只是下次打开不记得这次的选择。
  }
}

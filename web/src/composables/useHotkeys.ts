import { onBeforeUnmount, onMounted } from 'vue'

function typing(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  return target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName)
}

/**
 * 页面级快捷键。键名用 KeyboardEvent.key 的写法（如 '/'、'Escape'）。
 * 正在输入文字时只响应 Escape；按住 Ctrl、Alt、Meta 的组合键不处理，留给浏览器。
 */
export function useHotkeys(keys: Record<string, (e: KeyboardEvent) => void>) {
  function onKey(e: KeyboardEvent) {
    if (e.ctrlKey || e.altKey || e.metaKey) return
    const run = keys[e.key]
    if (!run) return
    if (e.key !== 'Escape' && typing(e.target)) return
    run(e)
  }
  onMounted(() => document.addEventListener('keydown', onKey))
  onBeforeUnmount(() => document.removeEventListener('keydown', onKey))
}

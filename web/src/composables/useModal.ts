import { nextTick, onBeforeUnmount, watch, type Ref } from 'vue'

const FOCUSABLE =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

let locks = 0
function lockScroll(on: boolean) {
  locks = Math.max(0, locks + (on ? 1 : -1))
  document.documentElement.classList.toggle('modal-open', locks > 0)
}

/**
 * 弹出层（对话框、抽屉）的通用行为：打开时锁住页面滚动、把焦点移进面板并圈在里面，
 * 按 Esc 关闭；关闭后焦点回到打开它的元素。
 * 面板里带 data-autofocus 的元素优先获得焦点，否则是面板本身（需要 tabindex="-1"）。
 */
export function useModal(open: Ref<boolean>, panel: Ref<HTMLElement | null>, close: () => void) {
  let returnTo: HTMLElement | null = null
  let active = false

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      close()
      return
    }
    const box = panel.value
    if (e.key !== 'Tab' || !box) return
    const items = [...box.querySelectorAll<HTMLElement>(FOCUSABLE)].filter((el) => el.getClientRects().length)
    const first = items[0]
    const last = items[items.length - 1]
    if (!first || !last) {
      e.preventDefault()
      box.focus()
      return
    }
    const at = document.activeElement
    const outside = !box.contains(at)
    if (e.shiftKey && (at === first || at === box || outside)) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && (at === last || outside)) {
      e.preventDefault()
      first.focus()
    }
  }

  function enter() {
    if (active) return
    active = true
    returnTo = document.activeElement instanceof HTMLElement ? document.activeElement : null
    lockScroll(true)
    // 用捕获阶段：弹出层叠在别的弹出层上时，最上面的先处理。
    document.addEventListener('keydown', onKey, true)
    void nextTick(() => {
      const box = panel.value
      ;(box?.querySelector<HTMLElement>('[data-autofocus]') ?? box)?.focus()
    })
  }

  function leave() {
    if (!active) return
    active = false
    lockScroll(false)
    document.removeEventListener('keydown', onKey, true)
    returnTo?.focus()
    returnTo = null
  }

  watch(open, (now) => (now ? enter() : leave()), { immediate: true, flush: 'post' })
  onBeforeUnmount(leave)
}

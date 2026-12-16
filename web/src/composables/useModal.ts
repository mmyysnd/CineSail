import { nextTick, onBeforeUnmount, watch, type Ref } from 'vue'

const FOCUSABLE =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

let locks = 0
/** 打开着的弹出层，后打开的在后面。键盘只交给最上面那一个：抽屉里再弹出对话框时，Esc 只关对话框。 */
const stack: symbol[] = []
function lockScroll(on: boolean) {
  locks = Math.max(0, locks + (on ? 1 : -1))
  document.documentElement.classList.toggle('modal-open', locks > 0)
}

/**
 * 弹出层（对话框、抽屉）的通用行为：打开时锁住页面滚动、把焦点移进面板并圈在里面，
 * 按 Esc 关闭；关闭后焦点回到打开它的元素。
 * 面板里带 data-autofocus 的元素优先获得焦点，否则是面板本身（需要 tabindex="-1"）。
 * 多个面板共用一个返回入口时，由外层管理焦点恢复。
 */
export function useModal(
  open: Ref<boolean>,
  panel: Ref<HTMLElement | null>,
  close: () => void,
  { restoreFocus = true } = {},
) {
  let returnTo: HTMLElement | null = null
  let active = false
  const id = Symbol('modal')

  function onKey(e: KeyboardEvent) {
    if (stack[stack.length - 1] !== id) return
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      close()
      return
    }
    const box = panel.value
    if (e.key !== 'Tab' || !box) return
    const items = [...box.querySelectorAll<HTMLElement>(FOCUSABLE)].filter(
      (el) =>
        el.tabIndex >= 0 &&
        !el.closest('[inert]') &&
        el.getClientRects().length &&
        getComputedStyle(el).visibility === 'visible',
    )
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
    stack.push(id)
    if (restoreFocus && document.activeElement instanceof HTMLElement) returnTo = document.activeElement
    lockScroll(true)
    // 用捕获阶段：赶在页面里其他按键处理之前。
    document.addEventListener('keydown', onKey, true)
    void nextTick(() => {
      if (!active) return
      const box = panel.value
      ;(box?.querySelector<HTMLElement>('[data-autofocus]') ?? box)?.focus()
    })
  }

  function leave() {
    if (!active) return
    active = false
    const at = stack.indexOf(id)
    if (at >= 0) stack.splice(at, 1)
    lockScroll(false)
    document.removeEventListener('keydown', onKey, true)
    returnTo?.focus()
    returnTo = null
  }

  watch(open, (now) => (now ? enter() : leave()), { immediate: true, flush: 'post' })
  onBeforeUnmount(leave)
}

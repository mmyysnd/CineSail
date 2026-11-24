import { nextTick, onBeforeUnmount, ref, type Ref } from 'vue'

/**
 * 浮层菜单的开合与键盘操作：点击外部或按 Esc 关闭并把焦点还给触发按钮；
 * 方向键、Home、End 在菜单项之间移动；焦点离开后自动收起。
 * 约定：触发元素带 aria-haspopup，菜单项带 .menu-item 类。
 */
export function usePopover(root: Ref<HTMLElement | null>) {
  const open = ref(false)

  const trigger = () => root.value?.querySelector<HTMLElement>('[aria-haspopup]') ?? null
  const items = () => [
    ...(root.value?.querySelectorAll<HTMLElement>('.menu .menu-item:not([disabled])') ?? []),
  ]

  function onOutside(e: Event) {
    if (root.value && e.target instanceof Node && !root.value.contains(e.target)) close(false)
  }

  function show(focusItem = false) {
    if (open.value) return
    open.value = true
    document.addEventListener('pointerdown', onOutside, true)
    if (focusItem) {
      void nextTick(() => {
        const list = items()
        ;(list.find((el) => el.getAttribute('aria-checked') === 'true') ?? list[0])?.focus()
      })
    }
  }

  function close(refocus = true) {
    if (!open.value) return
    open.value = false
    document.removeEventListener('pointerdown', onOutside, true)
    if (refocus && root.value?.contains(document.activeElement)) trigger()?.focus()
  }

  /** 用键盘触发（事件的 detail 为 0）时，打开后焦点直接落到菜单项上。 */
  function toggle(e?: MouseEvent) {
    if (open.value) close()
    else show(e?.detail === 0)
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      if (!open.value) return
      e.stopPropagation()
      close()
      return
    }
    if (e.key === 'Tab') {
      close()
      return
    }
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) return
    e.preventDefault()
    if (!open.value) {
      show(true)
      return
    }
    const list = items()
    if (!list.length) return
    const at = list.indexOf(document.activeElement as HTMLElement)
    let next = at
    if (e.key === 'Home') next = 0
    else if (e.key === 'End') next = list.length - 1
    else if (e.key === 'ArrowDown') next = at < 0 ? 0 : (at + 1) % list.length
    else next = at < 0 ? list.length - 1 : (at - 1 + list.length) % list.length
    list[next]?.focus()
  }

  function onFocusout(e: FocusEvent) {
    const to = e.relatedTarget
    if (open.value && to instanceof Node && !root.value?.contains(to)) close(false)
  }

  onBeforeUnmount(() => document.removeEventListener('pointerdown', onOutside, true))

  return { open, show, close, toggle, onKeydown, onFocusout }
}

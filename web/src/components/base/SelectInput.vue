<script setup lang="ts" generic="T extends string">
// 下拉框。不用浏览器原生的 <select>：它展开后的菜单样式改不了，深浅主题下也各是各的样子。
// 外观沿用输入框；展开的浮层与站内其他菜单同款，挂在 <body> 下，不会被抽屉或模块裁掉。
// 焦点始终留在输入框上，浮层里指着哪一项用 aria-activedescendant 告诉读屏。
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import Icon from './Icon.vue'
import { findByText, moveActive, placeMenu, type Placement } from './select'

defineOptions({ inheritAttrs: false })

const props = defineProps<{
  options: readonly { value: T; label: string }[]
  invalid?: boolean
  disabled?: boolean
  describedby?: string
}>()

const model = defineModel<T>({ required: true })

/** 连着键入的字隔这么久没有下一个，就从头算起。 */
const TYPE_RESET_MS = 600
const MOVE_KEYS = ['ArrowDown', 'ArrowUp', 'Home', 'End', 'PageDown', 'PageUp']

const uid = useId()
const trigger = ref<HTMLButtonElement | null>(null)
const menu = ref<HTMLElement | null>(null)
/** 浮层里装着选项的那一层：选项多到放不下时，是它在滚动。 */
const list = ref<HTMLElement | null>(null)
const open = ref(false)
/** 键盘或鼠标正指着的那一项。 */
const active = ref(-1)
/** 展开那一刻输入框的宽度：浮层至少这么宽。 */
const width = ref(0)
/** 浮层的位置；量好之前先不显示。 */
const place = ref<Placement>()
let typed = ''
let typedTimer: ReturnType<typeof setTimeout> | undefined
/** 鼠标或手指正按在浮层里：这期间输入框失去焦点不算离开。 */
let pressing = false
/** 包着它的 <label>（Field 就是这样包的）。 */
let wrap: HTMLLabelElement | null = null

const selected = computed(() => props.options.findIndex((option) => option.value === model.value))
const label = computed(() => props.options[selected.value]?.label ?? '')
const optionId = (index: number) => `${uid}-${index}`

const menuStyle = computed(() => {
  const at = place.value
  const minWidth = `${width.value}px`
  if (!at) return { minWidth, left: '0', top: '0', visibility: 'hidden' as const }
  return {
    minWidth,
    left: `${at.left}px`,
    top: at.top === undefined ? undefined : `${at.top}px`,
    bottom: at.bottom === undefined ? undefined : `${at.bottom}px`,
    maxHeight: `${at.maxHeight}px`,
  }
})

function show(at = selected.value) {
  const el = trigger.value
  if (open.value || props.disabled || !el || !props.options.length) return
  active.value = at >= 0 ? at : 0
  place.value = undefined
  open.value = true
  // 有的浏览器点按钮不给焦点；不滚动页面，免得刚展开就被"页面滚动了"收起。
  el.focus({ preventScroll: true })
  // Esc 在 window 上抢先处理：抽屉、对话框的按键处理挂在 document 上，这样 Esc 只收起浮层。
  window.addEventListener('keydown', onEscape, true)
  window.addEventListener('scroll', onScroll, true)
  window.addEventListener('resize', locate)
  window.addEventListener('pointerup', onRelease, true)
  window.addEventListener('pointercancel', onRelease, true)
  document.addEventListener('pointerdown', onPress, true)
  void locate().then(reveal)
}

function hide() {
  if (!open.value) return
  open.value = false
  typed = ''
  pressing = false
  window.removeEventListener('keydown', onEscape, true)
  window.removeEventListener('scroll', onScroll, true)
  window.removeEventListener('resize', locate)
  window.removeEventListener('pointerup', onRelease, true)
  window.removeEventListener('pointercancel', onRelease, true)
  document.removeEventListener('pointerdown', onPress, true)
}

function pick(index: number) {
  const option = props.options[index]
  if (option) model.value = option.value
  // 选完焦点仍在输入框上，可以接着用键盘。
  trigger.value?.focus({ preventScroll: true })
  hide()
}

/**
 * 给浮层定位置：先让它至少与输入框一样宽，等它进了页面量出本来的大小，再决定摆在哪。
 * 展开时定一次；窗口大小变了（转屏、手机键盘收起）再定一次，不因此收起。
 */
async function locate() {
  const el = trigger.value
  if (!el) return
  width.value = el.offsetWidth
  await nextTick()
  const box = menu.value
  const items = list.value
  if (!open.value || !box || !items) return
  // 浮层本来要多高：全部选项的高度，加上浮层自己四周的留白。
  const frame = box.offsetHeight - items.clientHeight
  place.value = placeMenu(
    el.getBoundingClientRect(),
    { width: box.offsetWidth, height: items.scrollHeight + frame },
    { width: document.documentElement.clientWidth, height: document.documentElement.clientHeight },
  )
  await nextTick()
}

function reveal() {
  const items = list.value
  const item = items?.children[active.value]
  if (!items || !(item instanceof HTMLElement)) return
  const top = item.offsetTop
  const bottom = top + item.offsetHeight
  if (top < items.scrollTop) items.scrollTop = top
  else if (bottom > items.scrollTop + items.clientHeight) items.scrollTop = bottom - items.clientHeight
}

function point(index: number) {
  active.value = index
  reveal()
}

function onClick() {
  if (open.value) hide()
  else show()
}

function onKeydown(event: KeyboardEvent) {
  if (props.disabled) return
  const count = props.options.length
  if (event.key === 'Tab') {
    // 与原生下拉一致：带着指着的那一项离开。
    if (open.value) pick(active.value)
    return
  }
  if (event.key === 'Enter' || event.key === ' ') {
    event.preventDefault()
    if (!open.value) show()
    else if (event.key === ' ' && typed) type(' ')
    else pick(active.value)
    return
  }
  if (MOVE_KEYS.includes(event.key)) {
    event.preventDefault()
    if (open.value) {
      point(moveActive(event.key, active.value, count))
    } else if (event.key === 'Home') {
      show(0)
    } else if (event.key === 'End') {
      show(count - 1)
    } else {
      show()
    }
    return
  }
  if (event.key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) type(event.key)
}

function type(char: string) {
  clearTimeout(typedTimer)
  typed += char
  typedTimer = setTimeout(() => (typed = ''), TYPE_RESET_MS)
  const hit = findByText(
    props.options.map((option) => option.label),
    typed,
    open.value ? active.value : selected.value,
  )
  if (hit < 0) return
  if (open.value) point(hit)
  else show(hit)
}

function onEscape(event: KeyboardEvent) {
  if (event.key !== 'Escape') return
  event.preventDefault()
  event.stopPropagation()
  hide()
}

/** 页面或抽屉滚动了，浮层不再对着输入框：收起。浮层自己里面的滚动不算。 */
function onScroll(event: Event) {
  if (event.target instanceof Node && menu.value?.contains(event.target)) return
  hide()
}

/** 按在别处就收起；按在浮层里是要选东西，按在输入框上由它自己的点击处理。 */
function onPress(event: PointerEvent) {
  const el = trigger.value
  const target = event.target
  if (!el || !(target instanceof Node)) return
  if (menu.value?.contains(target)) {
    pressing = true
    return
  }
  if (el.contains(target)) return
  hide()
}

/** 松开了：按在浮层里的那一下如果把焦点带走了（有的手机浏览器会），还给输入框。 */
function onRelease() {
  if (!pressing) return
  pressing = false
  if (open.value) trigger.value?.focus({ preventScroll: true })
}

/** 焦点离开输入框就收起；按在浮层里选东西的那一下不算。 */
function onBlur() {
  if (!pressing) hide()
}

/**
 * 点在 <label> 的文字（字段名称、说明）上：浏览器会替它补点一下输入框，那一下会把浮层展开。
 * 这里拦下来，只把焦点交给输入框，与原生下拉一致。点在输入框自己或标签里别的控件上不归这里管。
 */
function onLabelClick(event: MouseEvent) {
  const el = trigger.value
  const target = event.target
  if (!el || !(target instanceof Element) || wrap?.control !== el) return
  if (target.closest('button, input, select, textarea, a')) return
  event.preventDefault()
  if (!props.disabled) el.focus()
}

onMounted(() => {
  wrap = trigger.value?.closest('label') ?? null
  wrap?.addEventListener('click', onLabelClick)
})
watch(
  () => props.disabled,
  (off) => {
    if (off) hide()
  },
)
onBeforeUnmount(() => {
  hide()
  clearTimeout(typedTimer)
  wrap?.removeEventListener('click', onLabelClick)
})
</script>

<template>
  <button
    ref="trigger"
    v-bind="$attrs"
    type="button"
    class="input select"
    role="combobox"
    aria-haspopup="listbox"
    :aria-expanded="open"
    :aria-controls="open ? `${uid}-list` : undefined"
    :aria-activedescendant="open && active >= 0 ? optionId(active) : undefined"
    :aria-invalid="invalid || undefined"
    :aria-describedby="describedby"
    :disabled="disabled"
    @click="onClick"
    @keydown="onKeydown"
    @keyup.space.prevent
    @blur="onBlur"
  >
    <span>{{ label }}</span>
    <Icon name="chevD" :size="18" />
  </button>
  <Teleport to="body">
    <Transition name="select-menu">
      <!-- 按下时不让焦点离开输入框：选项靠点击选中，键盘操作一直由输入框接着。 -->
      <div
        v-if="open"
        ref="menu"
        class="select-menu"
        :class="{ up: place?.up }"
        :style="menuStyle"
        @mousedown.prevent
      >
        <div :id="`${uid}-list`" ref="list" class="select-list" role="listbox">
          <div
            v-for="(option, index) in options"
            :id="optionId(index)"
            :key="option.value"
            class="select-opt"
            :class="{ on: index === selected, active: index === active }"
            role="option"
            :aria-selected="index === selected"
            @pointermove="active = index"
            @click="pick(index)"
          >
            <span>{{ option.label }}</span>
            <Icon name="check" :size="16" />
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style>
/* 输入框本身：样子沿用 .input；箭头是排在文字右边的图标，位置固定，不随聚焦、展开改变。 */
.select {
  display: flex;
  align-items: center;
  gap: 10px;
  padding-right: 14px;
  text-align: left;
  cursor: pointer;
}
.select > span {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.select > svg {
  color: var(--text-3);
}

/* 展开的浮层：与 .menu 同款的玻璃底、圆角与投影，颜色都随主题。
   层级在抽屉（90）之上、确认对话框的遮罩（100）之下。
   选项装在里面的 .select-list 里：放不下时是它在滚动，滚动条落在留白以内，不会被圆角切掉。 */
.select-menu {
  position: fixed;
  z-index: 95;
  display: flex;
  flex-direction: column;
  max-width: calc(100vw - 24px);
  padding: 6px;
  border-radius: var(--r-m);
  background: var(--glass-strong);
  -webkit-backdrop-filter: saturate(180%) blur(30px);
  backdrop-filter: saturate(180%) blur(30px);
  box-shadow: var(--shadow-pop);
  transform-origin: top left;
}
.select-menu.up {
  transform-origin: bottom left;
}
.select-menu-enter-active {
  transition:
    opacity var(--t-fast),
    transform var(--t-mid) var(--ease-out);
}
.select-menu-leave-active {
  pointer-events: none;
  transition: opacity var(--t-fast);
}
.select-menu-enter-from {
  opacity: 0;
  transform: translateY(-6px) scale(0.97);
}
.select-menu.up.select-menu-enter-from {
  transform: translateY(6px) scale(0.97);
}
.select-menu-leave-to {
  opacity: 0;
}
.select-list {
  position: relative;
  min-height: 0;
  overflow: hidden auto;
  overscroll-behavior: contain;
}
.select-opt {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 12px;
  border-radius: 10px;
  font-size: var(--fs-13);
  font-weight: 500;
  cursor: pointer;
}
.select-opt.active {
  background: var(--fill);
}
.select-opt > span {
  flex: 1;
  min-width: 0;
}
.select-opt > svg {
  color: var(--accent);
  opacity: 0;
}
.select-opt.on > svg {
  opacity: 1;
}
</style>

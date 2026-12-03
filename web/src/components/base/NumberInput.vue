<script setup lang="ts">
// 数字输入框。不用 type="number"：它带着上下小箭头，滚轮滚过会改数，还收 e、+、- 这些字符。
// 这里是一个只收数字的文本框，手机上弹出数字键盘；单位（GB、天…）写在框内右侧。
// 只管"填进来的是不是数字"；范围在没填时作为提示显示在框里，填得对不对由用它的表单检查并提示。
import { onBeforeUnmount, ref, watch } from 'vue'
import { cleanNumberText, numberLength, numberText, parseNumberText } from '@/utils/number'

defineOptions({ inheritAttrs: false })

const props = withDefaults(
  defineProps<{
    /** 能填的范围：没填时显示在框里；最大值还决定最多可以填几位。 */
    min: number
    max: number
    /** 允许几位小数；0 表示只收整数。 */
    decimals?: number
    /** 写在框内右侧的单位。 */
    unit?: string
    invalid?: boolean
    disabled?: boolean
    describedby?: string
  }>(),
  { decimals: 0 },
)

/** 填着的数值；没填时是 NaN。 */
const model = defineModel<number>({ required: true })

const input = ref<HTMLInputElement | null>(null)
const unitEl = ref<HTMLElement | null>(null)
const text = ref(numberText(model.value))
/** 单位占去的宽度：输入的文字让出这么多，不和单位叠在一起。 */
const unitWidth = ref(0)
let observer: ResizeObserver | undefined

// 外面换了数值（撤销、重新载入）：改成新数值的写法。自己正在填的不动，"1." 这样填到一半的也留着。
watch(model, (value) => {
  if (!Object.is(parseNumberText(text.value), value)) text.value = numberText(value)
})

function onInput(event: Event) {
  // 输入法还在组字：等它确定了再整理，否则会打断输入。
  if (event instanceof InputEvent && event.isComposing) return
  const el = input.value
  if (!el) return
  const next = cleanNumberText(el.value, props.decimals)
  if (next !== el.value) {
    // 去掉了不该有的字符：光标留在原来那个数字后面，不跳到末尾。
    const caret = cleanNumberText(
      el.value.slice(0, el.selectionStart ?? el.value.length),
      props.decimals,
    ).length
    el.value = next
    el.setSelectionRange(caret, caret)
  }
  text.value = next
  model.value = parseNumberText(next)
}

function measure() {
  unitWidth.value = unitEl.value?.offsetWidth ?? 0
}

// 单位的宽度随语言、字体变化，跟着量；量不了的环境里就按出现时的宽度算。
watch(
  unitEl,
  (el) => {
    observer?.disconnect()
    observer = undefined
    if (el && typeof ResizeObserver !== 'undefined') {
      observer = new ResizeObserver(measure)
      observer.observe(el)
    }
    measure()
  },
  { flush: 'post' },
)
onBeforeUnmount(() => observer?.disconnect())

defineExpose({
  /** 把焦点交给输入框并选中已有的数字，接着键入就是替换。 */
  focus: () => {
    input.value?.focus()
    input.value?.select()
  },
})
</script>

<template>
  <div class="num">
    <input
      ref="input"
      v-bind="$attrs"
      class="input"
      type="text"
      :inputmode="decimals > 0 ? 'decimal' : 'numeric'"
      :value="text"
      :maxlength="numberLength(max, decimals)"
      :placeholder="`${min}–${max}`"
      :disabled="disabled"
      :aria-invalid="invalid || undefined"
      :aria-describedby="describedby"
      :style="unitWidth ? { paddingRight: `${unitWidth}px` } : undefined"
      autocomplete="off"
      spellcheck="false"
      @input="onInput"
      @compositionend="onInput"
    />
    <span v-if="unit" ref="unitEl" class="num-unit">{{ unit }}</span>
  </div>
</template>

<style>
.num {
  position: relative;
}
/* 单位压在输入框右端，左右留白与输入框自己的留白一致；点它等于点输入框。 */
.num-unit {
  position: absolute;
  top: 0;
  right: 0;
  bottom: 0;
  display: flex;
  align-items: center;
  padding: 0 16px 0 8px;
  font-size: var(--fs-13);
  color: var(--text-3);
  pointer-events: none;
}
.num > .input:disabled + .num-unit {
  opacity: 0.4;
}
</style>

<script setup lang="ts" generic="T extends string">
import Icon from './Icon.vue'
import type { IconName } from './icons'

const props = defineProps<{
  options: readonly { value: T; label: string; icon?: IconName }[]
  /** 这组选项是用来选什么的（读屏名称）。 */
  label: string
  disabled?: boolean
}>()

const model = defineModel<T>({ required: true })
/** 用户亲手选了一项。带上点击事件，便于从点击位置展开过渡（切换主题时）。 */
const emit = defineEmits<{ pick: [value: T, event?: MouseEvent] }>()

function choose(value: T, event?: MouseEvent) {
  if (value === model.value) return
  model.value = value
  emit('pick', value, event)
}

// 单选组的键盘操作：方向键在选项间移动并直接选中。
function onKey(e: KeyboardEvent, index: number) {
  const step =
    e.key === 'ArrowRight' || e.key === 'ArrowDown'
      ? 1
      : e.key === 'ArrowLeft' || e.key === 'ArrowUp'
        ? -1
        : 0
  if (!step) return
  e.preventDefault()
  const count = props.options.length
  const next = (index + step + count) % count
  const option = props.options[next]
  if (!option) return
  choose(option.value)
  const group = (e.currentTarget as HTMLElement).parentElement
  ;(group?.children[next] as HTMLElement | undefined)?.focus()
}
</script>

<template>
  <div class="seg" role="radiogroup" :aria-label="label">
    <button
      v-for="(o, i) in options"
      :key="o.value"
      type="button"
      role="radio"
      :class="{ on: o.value === model }"
      :aria-checked="o.value === model"
      :tabindex="o.value === model ? 0 : -1"
      :disabled="disabled"
      @click="choose(o.value, $event)"
      @keydown="onKey($event, i)"
    >
      <Icon v-if="o.icon" :name="o.icon" :size="15" />
      {{ o.label }}
    </button>
  </div>
</template>

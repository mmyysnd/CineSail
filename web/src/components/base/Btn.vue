<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink, type RouteLocationRaw } from 'vue-router'
import Icon from './Icon.vue'
import type { IconName } from './icons'

const props = withDefaults(
  defineProps<{
    /** 默认是次要按钮；solid 主操作，accent 强调，danger 危险操作，ghost 无底。 */
    variant?: 'solid' | 'accent' | 'danger' | 'ghost'
    size?: 'sm' | 'lg'
    block?: boolean
    icon?: IconName
    iconSize?: number
    /** 提交中：图标转圈，不可再点。 */
    busy?: boolean
    disabled?: boolean
    type?: 'button' | 'submit'
    /** 传入后渲染为站内链接。 */
    to?: RouteLocationRaw
  }>(),
  { type: 'button', iconSize: 18 },
)

const shownIcon = computed<IconName | undefined>(() => (props.busy ? 'refresh' : props.icon))
const off = computed(() => props.disabled || props.busy)
const bind = computed(() =>
  props.to
    ? { to: props.to, 'aria-disabled': off.value || undefined, tabindex: off.value ? -1 : undefined }
    : { type: props.type, disabled: off.value },
)
</script>

<template>
  <component
    :is="to ? RouterLink : 'button'"
    class="btn"
    :class="[variant, size, { block, busy }]"
    v-bind="bind"
    :aria-busy="busy || undefined"
  >
    <Icon v-if="shownIcon" :name="shownIcon" :size="iconSize" />
    <slot />
  </component>
</template>

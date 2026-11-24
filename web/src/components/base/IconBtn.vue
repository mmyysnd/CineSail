<script setup lang="ts">
import { RouterLink, type RouteLocationRaw } from 'vue-router'
import Icon from './Icon.vue'
import type { IconName } from './icons'

withDefaults(
  defineProps<{
    icon: IconName
    /** 只有图标的按钮必须有读屏文字。 */
    label: string
    iconSize?: number
    filled?: boolean
    /** 压在图片上时使用的玻璃底。 */
    glassy?: boolean
    large?: boolean
    disabled?: boolean
    to?: RouteLocationRaw
  }>(),
  { iconSize: 20 },
)
</script>

<template>
  <component
    :is="to ? RouterLink : 'button'"
    class="ibtn"
    :class="{ filled, glassy, lg: large }"
    v-bind="to ? { to } : { type: 'button', disabled }"
    :aria-label="label"
    :title="label"
  >
    <Icon :name="icon" :size="iconSize" />
  </component>
</template>

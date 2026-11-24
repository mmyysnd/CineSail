<script setup lang="ts">
import Icon from '@/components/base/Icon.vue'
import type { IconName } from '@/components/base/icons'

withDefaults(
  defineProps<{
    icon: IconName
    title: string
    text?: string
    /** 出错的语气：图标用警示色。 */
    bad?: boolean
    /** 标题的层级：作为整页主体时用 h1。 */
    heading?: 'h1' | 'h2' | 'h3'
  }>(),
  { heading: 'h3' },
)
</script>

<template>
  <div class="empty">
    <div class="empty-ic" :class="{ bad }"><Icon :name="icon" :size="30" /></div>
    <component :is="heading" class="empty-t">{{ title }}</component>
    <p v-if="text || $slots.text">
      <slot name="text">{{ text }}</slot>
    </p>
    <slot />
  </div>
</template>

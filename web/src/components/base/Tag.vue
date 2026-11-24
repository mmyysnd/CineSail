<script setup lang="ts">
import Icon from './Icon.vue'
import type { IconName } from './icons'

defineProps<{
  /** 语义色：good 正常、warn 提醒、bad 出错、info 信息、gold 强调。不传为中性。 */
  tone?: 'good' | 'warn' | 'bad' | 'info' | 'gold'
  icon?: IconName
}>()
</script>

<template>
  <span class="tag" :class="tone">
    <Icon v-if="icon" :name="icon" :size="12" />
    <slot />
  </span>
</template>

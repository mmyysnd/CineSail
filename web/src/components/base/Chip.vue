<script setup lang="ts">
import Icon from './Icon.vue'
import type { IconName } from './icons'

defineProps<{
  /** 选中。 */
  on?: boolean
  icon?: IconName
  /** 跟在文字后面的数量。 */
  count?: number
  disabled?: boolean
}>()
</script>

<template>
  <button type="button" class="chip" :class="{ on }" :aria-pressed="on" :disabled="disabled">
    <Icon v-if="icon" :name="icon" :size="16" />
    <slot />
    <i v-if="count !== undefined">{{ count }}</i>
  </button>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { fillIcons, strokeIcons, type IconName } from './icons'

const props = withDefaults(defineProps<{ name: IconName; size?: number }>(), { size: 20 })

const filled = computed(() => props.name in fillIcons)
const body = computed(() =>
  filled.value
    ? fillIcons[props.name as keyof typeof fillIcons]
    : strokeIcons[props.name as keyof typeof strokeIcons],
)
</script>

<template>
  <!-- 内容是 icons.ts 里内置的静态路径数据，不含任何外部输入。 -->
  <!-- eslint-disable vue/no-v-html -->
  <svg
    v-if="filled"
    :width="size"
    :height="size"
    viewBox="0 0 24 24"
    fill="currentColor"
    aria-hidden="true"
    v-html="body"
  />
  <svg
    v-else
    :width="size"
    :height="size"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="1.75"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
    v-html="body"
  />
</template>

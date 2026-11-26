<script setup lang="ts">
import { computed } from 'vue'
import { type Mark, segments } from '@/utils/highlight'

const props = defineProps<{
  text: string
  /** 被搜索词命中的各段（接口随结果给出）；这些部分用强调色标出。 */
  marks?: readonly Mark[]
}>()

const parts = computed(() => segments(props.text, props.marks))
</script>

<template>
  <template v-for="(part, i) in parts" :key="i">
    <mark v-if="part.hit">{{ part.text }}</mark>
    <template v-else>{{ part.text }}</template>
  </template>
</template>

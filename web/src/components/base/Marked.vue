<script setup lang="ts">
import { computed } from 'vue'
import { highlight } from '@/utils/highlight'

const props = defineProps<{
  text: string
  /** 搜索词；被它命中的部分用强调色标出。 */
  query: string
}>()

const segments = computed(() => highlight(props.text, props.query))
</script>

<template>
  <template v-for="(segment, i) in segments" :key="i">
    <mark v-if="segment.hit">{{ segment.text }}</mark>
    <template v-else>{{ segment.text }}</template>
  </template>
</template>

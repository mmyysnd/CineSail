<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink, type RouteLocationRaw } from 'vue-router'
import type { ItemCard } from '@/api/types'
import Icon from '@/components/base/Icon.vue'
import { cardSubtitle, progressPercent, resumeSubtitle } from '@/utils/format'
import Art from './Art.vue'

const props = defineProps<{
  item: ItemCard
  /** 点击后去哪里（详情页，或直接续播）。 */
  to: RouteLocationRaw
  /** "继续观看"形态：显示进度条与剩余时间。 */
  resume?: boolean
}>()

const progress = computed(() => (props.resume && props.item.user ? progressPercent(props.item.user) : null))
</script>

<template>
  <RouterLink class="card wide" :to="to">
    <div class="wrap">
      <Art :src="item.art.backdrop ?? item.art.thumb" :title="item.title" :sub="item.year" shape="wide" />
      <span class="wplay"><Icon name="play" :size="22" /></span>
      <div v-if="progress !== null" class="prog"><i :style="{ width: `${progress}%` }" /></div>
    </div>
    <div class="card-t">{{ item.title }}</div>
    <div class="card-s">{{ resume ? resumeSubtitle(item) : cardSubtitle(item) }}</div>
  </RouterLink>
</template>

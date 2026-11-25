<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink, type RouteLocationRaw } from 'vue-router'
import type { ItemCard } from '@/api/types'
import Icon from '@/components/base/Icon.vue'
import { cardSubtitle, progressPercent, resumeSubtitle } from '@/utils/format'
import { wideImage } from '@/utils/image'
import Art from './Art.vue'

const props = defineProps<{
  item: ItemCard
  /** 点击后去哪里（详情页，或直接续播）。 */
  to: RouteLocationRaw
  /** "继续观看"形态：显示进度条与剩余时间。 */
  resume?: boolean
  /** 图片在页面上占多宽；不传时按横向片单里的尺寸。 */
  sizes?: string
}>()

const progress = computed(() => (props.resume && props.item.user ? progressPercent(props.item.user) : null))
</script>

<template>
  <RouterLink class="card wide" :to="to">
    <div class="wrap">
      <Art
        :src="wideImage(item)"
        :title="item.title"
        :sub="item.year"
        shape="wide"
        :max="780"
        :sizes="sizes"
      />
      <span class="wplay"><Icon name="play" :size="22" /></span>
      <div v-if="progress !== null" class="prog"><i :style="{ width: `${progress}%` }" /></div>
    </div>
    <div class="card-t">{{ item.title }}</div>
    <div class="card-s">{{ resume ? resumeSubtitle(item) : cardSubtitle(item) }}</div>
  </RouterLink>
</template>

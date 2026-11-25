<script setup lang="ts">
import { computed } from 'vue'
import type { ItemCard } from '@/api/types'
import Icon from '@/components/base/Icon.vue'
import Tag from '@/components/base/Tag.vue'
import { tn } from '@/i18n'
import { badgeLabel, formatDuration } from '@/utils/format'

const props = defineProps<{ item: ItemCard }>()

/** 剧集写季数，其余写时长。 */
const length = computed(() => {
  const { item } = props
  if (item.type === 'series') return item.seasonCount ? tn('n.seasons', item.seasonCount) : ''
  return item.runtimeMs ? formatDuration(item.runtimeMs) : ''
})
const genres = computed(() => props.item.genres?.join(' / ') ?? '')
const any = computed(() => Boolean(props.item.rating || props.item.year || length.value || genres.value))
</script>

<template>
  <!-- 信息行：评分、年份、时长或季数、类型；下面一行是规格标签。没有内容的部分不占位置。 -->
  <div v-if="any" class="meta">
    <span v-if="item.rating" class="rate"><Icon name="star" :size="13" />{{ item.rating.toFixed(1) }}</span>
    <span v-if="item.year">{{ item.year }}</span>
    <span v-if="length">{{ length }}</span>
    <span v-if="genres">{{ genres }}</span>
  </div>
  <div v-if="item.badges.length" class="badges">
    <Tag v-for="badge in item.badges" :key="badge">{{ badgeLabel(badge) }}</Tag>
  </div>
</template>

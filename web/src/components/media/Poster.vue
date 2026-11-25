<script setup lang="ts">
import { RouterLink, type RouteLocationRaw } from 'vue-router'
import type { ItemCard } from '@/api/types'
import { cardSubtitle } from '@/utils/format'
import Art from './Art.vue'

defineProps<{
  item: ItemCard
  /** 点击后去哪里（通常是详情页）。 */
  to: RouteLocationRaw
  /** 海报在页面上占多宽；不传时按横向片单里的尺寸。 */
  sizes?: string
}>()
</script>

<template>
  <RouterLink class="card" :to="to">
    <Art :src="item.art.poster" :title="item.title" :sub="item.year" :sizes="sizes" />
    <div class="card-t">{{ item.title }}</div>
    <div class="card-s">{{ cardSubtitle(item) }}</div>
  </RouterLink>
</template>

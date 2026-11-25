<script setup lang="ts">
import { RouterLink, type RouteLocationRaw } from 'vue-router'
import type { ItemCard } from '@/api/types'
import Art from './Art.vue'

defineProps<{
  item: ItemCard
  /** 名次，从 1 开始。 */
  rank: number
  to: RouteLocationRaw
}>()
</script>

<template>
  <!-- 排名卡只有名次和海报；名次是装饰性的大号数字，读屏另外读出"名次 + 片名"。 -->
  <RouterLink class="card ranked" :to="to">
    <span class="rank" aria-hidden="true">{{ rank }}</span>
    <Art :src="item.art.poster" :title="item.title" :sub="item.year" />
    <span class="sr">{{ rank }}. {{ item.title }}</span>
  </RouterLink>
</template>

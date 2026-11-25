<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { PAGE_SIZE } from '@/api/library'
import type { ItemCard } from '@/api/types'
import { SIZES } from '@/utils/image'
import Poster from './Poster.vue'
import SkeletonCard from './SkeletonCard.vue'
import WideCard from './WideCard.vue'

const props = defineProps<{
  items: ItemCard[]
  /** 宽卡网格（普通视频）。 */
  wide?: boolean
  /** 第一页还没到：整个网格显示这么多张骨架。 */
  placeholders?: number
  /** 正在取下一页：在末尾补一行骨架。 */
  loadingMore?: boolean
}>()

const emit = defineEmits<{
  /** 点开了某一张卡片（页面随后跳到它的详情）。 */
  pick: [item: ItemCard]
}>()

/** 格子四周留了一圈空白，点在空白上不算点开。 */
function onPick(e: MouseEvent, item: ItemCard) {
  if (e.target instanceof Element && e.target.closest('a')) emit('pick', item)
}

const grid = ref<HTMLElement | null>(null)
/** 当前一行排几张。 */
const columns = ref(0)
/** 一张卡片的实际高度：还没滚到的格子按它预留位置，滚动条长度才准。 */
const cardHeight = ref(0)

function measure() {
  const el = grid.value
  if (!el) return
  columns.value = getComputedStyle(el).gridTemplateColumns.split(' ').filter(Boolean).length
  const card = el.querySelector<HTMLElement>('.card')
  if (card?.offsetHeight) cardHeight.value = card.offsetHeight
}

/** 末尾补几张骨架：把没排满的最后一行补齐；已经排满就另起一行。 */
const extra = computed(() => {
  if (!props.loadingMore) return 0
  const perRow = columns.value || 6
  const rest = props.items.length % perRow
  return rest ? perRow - rest : perRow
})

let observer: ResizeObserver | undefined
onMounted(() => {
  measure()
  if (grid.value && typeof ResizeObserver === 'function') {
    observer = new ResizeObserver(measure)
    observer.observe(grid.value)
  }
})
onBeforeUnmount(() => observer?.disconnect())
// 骨架换成真实卡片后高度可能略有不同，再量一次。
watch(
  () => [props.items.length, props.placeholders],
  () => void nextTick(measure),
)
</script>

<template>
  <div
    ref="grid"
    class="grid"
    :class="{ wide, reveal: !placeholders }"
    :style="cardHeight ? { '--card-h': `${cardHeight}px` } : undefined"
  >
    <template v-if="placeholders">
      <div v-for="n in placeholders" :key="n" class="cell"><SkeletonCard :wide="wide" /></div>
    </template>
    <template v-else>
      <!-- 每一页的前 14 张依次错开进入，其余同时出现。 -->
      <div
        v-for="(item, i) in items"
        :key="item.id"
        class="cell"
        :style="{ '--i': Math.min(i % PAGE_SIZE, 14) }"
        @click="onPick($event, item)"
      >
        <WideCard v-if="wide" :item="item" :to="`/item/${item.id}`" :sizes="SIZES.wideGrid" />
        <Poster v-else :item="item" :to="`/item/${item.id}`" :sizes="SIZES.posterGrid" />
      </div>
      <div v-for="n in extra" :key="`more-${n}`" class="cell"><SkeletonCard :wide="wide" /></div>
    </template>
  </div>
</template>

<style>
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(clamp(132px, 13vw, 190px), 1fr));
  gap: clamp(22px, 2.4vw, 36px) clamp(12px, 1.6vw, 24px);
}
.grid.wide {
  grid-template-columns: repeat(auto-fill, minmax(clamp(240px, 24vw, 340px), 1fr));
}
/* 网格的每一格。离屏的格子不参与绘制（长列表滚动更省），按量到的卡片高度预留位置。
   这样做会把超出格子的内容裁掉，所以四周留出一圈与外边距相抵的内边距，
   卡片悬停时上浮、放大的那一点和它的投影才不会被切掉。 */
.cell {
  min-width: 0;
  padding: 14px 16px 0;
  margin: -14px -16px 0;
  content-visibility: auto;
  contain-intrinsic-block-size: auto var(--card-h, 320px);
}
@media (max-width: 820px) {
  .grid {
    grid-template-columns: repeat(3, 1fr);
    gap: 20px 10px;
  }
  .grid.wide {
    grid-template-columns: 1fr;
  }
}
</style>

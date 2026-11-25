<script setup lang="ts">
import { onBeforeUnmount, onMounted, onUpdated, ref } from 'vue'
import { RouterLink, type RouteLocationRaw } from 'vue-router'
import Icon from '@/components/base/Icon.vue'
import { t } from '@/i18n'

defineProps<{
  title?: string
  /** 传入后标题成为链接（去往"查看全部"）。 */
  to?: RouteLocationRaw
  /** 宽卡行。 */
  wide?: boolean
  /** 排名卡行：每张卡左侧多留出放名次的位置。 */
  ranked?: boolean
}>()

const track = ref<HTMLElement | null>(null)
/** 已经翻到最左 / 最右：对应的翻页按钮不再显示。 */
const atStart = ref(true)
const atEnd = ref(true)

function measure() {
  const el = track.value
  if (!el) return
  atStart.value = el.scrollLeft <= 1
  atEnd.value = el.scrollLeft + el.clientWidth >= el.scrollWidth - 1
}

// 每次翻过可视宽度的 86%，让上一屏的最后一张留在画面里作为衔接。
function page(direction: 1 | -1) {
  const el = track.value
  if (el) el.scrollBy({ left: direction * el.clientWidth * 0.86, behavior: 'smooth' })
}

let observer: ResizeObserver | undefined
onMounted(() => {
  measure()
  if (track.value && typeof ResizeObserver === 'function') {
    observer = new ResizeObserver(measure)
    observer.observe(track.value)
  }
})
// 行里的卡片换了一批之后，能不能再往后翻也跟着变。
onUpdated(measure)
onBeforeUnmount(() => observer?.disconnect())
</script>

<template>
  <section class="row">
    <header v-if="title" class="row-h">
      <h2>
        <RouterLink v-if="to" :to="to">{{ title }}<Icon name="chevR" :size="18" /></RouterLink>
        <template v-else>{{ title }}</template>
      </h2>
    </header>
    <div class="scroller-wrap">
      <!-- 翻页按钮只在鼠标悬停时出现；键盘用户直接在卡片间移动，聚焦的卡片会自动滚入画面。 -->
      <button
        type="button"
        class="sc-btn prev"
        :class="{ gone: atStart }"
        tabindex="-1"
        :aria-label="t('a11y.prev')"
        @click="page(-1)"
      >
        <Icon name="chevL" :size="22" />
      </button>
      <div ref="track" class="scroller" :class="{ wide, ranked }" @scroll.passive="measure"><slot /></div>
      <button
        type="button"
        class="sc-btn next"
        :class="{ gone: atEnd }"
        tabindex="-1"
        :aria-label="t('a11y.next')"
        @click="page(1)"
      >
        <Icon name="chevR" :size="22" />
      </button>
    </div>
  </section>
</template>

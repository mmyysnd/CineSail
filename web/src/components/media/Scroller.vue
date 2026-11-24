<script setup lang="ts">
import { ref } from 'vue'
import { RouterLink, type RouteLocationRaw } from 'vue-router'
import Icon from '@/components/base/Icon.vue'
import { t } from '@/i18n'

defineProps<{
  title?: string
  /** 传入后标题成为链接（去往"查看全部"）。 */
  to?: RouteLocationRaw
  /** 宽卡行。 */
  wide?: boolean
}>()

const track = ref<HTMLElement | null>(null)

// 每次翻过可视宽度的 86%，让上一屏的最后一张留在画面里作为衔接。
function page(direction: 1 | -1) {
  const el = track.value
  if (el) el.scrollBy({ left: direction * el.clientWidth * 0.86, behavior: 'smooth' })
}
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
      <button type="button" class="sc-btn prev" tabindex="-1" :aria-label="t('a11y.prev')" @click="page(-1)">
        <Icon name="chevL" :size="22" />
      </button>
      <div ref="track" class="scroller" :class="{ wide }"><slot /></div>
      <button type="button" class="sc-btn next" tabindex="-1" :aria-label="t('a11y.next')" @click="page(1)">
        <Icon name="chevR" :size="22" />
      </button>
    </div>
  </section>
</template>

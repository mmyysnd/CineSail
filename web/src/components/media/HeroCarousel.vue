<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import type { HeroItem } from '@/api/types'
import Btn from '@/components/base/Btn.vue'
import { t } from '@/i18n'
import { useSiteStore } from '@/stores/site'
import { imageSet, sized } from '@/utils/image'
import FavButton from './FavButton.vue'
import ItemMeta from './ItemMeta.vue'

const props = defineProps<{
  /** 轮播的条目，每一个都带背景图。 */
  items: HeroItem[]
}>()

/** 每一张停留多久；右下角指示条填满用的也是这个时间（样式里的 9s）。 */
const STAY_MS = 9000

const site = useSiteStore()
const index = ref(0)
const current = computed(() => props.items[index.value])
const kind = computed(() => site.libraries.find((l) => l.id === current.value?.libraryId)?.name ?? '')

/** 已经放进页面的背景图：只放当前这张和下一张，轮到过的留着不再重新加载。 */
const placed = reactive(new Set<number>())
/** 已经加载好、可以淡入的背景图。加载失败的也算，免得一直等它。 */
const ready = reactive(new Set<number>())

function place() {
  const count = props.items.length
  if (!count) return
  for (const i of [index.value, (index.value + 1) % count]) {
    const item = props.items[i]
    if (item) placed.add(item.id)
  }
}

// ── 自动切换：页面不可见、或鼠标与键盘焦点停在操作区时暂停，回来后接着走完剩下的时间。
const reduced = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches
const hidden = ref(typeof document !== 'undefined' && document.hidden)
const held = ref(false)
const paused = computed(() => hidden.value || held.value)
/** 每切换一次加一，让指示条从头开始填。 */
const cycle = ref(0)
let timer: ReturnType<typeof setTimeout> | undefined
let startedAt = 0
let remaining = STAY_MS

function run() {
  clearTimeout(timer)
  timer = undefined
  // 减少动态效果的设置下不自动切换，只能手动点指示条。
  if (props.items.length < 2 || reduced || paused.value) return
  startedAt = performance.now()
  timer = setTimeout(() => show(index.value + 1), remaining)
}

function hold() {
  if (timer === undefined) return
  clearTimeout(timer)
  timer = undefined
  remaining = Math.max(0, remaining - (performance.now() - startedAt))
}

function show(i: number) {
  const count = props.items.length
  if (!count) return
  index.value = ((i % count) + count) % count
  remaining = STAY_MS
  cycle.value++
  place()
  run()
}

watch(paused, (now) => (now ? hold() : run()))

function onVisibility() {
  hidden.value = document.hidden
}

// ── 文字区：每换一张重新建一遍，各行从下方依次错开进入。
const body = ref<HTMLElement | null>(null)
const entered = ref(false)

async function enter() {
  entered.value = false
  held.value = false
  await nextTick()
  // 读一次布局，让浏览器先画出"还没进入"的样子，过渡才会发生。
  void body.value?.offsetWidth
  entered.value = true
}

watch(() => current.value?.id, enter)

// 首页在后台刷新后条目可能变了：还在的话停在原来那一张，不在了回到第一张。
watch(
  () => props.items.map((item) => item.id).join(','),
  (_now, before) => {
    const shown = before.split(',')[index.value]
    const at = props.items.findIndex((item) => String(item.id) === shown)
    if (at >= 0) {
      index.value = at
      place()
      if (timer === undefined) run()
    } else show(0)
  },
)

onMounted(() => {
  document.addEventListener('visibilitychange', onVisibility)
  place()
  run()
  void enter()
})
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', onVisibility)
  clearTimeout(timer)
})
</script>

<template>
  <section class="hero" :aria-label="t('home.featured')">
    <div class="hero-bg">
      <div
        v-for="(item, i) in items"
        :key="item.id"
        class="hero-img"
        :class="{ on: i === index && ready.has(item.id) }"
      >
        <img
          v-if="placed.has(item.id) && item.art.backdrop"
          alt=""
          :src="sized(item.art.backdrop, 1920)"
          :srcset="imageSet(item.art.backdrop, 1920)"
          sizes="100vw"
          decoding="async"
          :fetchpriority="i === 0 ? 'high' : undefined"
          @load="ready.add(item.id)"
          @error="ready.add(item.id)"
        />
      </div>
    </div>
    <div class="hero-scrim" />
    <div v-if="current" :key="current.id" ref="body" class="hero-body on-img" :class="{ in: entered }">
      <div class="hero-kind">{{ kind }}</div>
      <h1 class="hero-title">{{ current.title }}</h1>
      <ItemMeta :item="current" />
      <p v-if="current.overview" class="hero-ov">{{ current.overview }}</p>
      <div
        class="hero-act"
        @mouseenter="held = true"
        @mouseleave="held = false"
        @focusin="held = true"
        @focusout="held = false"
      >
        <Btn
          v-if="current.resume"
          variant="solid"
          size="lg"
          icon="play"
          :icon-size="20"
          :to="`/play/${current.resume.itemId}`"
        >
          {{ t(current.resume.positionMs > 0 ? 'act.resume' : 'act.play') }}
        </Btn>
        <Btn size="lg" class="glassy" :to="`/item/${current.id}`">{{ t('act.details') }}</Btn>
        <FavButton :item="current" />
      </div>
    </div>
    <div v-if="items.length > 1" class="hero-dots" :class="{ paused }">
      <button
        v-for="(item, i) in items"
        :key="item.id"
        type="button"
        :class="{ on: i === index }"
        :aria-label="item.title"
        :aria-current="i === index ? 'true' : undefined"
        @click="show(i)"
      >
        <i :key="i === index ? cycle : -1" />
      </button>
    </div>
  </section>
</template>

<style>
.hero {
  position: relative;
  height: min(86vh, 860px);
  min-height: 560px;
  overflow: hidden;
  background: var(--stage);
}
.hero-bg,
.hero-img,
.hero-scrim {
  position: absolute;
  inset: 0;
}
/* 背景图交叉淡入，同时在 11 秒里从略微放大缓缓收回原大小。 */
.hero-img {
  opacity: 0;
  transition: opacity 1.4s var(--ease);
}
.hero-img.on {
  opacity: 1;
}
.hero-img img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  transform: scale(1.08);
  transition: transform 11s linear;
}
.hero-img.on img {
  transform: scale(1);
}
/* 遮罩比大图多盖出去两像素（多出的部分被 .hero 裁掉）：系统缩放不是整数倍时，
   图片与遮罩各自取整，底边可能差出一条露着图片的细线。 */
.hero-scrim {
  --fade-a: 18%;
  --fade-b: 46%;
  bottom: -2px;
}
.hero-body {
  position: absolute;
  left: var(--gutter);
  bottom: var(--hero-base);
  width: min(620px, calc(100% - 2 * var(--gutter)));
}
.hero-body > * {
  opacity: 0;
  transform: translateY(16px);
}
.hero-body.in > * {
  opacity: 1;
  transform: none;
  transition:
    opacity 0.7s var(--ease),
    transform 0.9s var(--ease-out);
}
.hero-body.in > :nth-child(2) {
  transition-delay: 0.06s;
}
.hero-body.in > :nth-child(3) {
  transition-delay: 0.12s;
}
.hero-body.in > :nth-child(4) {
  transition-delay: 0.16s;
}
.hero-body.in > :nth-child(5) {
  transition-delay: 0.2s;
}
.hero-body.in > :nth-child(6) {
  transition-delay: 0.26s;
}
.hero-title {
  font-size: clamp(42px, 6.6vw, 92px);
  line-height: 1.04;
  font-weight: 700;
  letter-spacing: 0.02em;
  text-wrap: balance;
  text-shadow: var(--title-shadow);
}
:lang(en) .hero-title {
  letter-spacing: -0.03em;
  font-size: clamp(38px, 5.4vw, 76px);
}
.hero-ov {
  margin-top: 16px;
  font-size: var(--fs-17);
  line-height: 1.6;
  color: var(--text-2);
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
  max-width: 34em;
}
.hero-dots {
  position: absolute;
  right: var(--gutter);
  bottom: var(--hero-base);
  display: flex;
  gap: 6px;
}
.hero-dots button {
  width: 26px;
  height: 22px;
  display: grid;
  align-items: center;
  transition: width var(--t-mid) var(--ease);
}
.hero-dots button::before,
.hero-dots i {
  content: '';
  grid-area: 1/1;
  height: 3px;
  border-radius: 3px;
  background: var(--dot-track);
}
/* 当前这一格在停留时间里从左到右填满；用缩放来做，不引起重新排版。 */
.hero-dots i {
  background: var(--dot-fill);
  transform: scaleX(0);
  transform-origin: 0 50%;
}
.hero-dots button.on {
  width: 54px;
}
.hero-dots button.on i {
  animation: hero-fill 9s linear forwards;
}
.hero-dots.paused button.on i {
  animation-play-state: paused;
}
@keyframes hero-fill {
  to {
    transform: scaleX(1);
  }
}
@media (max-width: 820px) {
  .hero {
    height: min(78vh, 680px);
    min-height: 500px;
  }
  .hero-body {
    left: 0;
    right: 0;
    width: auto;
    padding: 0 22px;
    text-align: center;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    justify-items: center;
  }
  .hero-title {
    font-size: clamp(38px, 11vw, 56px) !important;
  }
  .hero-ov {
    -webkit-line-clamp: 2;
    font-size: var(--fs-15);
    margin-top: 12px;
  }
  .hero-dots {
    left: 0;
    right: 0;
    bottom: 62px;
    justify-content: center;
  }
}
</style>

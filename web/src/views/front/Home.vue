<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { HomeRow } from '@/api/types'
import EmptyState from '@/components/media/EmptyState.vue'
import ErrorState from '@/components/media/ErrorState.vue'
import HeroCarousel from '@/components/media/HeroCarousel.vue'
import Poster from '@/components/media/Poster.vue'
import RankedCard from '@/components/media/RankedCard.vue'
import Scroller from '@/components/media/Scroller.vue'
import SkeletonCard from '@/components/media/SkeletonCard.vue'
import WideCard from '@/components/media/WideCard.vue'
import { useOnline } from '@/composables/useOnline'
import { t } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useHomeStore } from '@/stores/home'
import { useShellStore } from '@/stores/shell'
import { useSiteStore } from '@/stores/site'

const site = useSiteStore()
const auth = useAuthStore()
const home = useHomeStore()
const shell = useShellStore()
const online = useOnline()

/** 一个可见的分类都没有：不用问服务器也知道首页是空的。 */
const noLibraries = computed(() => site.libraries.length === 0)
const hero = computed(() => (noLibraries.value ? [] : (home.data?.hero ?? [])))
const rows = computed(() =>
  noLibraries.value ? [] : (home.data?.rows ?? []).filter((row) => row.items.length > 0),
)
const filled = computed(() => hero.value.length > 0 || rows.value.length > 0)
const failed = computed(() => !noLibraries.value && home.data === null && home.error !== null)
const pending = computed(() => !noLibraries.value && home.data === null && home.error === null)

/** 这次进来看到过骨架：内容到了以后各行依次错开进入。直接用上次内容时不重播。 */
const staged = ref(false)
watch(
  pending,
  (now) => {
    if (now) staged.value = true
  },
  { immediate: true },
)

// 顶部有大图时，导航栏在滚动前保持透明。
watch(
  () => hero.value.length > 0,
  (over) => {
    shell.overImage = over
  },
  { immediate: true },
)

function rowTitle(row: HomeRow): string {
  if (row.kind === 'resume') return t('home.continue')
  if (row.kind === 'recent') return t('home.recent')
  if (row.kind === 'top') return t('home.top')
  return row.library?.name ?? ''
}

function rowLink(row: HomeRow): string | undefined {
  if (row.kind === 'library' && row.library) return `/lib/${row.library.id}`
  if (row.kind === 'resume' && site.features.personal) return '/me/history'
  return undefined
}

/** 骨架里先写上的行标题：最近添加，加上前两个分类的名字。 */
const waitingTitles = computed(() => [t('home.recent'), ...site.libraries.slice(0, 2).map((l) => l.name)])

// 刚建好分类、第一次扫描还没做完时首页是空的：隔几秒再看一眼，有内容了自己显示出来，不必手动刷新。
// 只在页面可见时查，最多查三分钟。
const RECHECK_MS = 5000
const RECHECK_FOR_MS = 3 * 60_000
const enteredAt = Date.now()
let recheck: ReturnType<typeof setInterval> | undefined

function stopRecheck() {
  clearInterval(recheck)
  recheck = undefined
}

watch(
  () => !noLibraries.value && home.data !== null && !filled.value,
  (waiting) => {
    stopRecheck()
    if (!waiting) return
    recheck = setInterval(() => {
      if (Date.now() - enteredAt > RECHECK_FOR_MS) stopRecheck()
      else if (!document.hidden) void home.load(true)
    }, RECHECK_MS)
  },
  { immediate: true },
)

// 网络恢复后，把没加载出来的首页重新取一次。
watch(online, (now) => {
  if (now && failed.value) void home.load(true)
})

onMounted(() => void home.load())
onBeforeUnmount(() => {
  stopRecheck()
  home.cancel()
  shell.overImage = false
})
</script>

<template>
  <template v-if="filled">
    <HeroCarousel v-if="hero.length" :items="hero" />
    <div class="rows" :class="[hero.length ? 'lap' : 'top', { reveal: staged }]">
      <Scroller
        v-for="(row, i) in rows"
        :key="row.key"
        :title="rowTitle(row)"
        :to="rowLink(row)"
        :wide="row.style === 'wide'"
        :ranked="row.style === 'ranked'"
        :style="{ '--i': Math.min(i, 14) }"
      >
        <template v-for="(item, n) in row.items" :key="item.id">
          <RankedCard v-if="row.style === 'ranked'" :item="item" :rank="n + 1" :to="`/item/${item.id}`" />
          <WideCard
            v-else-if="row.style === 'wide'"
            :item="item"
            :to="row.kind === 'resume' ? `/play/${item.id}` : `/item/${item.id}`"
            :resume="row.kind === 'resume'"
          />
          <Poster v-else :item="item" :to="`/item/${item.id}`" />
        </template>
      </Scroller>
    </div>
  </template>

  <div v-else-if="failed" class="page">
    <ErrorState :busy="home.loading" @retry="home.load(true)" />
  </div>

  <!-- 加载中：与最终布局同形的骨架——大图位置的标题块，下面几行卡片。 -->
  <template v-else-if="pending">
    <p class="sr" role="status">{{ t('state.loading') }}</p>
    <section class="hero hero-wait" aria-hidden="true">
      <div class="hero-body in">
        <div class="sk hw-kind" />
        <div class="sk hw-title" />
        <div class="sk hw-line" />
        <div class="sk hw-line short" />
        <div class="sk hw-btn" />
      </div>
    </section>
    <div class="rows lap" aria-hidden="true">
      <section v-for="(title, i) in waitingTitles" :key="i" class="row">
        <header class="row-h">
          <h2>{{ title }}</h2>
        </header>
        <div class="scroller-wrap">
          <div class="scroller still"><SkeletonCard v-for="n in 10" :key="n" /></div>
        </div>
      </section>
    </div>
  </template>

  <!-- 管理员多看到一句"可在 /console 添加媒体分类"：只是一句话，不是链接，前台任何时候都没有去后台的入口。 -->
  <div v-else class="page">
    <EmptyState icon="sail" heading="h1" :title="t('home.emptyT')">
      <template #text
        >{{ t('home.emptyD')
        }}<template v-if="auth.isAdmin"><br />{{ t('home.emptyAdmin') }}</template></template
      >
    </EmptyState>
  </div>
</template>

<style>
/* 各行内容压在大图底部之上；没有大图时从导航栏下方开始。 */
.rows {
  position: relative;
  z-index: 2;
  padding-bottom: 80px;
}
.rows.lap {
  margin-top: calc(-1 * var(--hero-lap));
}
.rows.top {
  padding-top: calc(var(--nav-h) + 8px);
}
.rows > .row:first-child {
  margin-top: 0;
}
.scroller.still {
  overflow: hidden;
}
/* 大图的骨架：底色用页面背景，标题、简介、按钮的位置各放一块。 */
.hero-wait {
  background: none;
}
.hw-kind {
  width: 64px;
  height: 14px;
  margin-bottom: 14px;
  border-radius: 6px;
}
.hw-title {
  width: min(440px, 80%);
  height: clamp(44px, 6.6vw, 92px);
  border-radius: var(--r-s);
}
.hw-line {
  width: min(520px, 100%);
  height: 14px;
  margin-top: 24px;
  border-radius: 6px;
}
.hw-line.short {
  width: min(340px, 70%);
  margin-top: 12px;
}
.hw-btn {
  width: 132px;
  height: 52px;
  margin-top: 28px;
  border-radius: var(--r-pill);
}
@media (max-width: 820px) {
  .rows {
    padding-bottom: 72px;
  }
  .hw-btn {
    height: 48px;
    margin-top: 22px;
  }
}
</style>

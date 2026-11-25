<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { ApiError } from '@/api/client'
import { fetchLibrary, fetchLibraryItems, type LibraryFilter } from '@/api/library'
import type { ItemCard, LibraryInfo, LibrarySort } from '@/api/types'
import Btn from '@/components/base/Btn.vue'
import Chip from '@/components/base/Chip.vue'
import Dropdown from '@/components/base/Dropdown.vue'
import EmptyState from '@/components/media/EmptyState.vue'
import ErrorState from '@/components/media/ErrorState.vue'
import MediaGrid from '@/components/media/MediaGrid.vue'
import { useInfiniteList } from '@/composables/useInfiniteList'
import { useOnline } from '@/composables/useOnline'
import { t } from '@/i18n'
import { useSiteStore } from '@/stores/site'
import { badgeLabel } from '@/utils/format'
import {
  defaultFilter,
  filterQuery,
  hasFilterQuery,
  isDefaultFilter,
  parseFilter,
  readSavedFilter,
  saveFilter,
  sortsFor,
} from '@/utils/libraryFilter'
import NotFound from './NotFound.vue'

const route = useRoute()
const router = useRouter()
const site = useSiteStore()
const online = useOnline()

// 换一个分类时整个页面重新创建，所以编号在这里取一次就够了。
const ownPath = route.path
const id = Number(route.params.id)
const valid = Number.isSafeInteger(id) && id > 0

/** 分类的详细信息：总数、出现过的类型、有没有 4K。 */
const info = shallowRef<LibraryInfo | null>(null)
/** 分类不存在，或当前访问者看不到它：两种情况显示同一个"不存在"。 */
const missing = ref(!valid)
/** 名称和形态在导航数据里就有，不用等接口回来。 */
const known = computed(() => info.value ?? site.libraries.find((l) => l.id === id))
const kind = computed(() => known.value?.kind)
const wide = computed(() => kind.value === 'video')

function isNotFound(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'not_found'
}

let infoRequest: AbortController | undefined
async function loadInfo() {
  infoRequest?.abort()
  const current = new AbortController()
  infoRequest = current
  try {
    info.value = await fetchLibrary(id, current.signal)
  } catch (error) {
    // 其他错误不拦着列表：只是筛选条里暂时没有类型可选，重试或网络恢复时再取。
    if (!current.signal.aborted && isNotFound(error)) missing.value = true
  }
}

// ── 筛选与排序：地址参数是唯一的依据；没有参数时用这个分类上次的选择。
function fit(filter: LibraryFilter): LibraryFilter {
  // 普通视频没有评分，评分排序对它不适用。
  return kind.value === 'video' && filter.sort === 'rating' ? { ...filter, sort: defaultFilter.sort } : filter
}
function same(a: LibraryFilter, b: LibraryFilter): boolean {
  return a.genre === b.genre && a.uhd === b.uhd && a.sort === b.sort
}
const restored = !hasFilterQuery(route.query) ? readSavedFilter(id) : null
const filter = ref<LibraryFilter>(fit(restored ?? parseFilter(route.query)))

const list = useInfiniteList<ItemCard>((offset, signal) =>
  fetchLibraryItems(id, filter.value, offset, signal),
)
const { items, total, waiting, loadingMore, error, moreError, round } = list

watch(error, (reason) => {
  if (isNotFound(reason)) missing.value = true
})

/** 筛选条的位置标记：换条件时用它判断筛选条是不是已经吸顶。 */
const anchor = ref<HTMLElement | null>(null)

// 筛选条吸顶以后换了条件：回到列表开头，免得停在新结果的半中间。
function backToStart() {
  const el = anchor.value
  if (!el) return
  const navHeight = document.querySelector<HTMLElement>('.nav')?.offsetHeight ?? 0
  const top = el.getBoundingClientRect().top + window.scrollY - navHeight
  if (window.scrollY > top) window.scrollTo({ top, behavior: 'instant' })
}

function apply(change: Partial<LibraryFilter>) {
  const next = fit({ ...filter.value, ...change })
  if (same(next, filter.value)) return
  filter.value = next
  saveFilter(id, next)
  void router.replace({ query: filterQuery(next) })
  backToStart()
  void list.reset()
}

// 地址参数从别处变了（前进、后退，或再点一次导航里的分类）：跟着变。
watch(
  () => route.query,
  (query) => {
    if (route.path !== ownPath) return
    const next = fit(parseFilter(query))
    if (same(next, filter.value)) return
    filter.value = next
    saveFilter(id, next)
    void list.reset()
  },
)

const genres = computed(() => {
  const names = info.value?.genres.map((g) => g.name) ?? []
  // 地址里带着一个现在已经没有的类型时，仍然把它显示出来，让人看得到并能取消。
  if (filter.value.genre && !names.includes(filter.value.genre)) names.unshift(filter.value.genre)
  return names
})
const showUhd = computed(() => info.value?.hasUhd === true || filter.value.uhd)
const sortOptions = computed(() =>
  sortsFor(kind.value ?? 'movie').map((sort) => ({ value: sort, label: t(`sort.${sort}`) })),
)

// ── 显示哪一种状态
/** 分类里本来就没有内容（与筛选无关）：分类信息说是空的，或者不带筛选取回来的列表是空的。 */
const emptyLibrary = computed(() => {
  if (total.value) return false
  if (info.value?.total === 0) return true
  return total.value === 0 && isDefaultFilter(filter.value) && !list.loading.value
})
const view = computed<'error' | 'wait' | 'empty' | 'nomatch' | 'list'>(() => {
  if (error.value) return 'error'
  if (emptyLibrary.value) return 'empty'
  if (waiting.value || total.value === null) return 'wait'
  return total.value === 0 ? 'nomatch' : 'list'
})
const placeholders = computed(() => {
  if (view.value !== 'wait') return 0
  const expected = isDefaultFilter(filter.value) ? info.value?.total : undefined
  return Math.min(Math.max(expected ?? 24, 6), 24)
})
const countText = computed(() => {
  const n = total.value ?? (isDefaultFilter(filter.value) ? info.value?.total : undefined)
  return n === undefined ? '' : t('lib.count', { n })
})

// ── 滚动到底部自动取下一页
const NEAR_PX = 800
const sentinel = ref<HTMLElement | null>(null)
let watcher: IntersectionObserver | undefined

function nearEnd(): boolean {
  const el = sentinel.value
  return el !== null && el.getBoundingClientRect().top < window.innerHeight + NEAR_PX
}

async function pull() {
  if (list.loading.value || loadingMore.value || list.done.value || error.value || moreError.value) return
  await list.more()
  await nextTick()
  // 一页没有铺满屏幕时接着取，直到铺满或者到底。
  if (nearEnd()) void pull()
}

watch(round, async () => {
  await nextTick()
  if (nearEnd()) void pull()
})

async function retryMore() {
  moreError.value = null
  await pull()
}

function retry() {
  if (!info.value) void loadInfo()
  void list.reset()
}

// 网络恢复后，把没加载出来的部分重新取一次。
watch(online, (now) => {
  if (!now) return
  if (!info.value && !missing.value) void loadInfo()
  if (error.value) void list.reset()
  else if (moreError.value) void retryMore()
})

const switcher = ref<HTMLElement | null>(null)

onMounted(() => {
  if (!valid) return
  // 用的是上次的选择时，把它写进地址，分享或刷新时还是这个样子。
  if (restored && !isDefaultFilter(filter.value)) void router.replace({ query: filterQuery(filter.value) })
  void loadInfo()
  void list.reset()
  if (typeof IntersectionObserver === 'function' && sentinel.value) {
    watcher = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) void pull()
      },
      { rootMargin: `${NEAR_PX}px 0px` },
    )
    watcher.observe(sentinel.value)
  }
  // 手机上的分类切换条：分类多时把当前这个滚到看得见的位置。
  const row = switcher.value
  const on = row?.querySelector<HTMLElement>('.on')
  if (row && on) row.scrollLeft = on.offsetLeft - (row.clientWidth - on.offsetWidth) / 2
})
onBeforeUnmount(() => {
  watcher?.disconnect()
  infoRequest?.abort()
})

function pickSort(sort: LibrarySort) {
  apply({ sort })
}
</script>

<template>
  <NotFound v-if="missing" />
  <div v-else class="page">
    <header class="page-h">
      <div>
        <h1>{{ known?.name }}</h1>
        <!-- 数量没到之前这一行也占着位置，到了以后不会把下面的内容顶下去。 -->
        <p>{{ countText || ' ' }}</p>
      </div>
      <nav v-if="site.libraries.length > 1" ref="switcher" class="lib-switch" :aria-label="t('lib.switch')">
        <RouterLink
          v-for="l in site.libraries"
          :key="l.id"
          class="chip"
          :class="{ on: l.id === id }"
          :to="`/lib/${l.id}`"
        >
          {{ l.name }}
        </RouterLink>
      </nav>
    </header>

    <div ref="anchor" />
    <div v-if="view !== 'empty'" class="fbar">
      <div class="chips" role="group" :aria-label="t('lib.genres')">
        <Chip :on="!filter.genre" @click="apply({ genre: '' })">{{ t('lib.all') }}</Chip>
        <Chip v-for="genre in genres" :key="genre" :on="filter.genre === genre" @click="apply({ genre })">
          {{ genre }}
        </Chip>
        <template v-if="!info">
          <span v-for="n in 4" :key="n" class="sk chip-wait" aria-hidden="true" />
        </template>
      </div>
      <div class="fb-right">
        <Chip v-if="showUhd" data-uhd :on="filter.uhd" @click="apply({ uhd: !filter.uhd })">
          {{ badgeLabel('4k') }}
        </Chip>
        <Dropdown
          :model-value="filter.sort"
          :options="sortOptions"
          :label="t('lib.sort')"
          icon="sort"
          @update:model-value="pickSort"
        />
      </div>
    </div>

    <ErrorState v-if="view === 'error'" :busy="list.loading.value" @retry="retry" />
    <EmptyState v-else-if="view === 'empty'" icon="film" :title="t('lib.emptyT')" :text="t('lib.emptyD')" />
    <EmptyState
      v-else-if="view === 'nomatch'"
      icon="sliders"
      :title="t('lib.noMatchT')"
      :text="t('lib.noMatchD')"
    >
      <Btn size="sm" @click="apply({ genre: '', uhd: false })">{{ t('lib.reset') }}</Btn>
    </EmptyState>
    <template v-else>
      <p v-if="view === 'wait'" class="sr" role="status">{{ t('state.loading') }}</p>
      <!-- 每次从头加载完成后网格整个重建一次，卡片重新依次进入。 -->
      <MediaGrid
        :key="round"
        :items="items"
        :wide="wide"
        :placeholders="placeholders"
        :loading-more="loadingMore"
      />
      <div v-if="moreError" class="more-fail" role="alert">
        <span>{{ t('lib.moreFailed') }}</span>
        <Btn size="sm" icon="refresh" @click="retryMore">{{ t('act.retry') }}</Btn>
      </div>
    </template>
    <div ref="sentinel" aria-hidden="true" />
  </div>
</template>

<style>
/* 手机上放在标题下面的分类切换条；桌面上分类在导航栏里，这里不显示。 */
.lib-switch {
  display: none;
  gap: 8px;
  overflow-x: auto;
  scrollbar-width: none;
}
/* 吸顶的筛选条 */
.fbar {
  position: sticky;
  top: var(--nav-h);
  z-index: 20;
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 12px var(--gutter);
  margin: 0 calc(-1 * var(--gutter)) 22px;
  background: color-mix(in srgb, var(--bg) 78%, transparent);
  -webkit-backdrop-filter: blur(24px) saturate(180%);
  backdrop-filter: blur(24px) saturate(180%);
}
.chips {
  display: flex;
  gap: 8px;
  overflow-x: auto;
  scrollbar-width: none;
  flex: 1;
  min-width: 0;
}
.chips::-webkit-scrollbar,
.lib-switch::-webkit-scrollbar {
  display: none;
}
/* 这两排会裁掉溢出的内容，聚焦环画在里面才看得全。 */
.chips .chip:focus-visible,
.lib-switch .chip:focus-visible {
  outline-offset: -2px;
}
.chip-wait {
  flex: none;
  width: 68px;
  height: 36px;
  border-radius: var(--r-pill);
}
.fb-right {
  display: flex;
  gap: 8px;
  flex: none;
}
/* 后面的某一页没取到：已有内容保留，底部给一个重试。 */
.more-fail {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 14px;
  margin-top: 34px;
  font-size: var(--fs-13);
  color: var(--text-3);
}
@media (max-width: 820px) {
  .lib-switch {
    display: flex;
    width: 100%;
  }
  .fbar {
    gap: 8px;
  }
}
@media (max-width: 420px) {
  .fb-right .chip[data-uhd]:not(.on) {
    display: none;
  }
}
</style>

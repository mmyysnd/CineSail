<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, watch } from 'vue'
import { RouterLink, useRoute, useRouter, type LocationQuery } from 'vue-router'
import { fetchSearch, MAX_QUERY, reportHit, type SearchFilter } from '@/api/search'
import type { ItemCard, SearchCounts, SearchItem, SearchPerson, SearchSort, SearchType } from '@/api/types'
import Btn from '@/components/base/Btn.vue'
import Chip from '@/components/base/Chip.vue'
import Dropdown from '@/components/base/Dropdown.vue'
import Icon from '@/components/base/Icon.vue'
import Marked from '@/components/base/Marked.vue'
import EmptyState from '@/components/media/EmptyState.vue'
import ErrorState from '@/components/media/ErrorState.vue'
import MediaGrid from '@/components/media/MediaGrid.vue'
import PersonAvatar from '@/components/media/PersonAvatar.vue'
import { useAutoMore } from '@/composables/useAutoMore'
import { useInfiniteList } from '@/composables/useInfiniteList'
import { useOnline } from '@/composables/useOnline'
import { resultsRoute, useSearchShelf } from '@/composables/useSearchSuggest'
import { t } from '@/i18n'

const route = useRoute()
const router = useRouter()
const online = useOnline()
const shelf = useSearchShelf()
const { trending } = shelf

// ── 搜索词、类别、排序都写在地址里，地址是唯一的依据。
const TYPES: readonly SearchType[] = ['all', 'movie', 'series', 'video', 'person']
const SORTS: readonly SearchSort[] = ['relevance', 'year', 'rating', 'name']
const SORT_LABELS = {
  relevance: 'sort.rel',
  year: 'sort.year',
  rating: 'sort.rating',
  name: 'sort.name',
} as const
const TYPE_LABELS = {
  all: 'search.t.all',
  movie: 'search.t.movie',
  series: 'search.t.series',
  video: 'search.t.video',
  person: 'search.t.people',
} as const

function one(value: unknown): string {
  const first: unknown = Array.isArray(value) ? value[0] : value
  return typeof first === 'string' ? first : ''
}

/** 从地址参数读出查询；认不出的类别、排序按默认处理。 */
function parse(query: LocationQuery): { q: string; filter: SearchFilter } {
  const type = one(query.type) as SearchType
  const sort = one(query.sort) as SearchSort
  return {
    q: Array.from(one(query.q).trim()).slice(0, MAX_QUERY).join(''),
    filter: { type: TYPES.includes(type) ? type : 'all', sort: SORTS.includes(sort) ? sort : 'relevance' },
  }
}

/** 写回地址的参数：与默认值相同的不写。 */
function queryOf(text: string, filter: SearchFilter): Record<string, string> {
  const query: Record<string, string> = { q: text }
  if (filter.type !== 'all') query.type = filter.type
  if (filter.sort !== 'relevance') query.sort = filter.sort
  return query
}

const start = parse(route.query)
const q = ref(start.q)
const filter = ref<SearchFilter>(start.filter)
/** 手机上页面顶部那个大号搜索框里的文字（桌面用导航栏里的搜索框）。 */
const box = ref(start.q)

/** 各类别命中的数量；结果回来之前不知道。 */
const counts = shallowRef<SearchCounts | null>(null)
/** 类别是"全部"时，排在影片前面的那几位演员。 */
const topPeople = shallowRef<SearchPerson[]>([])

// 类别是演员时一页一页取的是演员，其余类别取的是影片。
const list = useInfiniteList<SearchItem | SearchPerson>(async (offset, signal) => {
  const asked = filter.value
  const page = await fetchSearch(q.value, asked, offset, signal)
  if (!signal.aborted) {
    counts.value = page.counts
    if (offset === 0) topPeople.value = asked.type === 'all' ? page.people : []
  }
  return { items: asked.type === 'person' ? page.people : page.items, total: page.total }
})
const { items, total, waiting, loadingMore, error, moreError, round } = list
const sentinel = ref<HTMLElement | null>(null)
const { retryMore } = useAutoMore(list, sentinel)

const byPerson = computed(() => filter.value.type === 'person')
const cards = computed(() => (byPerson.value ? [] : (items.value as SearchItem[])))
const people = computed(() => (byPerson.value ? (items.value as SearchPerson[]) : topPeople.value))

function load() {
  if (q.value) void list.reset()
  else shelf.refreshTrending()
}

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

function apply(change: Partial<SearchFilter>) {
  const next = { ...filter.value, ...change }
  if (next.type === filter.value.type && next.sort === filter.value.sort) return
  void router.replace({ query: queryOf(q.value, next) })
}

// 地址变了（在搜索框里换了一个词、点了筹码或排序、前进后退）：跟着变。
watch(
  () => route.query,
  (query) => {
    if (route.path !== '/search') return
    const next = parse(query)
    const fresh = next.q !== q.value
    if (!fresh && next.filter.type === filter.value.type && next.filter.sort === filter.value.sort) return
    q.value = next.q
    filter.value = next.filter
    box.value = next.q
    if (fresh) {
      // 换了一个词：从头来过，先把上一个词的结果清掉。
      counts.value = null
      topPeople.value = []
      list.clear()
      window.scrollTo({ top: 0, behavior: 'instant' })
    } else {
      backToStart()
    }
    load()
  },
)

// 选着的类别在这次搜索里一个结果也没有（比如换了一个词）：回到"全部"。
watch(counts, (now) => {
  const type = filter.value.type
  if (now && type !== 'all' && now[type] === 0 && now.all + now.person > 0) apply({ type: 'all' })
})

const typeChips = computed(() => {
  const now = counts.value
  return TYPES.filter((type) => type === 'all' || type === filter.value.type || (now?.[type] ?? 0) > 0).map(
    (type) => ({ type, label: t(TYPE_LABELS[type]), count: now?.[type] }),
  )
})
const sortOptions = computed(() => SORTS.map((sort) => ({ value: sort, label: t(SORT_LABELS[sort]) })))

// ── 显示哪一种状态
const view = computed<'intro' | 'error' | 'wait' | 'none' | 'list'>(() => {
  if (!q.value) return 'intro'
  if (error.value) return 'error'
  const now = counts.value
  if (waiting.value || total.value === null || !now) return 'wait'
  return now.all + now.person === 0 ? 'none' : 'list'
})
const foundText = computed(() => {
  const now = counts.value
  return now ? t('search.found', { n: now.all, p: now.person }) : ''
})

function retry() {
  void list.reset()
}

// 网络恢复后，把没加载出来的部分重新取一次。
watch(online, (now) => {
  if (!now || !q.value) return
  if (error.value) void list.reset()
  else if (moreError.value) void retryMore()
})

function submitBox() {
  const text = box.value.trim()
  if (!text) return
  shelf.remember(text)
  void router.push(resultsRoute(text))
}

/** 从结果里点开一部影片：记一次点击，"大家在搜"据此统计。 */
function onPick(item: ItemCard) {
  reportHit(item.id)
}

onMounted(load)
</script>

<template>
  <div class="page">
    <header class="page-h col">
      <form class="m-search" role="search" @submit.prevent="submitBox">
        <label class="search-box big">
          <Icon name="search" :size="19" />
          <input
            v-model="box"
            type="search"
            enterkeyhint="search"
            autocomplete="off"
            autocapitalize="off"
            spellcheck="false"
            :maxlength="MAX_QUERY"
            :placeholder="t('search.ph')"
            :aria-label="t('search.ph')"
          />
        </label>
      </form>
      <div v-if="q">
        <h1 class="search-q">{{ t('search.title', { q }) }}</h1>
        <!-- 数量没到之前这一行也占着位置，到了以后不会把下面的内容顶下去。 -->
        <p>{{ foundText || ' ' }}</p>
      </div>
      <div v-else>
        <h1>{{ t('nav.search') }}</h1>
        <p>{{ t('search.intro') }}</p>
      </div>
    </header>

    <div ref="anchor" />
    <div v-if="view === 'wait' || view === 'list'" class="fbar">
      <div class="chips" role="group" :aria-label="t('search.types')">
        <Chip
          v-for="chip in typeChips"
          :key="chip.type"
          :on="filter.type === chip.type"
          :count="chip.count"
          @click="apply({ type: chip.type })"
        >
          {{ chip.label }}
        </Chip>
      </div>
      <div v-if="!byPerson" class="fb-right">
        <Dropdown
          :model-value="filter.sort"
          :options="sortOptions"
          :label="t('lib.sort')"
          icon="sort"
          @update:model-value="apply({ sort: $event })"
        />
      </div>
    </div>

    <div
      v-if="view === 'intro' && trending.length"
      class="sp-chips center"
      role="group"
      :aria-label="t('search.trending')"
    >
      <RouterLink
        v-for="title in trending"
        :key="title"
        class="chip"
        :to="resultsRoute(title)"
        @click="shelf.remember(title)"
      >
        {{ title }}
      </RouterLink>
    </div>
    <ErrorState v-else-if="view === 'error'" :busy="list.loading.value" @retry="retry" />
    <EmptyState
      v-else-if="view === 'none'"
      icon="search"
      :title="t('search.none', { q })"
      :text="t('search.noneHint')"
    >
      <Btn size="sm" to="/">{{ t('act.backHome') }}</Btn>
    </EmptyState>
    <template v-else-if="view === 'wait' || view === 'list'">
      <p v-if="view === 'wait'" class="sr" role="status">{{ t('state.loading') }}</p>

      <template v-if="byPerson">
        <div v-if="view === 'wait'" class="cast grid-cast" aria-hidden="true">
          <div v-for="n in 8" :key="n" class="person">
            <span class="sk person-wait" />
            <span class="sk sk-line" />
          </div>
        </div>
        <div v-else class="cast grid-cast">
          <RouterLink
            v-for="person in people"
            :key="person.id"
            class="person"
            :to="resultsRoute(person.name)"
            @click="shelf.remember(person.name)"
          >
            <PersonAvatar :name="person.name" :src="person.image" :size="108" />
            <b><Marked :text="person.name" :marks="person.marks" /></b>
            <span>{{ t('search.works', { n: person.count }) }}</span>
          </RouterLink>
          <div v-for="n in loadingMore ? 4 : 0" :key="`more-${n}`" class="person" aria-hidden="true">
            <span class="sk person-wait" />
            <span class="sk sk-line" />
          </div>
        </div>
      </template>
      <template v-else>
        <section v-if="view === 'list' && people.length" class="sec flush">
          <h2>{{ t('search.people') }}</h2>
          <div class="cast" role="group" :aria-label="t('search.people')">
            <RouterLink
              v-for="person in people"
              :key="person.id"
              class="person"
              :to="resultsRoute(person.name)"
              @click="shelf.remember(person.name)"
            >
              <PersonAvatar :name="person.name" :src="person.image" :size="92" />
              <b><Marked :text="person.name" :marks="person.marks" /></b>
              <span>{{ t('search.works', { n: person.count }) }}</span>
            </RouterLink>
          </div>
        </section>
        <h2 v-if="view === 'list' && people.length" class="sub-h">{{ t('search.titles') }}</h2>
        <!-- 每次从头加载完成后网格整个重建一次，卡片重新依次进入。 -->
        <MediaGrid
          :key="round"
          :items="cards"
          :wide="filter.type === 'video'"
          :placeholders="view === 'wait' ? 12 : 0"
          :loading-more="loadingMore"
          @pick="onPick"
        />
      </template>

      <div v-if="moreError" class="more-fail" role="alert">
        <span>{{ t('lib.moreFailed') }}</span>
        <Btn size="sm" icon="refresh" @click="retryMore">{{ t('act.retry') }}</Btn>
      </div>
    </template>
    <div ref="sentinel" aria-hidden="true" />
  </div>
</template>

<style>
.page-h.col {
  flex-direction: column;
  align-items: stretch;
}
/* 搜索词可能很长：允许折行，不把页面撑宽。 */
.search-q {
  overflow-wrap: anywhere;
}
/* 手机上页面顶部的大号搜索框；桌面上用导航栏里的那个。 */
.m-search {
  display: none;
}
/* 排在影片前面的演员区，贴着页面自己的左右边距。 */
.sec.flush {
  padding: 0;
  margin-top: 8px;
}
.sec.flush .cast,
.cast.grid-cast {
  margin: 0;
  padding: 4px 0;
}
.cast.grid-cast {
  flex-wrap: wrap;
  gap: 30px;
}
.sub-h {
  margin: 44px 0 18px;
  font-size: var(--fs-20);
  font-weight: 650;
  letter-spacing: 0.01em;
}
/* 等演员结果时的骨架 */
.person-wait {
  width: 108px;
  height: 108px;
  border-radius: 50%;
}
.person .sk-line {
  width: 64px;
}
@media (max-width: 820px) {
  .m-search {
    display: block;
    margin-bottom: 8px;
  }
}
</style>

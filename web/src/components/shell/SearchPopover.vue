<script setup lang="ts">
import { computed, nextTick, watch } from 'vue'
import { RouterLink } from 'vue-router'
import type { SearchItem, Suggest } from '@/api/types'
import Icon from '@/components/base/Icon.vue'
import Marked from '@/components/base/Marked.vue'
import Art from '@/components/media/Art.vue'
import PersonAvatar from '@/components/media/PersonAvatar.vue'
import type { SuggestOption, SuggestState } from '@/composables/useSearchSuggest'
import { t, tn } from '@/i18n'
import { wideImage } from '@/utils/image'

// 搜索预览的内容：桌面搜索框下面的浮层和手机的全屏搜索层用的是同一份。
const props = defineProps<{
  state: SuggestState
  /** 这份结果对应的搜索词（"没有找到某某"里用）。 */
  query: string
  result: Suggest | null
  /** 可以用方向键选中的各项，顺序就是显示的顺序。 */
  options: SuggestOption[]
  /** 方向键选中的是第几项；没有选中时是 -1。 */
  active: number
  trending: string[]
  recent: string[]
  /** 结果列表的 id；输入框用它指明自己控制的是哪个列表。 */
  listId: string
}>()

const emit = defineEmits<{
  /** 点了某一项，页面即将跳过去。 */
  pick: [option: SuggestOption]
  /** 点了一个筹码：把这个词填进输入框。 */
  fill: [text: string]
  clearRecent: []
}>()

/** 回车键的键帽符号，各语言相同，不经过语言包。 */
const ENTER_KEY = '↵'

/** 每一组的第一项前面放组名。 */
const heads = computed(() => {
  const firstItem = props.options.findIndex((option) => option.kind === 'item')
  const firstPerson = props.options.findIndex((option) => option.kind === 'person')
  return props.options.map((_, i) =>
    i === firstItem ? t('search.titles') : i === firstPerson ? t('search.people') : '',
  )
})

function keyOf(option: SuggestOption): string {
  if (option.kind === 'item') return `i${option.item.id}`
  return option.kind === 'person' ? `p${option.person.id}` : 'all'
}

/** 影片标题下的一行小字：类别、年份，因为演员才搜到的再加上"某某 出演"（因为原名才搜到的，原名跟在后面）。 */
function sub(item: SearchItem): string {
  const kind =
    item.type === 'series' ? t('kind.series') : item.type === 'video' ? t('kind.video') : t('kind.movie')
  const via = item.via ? t('search.via', { n: item.via.person }) : undefined
  return [kind, item.year, via].filter((part) => part !== undefined && part !== '').join('　')
}

// 方向键选中的项不在视野里时，把它滚进来。
watch(
  () => props.active,
  async (index) => {
    if (index < 0) return
    await nextTick()
    document.getElementById(`${props.listId}-${index}`)?.scrollIntoView({ block: 'nearest' })
  },
)
</script>

<template>
  <div v-if="state === 'results'" :id="listId" role="listbox" :aria-label="t('nav.search')">
    <template v-for="(option, i) in options" :key="keyOf(option)">
      <div v-if="heads[i]" class="sp-h" role="presentation">{{ heads[i] }}</div>
      <RouterLink
        v-if="option.kind === 'item'"
        :id="`${listId}-${i}`"
        class="sp-item"
        :class="{ on: i === active }"
        role="option"
        :aria-selected="i === active"
        :to="option.to"
        @click="emit('pick', option)"
      >
        <Art
          :src="option.item.art.poster ?? wideImage(option.item)"
          :title="option.item.title"
          :max="160"
          sizes="42px"
        />
        <div class="sp-tx">
          <b><Marked :text="option.item.title" :marks="option.item.marks" /></b>
          <span>
            {{ sub(option.item) }}
            <span v-if="option.item.original" class="sp-orig">
              <Marked :text="option.item.original.title" :marks="option.item.original.marks" />
            </span>
          </span>
        </div>
        <span v-if="option.item.rating" class="rate">
          <Icon name="star" :size="12" />{{ option.item.rating.toFixed(1) }}
        </span>
      </RouterLink>
      <RouterLink
        v-else-if="option.kind === 'person'"
        :id="`${listId}-${i}`"
        class="sp-item"
        :class="{ on: i === active }"
        role="option"
        :aria-selected="i === active"
        :to="option.to"
        @click="emit('pick', option)"
      >
        <PersonAvatar :name="option.person.name" :src="option.person.image" :size="40" />
        <div class="sp-tx">
          <b><Marked :text="option.person.name" :marks="option.person.marks" /></b>
          <span>{{ t('search.works', { n: option.person.count }) }}</span>
        </div>
      </RouterLink>
      <RouterLink
        v-else
        :id="`${listId}-${i}`"
        class="sp-all"
        :class="{ on: i === active }"
        role="option"
        :aria-selected="i === active"
        :to="option.to"
        @click="emit('pick', option)"
      >
        <span>{{ tn('search.all', result?.total ?? 0) }}</span>
        <kbd aria-hidden="true">{{ ENTER_KEY }}</kbd>
      </RouterLink>
    </template>
  </div>

  <div v-else-if="state === 'none'" class="sp-empty" role="status">
    <Icon name="search" :size="22" />
    <b>{{ t('search.none', { q: query }) }}</b>
    <span>{{ t('search.noneHint') }}</span>
  </div>

  <div v-else-if="state === 'error'" class="sp-empty" role="alert">
    <Icon name="warn" :size="22" />
    <b>{{ t('state.errorT') }}</b>
    <span>{{ t('state.errorD') }}</span>
  </div>

  <div v-else-if="state === 'wait'" role="status" :aria-label="t('state.loading')">
    <div v-for="n in 3" :key="n" class="sp-item" aria-hidden="true">
      <span class="sk sp-wait-art" />
      <div class="sp-tx">
        <span class="sk sk-line" />
        <span class="sk sk-line short" />
      </div>
    </div>
  </div>

  <template v-else>
    <template v-if="recent.length">
      <div class="sp-h sp-h-row">
        <span>{{ t('search.recent') }}</span>
        <button type="button" class="sp-clear" @click="emit('clearRecent')">
          {{ t('search.clearRecent') }}
        </button>
      </div>
      <div class="sp-chips" role="group" :aria-label="t('search.recent')">
        <button v-for="q in recent" :key="q" type="button" class="chip" @click="emit('fill', q)">
          {{ q }}
        </button>
      </div>
    </template>
    <template v-if="trending.length">
      <div class="sp-h">{{ t('search.trending') }}</div>
      <div class="sp-chips" role="group" :aria-label="t('search.trending')">
        <button
          v-for="title in trending"
          :key="title"
          type="button"
          class="chip"
          @click="emit('fill', title)"
        >
          {{ title }}
        </button>
      </div>
    </template>
  </template>
</template>

<style>
.sp-h {
  padding: 12px 12px 6px;
  font-size: var(--fs-12);
  font-weight: 600;
  color: var(--text-3);
}
/* "最近搜索"这一行右边带一个清除。 */
.sp-h-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.sp-clear {
  font-size: var(--fs-12);
  font-weight: 500;
  color: var(--text-3);
  transition: color var(--t-fast);
}
.sp-clear:hover {
  color: var(--text);
}
.sp-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding: 4px 10px 12px;
}
.sp-chips.center {
  padding: 8px 0 0;
}
/* 筹码里是片名或搜过的词，太长时截断，不把浮层撑开。 */
.sp-chips .chip {
  display: inline-block;
  max-width: 100%;
  line-height: 36px;
  overflow: hidden;
  text-overflow: ellipsis;
}
.sp-item {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 8px 10px;
  border-radius: var(--r-s);
  transition: background var(--t-fast);
}
.sp-item:hover,
.sp-item:focus-visible,
.sp-item.on {
  background: var(--fill);
}
.sp-item .ph {
  width: 42px;
  aspect-ratio: 2/3;
  border-radius: 7px;
  flex: none;
}
.sp-item .noart {
  padding: 6px;
}
.sp-item .noart b {
  display: none;
}
.sp-item .noart svg {
  width: 60%;
}
.sp-tx {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.sp-tx b {
  font-size: var(--fs-15);
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.sp-tx span {
  font-size: var(--fs-12);
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.sp-tx .sp-orig {
  margin-left: 0.6em;
}
.sp-all {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 6px;
  padding: 13px 12px;
  border-top: 0.5px solid var(--hairline-strong);
  font-size: var(--fs-13);
  font-weight: 600;
  color: var(--text-2);
  border-radius: 0 0 var(--r-s) var(--r-s);
}
.sp-all:hover,
.sp-all.on {
  color: var(--text);
}
.sp-all kbd {
  font: 500 11px/1 var(--font);
  padding: 4px 6px;
  border-radius: 6px;
  border: 1px solid var(--hairline-strong);
  color: var(--text-3);
}
.sp-empty {
  display: grid;
  justify-items: center;
  gap: 6px;
  padding: 36px 24px;
  text-align: center;
  color: var(--text-3);
}
.sp-empty b {
  color: var(--text);
  font-size: var(--fs-15);
  margin-top: 6px;
  overflow-wrap: anywhere;
}
.sp-empty span {
  font-size: var(--fs-13);
}
/* 等结果时的骨架：与结果行同样的高度，结果来了不跳动。 */
.sp-wait-art {
  width: 42px;
  aspect-ratio: 2/3;
  border-radius: 7px;
  flex: none;
}
.sp-tx .sk-line {
  margin-top: 0;
}
.sp-tx .sk-line.short {
  margin-top: 6px;
}
</style>

<script setup lang="ts">
import { RouterLink } from 'vue-router'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { Episode, Season } from '@/api/types'
import Dropdown from '@/components/base/Dropdown.vue'
import Icon from '@/components/base/Icon.vue'
import Seg from '@/components/base/Seg.vue'
import { t } from '@/i18n'
import { episodeLabel, formatDuration, progressPercent, seasonLabel } from '@/utils/format'
import { SIZES } from '@/utils/image'
import Art from './Art.vue'
import ErrorState from './ErrorState.vue'

const props = defineProps<{
  seasons: Season[]
  /** 当前显示的是第几季。 */
  season: number
  /** 这一季的分集；还没取到时不传，显示骨架。 */
  episodes?: Episode[]
  /** 这一季没取到。 */
  failed?: boolean
  /** 正在重试。 */
  busy?: boolean
}>()

const emit = defineEmits<{ pick: [season: number]; retry: [] }>()

/** 季数多于这个数时，分段控件太长，改用下拉菜单。 */
const SEG_MAX = 6

const options = computed(() =>
  props.seasons.map((s) => ({ value: String(s.number), label: seasonLabel(s.number) })),
)
const selected = computed(() => String(props.season))

// ── 分段控件放不下时（手机上季数稍多，或文字较长的语言）也改用下拉菜单，不把页面撑宽。
const head = ref<HTMLElement | null>(null)
const cramped = ref(false)
/** 分段控件完整排开要多宽。量到以后记着，换成下拉菜单期间靠它判断变宽以后能不能换回来。 */
let needed = 0
let headWatcher: ResizeObserver | undefined

function fit() {
  const el = head.value
  if (!el) return
  const seg = el.querySelector<HTMLElement>('.seg')
  if (seg) needed = seg.offsetWidth
  cramped.value = needed > el.clientWidth
}

// 季或文字变了（比如切换语言），宽度要重新量：先换回分段控件，量完再决定。
watch(options, async () => {
  needed = 0
  cramped.value = false
  await nextTick()
  fit()
})

onMounted(() => {
  fit()
  if (head.value && typeof ResizeObserver === 'function') {
    headWatcher = new ResizeObserver(fit)
    headWatcher.observe(head.value)
  }
})
onBeforeUnmount(() => headWatcher?.disconnect())

/** 骨架的行数：这一季有几集就放几行，免得内容到了以后高度跳一下。 */
const waitingRows = computed(() => {
  const count = props.seasons.find((s) => s.number === props.season)?.episodeCount ?? 6
  return Math.min(Math.max(count, 1), 12)
})

function pick(value: string) {
  emit('pick', Number(value))
}

/** 看了一部分的分集显示进度；没看过或已看完的不显示。 */
function progress(episode: Episode): number | null {
  const state = episode.user
  if (!state || state.played || state.positionMs <= 0) return null
  return progressPercent(state)
}
</script>

<template>
  <section id="episodes" class="sec">
    <header ref="head" class="sec-h">
      <h2>{{ t('detail.episodes') }}</h2>
      <template v-if="seasons.length > 1">
        <Dropdown
          v-if="seasons.length > SEG_MAX || cramped"
          :model-value="selected"
          :options="options"
          :label="t('detail.season')"
          @update:model-value="pick"
        />
        <Seg
          v-else
          :model-value="selected"
          :options="options"
          :label="t('detail.season')"
          @update:model-value="pick"
        />
      </template>
      <!-- 只有一季、又不是第一季（比如只有特别篇）时，写明是哪一季。 -->
      <span v-else-if="season !== 1" class="eps-season">{{ seasonLabel(season) }}</span>
    </header>

    <ErrorState v-if="failed" :busy="busy" @retry="emit('retry')" />

    <div v-else-if="!episodes" class="eps" aria-hidden="true">
      <div v-for="n in waitingRows" :key="n" class="ep">
        <div class="ep-th"><div class="sk wide" /></div>
        <div class="ep-tx">
          <div class="sk sk-line short" />
          <div class="sk sk-line" />
        </div>
      </div>
    </div>

    <!-- 换季时列表整个重建，各集重新依次进入。 -->
    <div v-else :key="season" class="eps reveal">
      <RouterLink
        v-for="(episode, i) in episodes"
        :id="`ep-${episode.id}`"
        :key="episode.id"
        class="ep"
        :to="`/play/${episode.id}`"
        :style="{ '--i': Math.min(i, 10) }"
      >
        <div class="ep-th">
          <Art
            :src="episode.art.thumb"
            :title="episode.title || episodeLabel(episode)"
            shape="wide"
            :sizes="SIZES.episode"
          />
          <span class="wplay"><Icon name="play" :size="20" /></span>
          <div v-if="progress(episode) !== null" class="prog">
            <i :style="{ width: `${progress(episode)}%` }" />
          </div>
          <span v-else-if="episode.user?.played" class="seen">
            <Icon name="check" :size="13" /><span class="sr">{{ t('toast.seen') }}</span>
          </span>
        </div>
        <div class="ep-tx">
          <!-- 没有标题的分集，"第 N 集"就是它的标题。 -->
          <template v-if="episode.title">
            <span class="ep-n">{{ episodeLabel(episode) }}</span>
            <b>{{ episode.title }}</b>
          </template>
          <b v-else>{{ episodeLabel(episode) }}</b>
          <p v-if="episode.overview">{{ episode.overview }}</p>
          <span v-if="episode.runtimeMs" class="ep-d">{{ formatDuration(episode.runtimeMs) }}</span>
        </div>
      </RouterLink>
    </div>
  </section>
</template>

<style>
.eps {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 430px), 1fr));
  gap: 10px 28px;
}
.eps-season {
  font-size: var(--fs-13);
  font-weight: 600;
  color: var(--text-3);
}
.ep {
  display: flex;
  gap: 18px;
  padding: 12px;
  margin: 0 -12px;
  border-radius: var(--r-l);
  transition: background var(--t-fast);
}
a.ep:hover {
  background: var(--fill);
}
.ep-th .wplay {
  left: 50%;
  top: 50%;
  bottom: auto;
  margin: -22px 0 0 -22px;
}
a.ep:hover .wplay,
a.ep:focus-visible .wplay {
  opacity: 1;
  transform: none;
}
.ep-th {
  position: relative;
  width: clamp(140px, 38%, 200px);
  flex: none;
  align-self: flex-start;
}
.ep-th .ph,
.ep-th .sk {
  border-radius: var(--r-s);
}
.ep-th .prog {
  left: 8px;
  right: 8px;
  bottom: 7px;
}
.seen {
  position: absolute;
  right: 7px;
  top: 7px;
  width: 22px;
  height: 22px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: var(--seen);
  color: var(--float-ink);
}
.ep-tx {
  min-width: 0;
  display: grid;
  align-content: center;
  gap: 3px;
}
.ep-n,
.ep-d {
  font-size: var(--fs-12);
  color: var(--text-3);
  font-weight: 550;
}
.ep-tx b {
  font-size: var(--fs-15);
  font-weight: 600;
}
.ep-tx p {
  font-size: var(--fs-13);
  color: var(--text-2);
  line-height: 1.5;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
@media (max-width: 820px) {
  .ep {
    gap: 14px;
  }
  .ep-tx p {
    display: none;
  }
}
</style>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { fetchEpisodes, fetchItem } from '@/api/library'
import type { Episode, Season } from '@/api/types'
import IconBtn from '@/components/base/IconBtn.vue'
import Art from '@/components/media/Art.vue'
import { t } from '@/i18n'
import { episodeLabel, formatDuration, seasonLabel } from '@/utils/format'

const props = defineProps<{
  open: boolean
  seriesId: number
  /** 正在播放的分集与它所在的季。 */
  episodeId: number
  season: number
}>()
defineEmits<{ close: [] }>()

const seasons = ref<Season[]>([])
const shown = ref(props.season)
const lists = reactive(new Map<number, Episode[]>())
const failed = ref(false)
const list = ref<HTMLElement | null>(null)
let request: AbortController | undefined

async function load(number: number) {
  request?.abort()
  const current = new AbortController()
  request = current
  failed.value = false
  try {
    if (!seasons.value.length) {
      const series = await fetchItem(props.seriesId, current.signal)
      seasons.value = series.seasons ?? []
    }
    if (!lists.has(number)) lists.set(number, await fetchEpisodes(props.seriesId, number, current.signal))
  } catch {
    if (!current.signal.aborted) failed.value = true
    return
  }
  if (current.signal.aborted) return
  await nextTick()
  list.value?.querySelector('.pl-ep.on')?.scrollIntoView({ block: 'center' })
}

// 打开时才去取；换了一集（自动接下一集）后，面板回到正在播放的那一季。
watch(
  () => [props.open, props.season, props.episodeId] as const,
  ([open, season]) => {
    if (!open) return
    shown.value = season
    void load(season)
  },
  { immediate: true },
)
function pick(number: number) {
  shown.value = number
  void load(number)
}
onBeforeUnmount(() => request?.abort())
</script>

<template>
  <aside class="pl-panel glass" :class="{ open }" :aria-hidden="!open" :inert="!open">
    <header>
      <b>{{ seasonLabel(shown) }}</b>
      <IconBtn icon="x" :label="t('act.close')" @click="$emit('close')" />
    </header>
    <div v-if="seasons.length > 1" class="pl-seasons">
      <button
        v-for="s in seasons"
        :key="s.number"
        type="button"
        class="chip"
        :class="{ on: s.number === shown }"
        @click="pick(s.number)"
      >
        {{ seasonLabel(s.number) }}
      </button>
    </div>
    <div ref="list" class="pl-eps">
      <p v-if="failed" class="pl-eps-note">
        {{ t('errors.network') }}
        <button type="button" @click="load(shown)">{{ t('pl.retry') }}</button>
      </p>
      <RouterLink
        v-for="episode in lists.get(shown) ?? []"
        :key="episode.id"
        class="pl-ep"
        :class="{ on: episode.id === episodeId }"
        :to="`/play/${episode.id}`"
        replace
      >
        <Art
          :src="episode.art.thumb"
          :title="episode.title || episodeLabel(episode)"
          shape="wide"
          sizes="124px"
          :max="480"
        />
        <div>
          <span>
            {{ episodeLabel(episode)
            }}<template v-if="episode.id === episodeId">　{{ t('pl.playing') }}</template>
          </span>
          <b v-if="episode.title">{{ episode.title }}</b>
          <em v-if="episode.runtimeMs">{{ formatDuration(episode.runtimeMs) }}</em>
        </div>
      </RouterLink>
    </div>
  </aside>
</template>

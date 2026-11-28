<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { ApiError } from '@/api/client'
import { downloadSubtitle, searchSubtitles } from '@/api/playback'
import type { PlaybackSubtitle, SubtitleHit } from '@/api/types'
import IconBtn from '@/components/base/IconBtn.vue'
import { t } from '@/i18n'
import { languageName } from '@/utils/format'

/** 在线搜索字幕：候选由字幕插件给出，选中后由服务器下载并保存，之后和本地字幕一样可以选。 */
const props = defineProps<{
  open: boolean
  sessionId: string
}>()
const emit = defineEmits<{
  close: []
  /** 一条字幕下载好了，可以显示。 */
  added: [track: PlaybackSubtitle]
}>()

const results = ref<SubtitleHit[]>([])
const state = ref<'idle' | 'busy' | 'done' | 'failed' | 'limited'>('idle')
const fetching = ref('')
const failedKey = ref('')
let request: AbortController | undefined
let searched = ''

function pluginName(name: SubtitleHit['plugin']): string {
  if (typeof name === 'string') return name
  return name.en ?? Object.values(name)[0] ?? ''
}

async function search() {
  request?.abort()
  const current = new AbortController()
  request = current
  state.value = 'busy'
  failedKey.value = ''
  try {
    const found = await searchSubtitles(props.sessionId, current.signal)
    if (current.signal.aborted) return
    results.value = found.results
    searched = props.sessionId
    state.value = 'done'
  } catch (error) {
    if (current.signal.aborted) return
    state.value = error instanceof ApiError && error.code === 'rate_limited' ? 'limited' : 'failed'
  }
}

async function pick(hit: SubtitleHit) {
  if (fetching.value) return
  fetching.value = hit.key
  failedKey.value = ''
  try {
    const track = await downloadSubtitle(props.sessionId, hit.key)
    emit('added', track)
    emit('close')
  } catch (error) {
    // 候选过期了（放了半小时以上）：重新搜一次。
    if (error instanceof ApiError && error.code === 'not_found') void search()
    else failedKey.value = hit.key
  } finally {
    fetching.value = ''
  }
}

// 打开时才去搜；同一次播放里再打开，沿用上一次的结果。
watch(
  () => [props.open, props.sessionId] as const,
  ([open, sessionId]) => {
    if (open && (searched !== sessionId || state.value === 'failed' || state.value === 'limited'))
      void search()
  },
  { immediate: true },
)
onBeforeUnmount(() => request?.abort())
</script>

<template>
  <aside class="pl-panel glass" :class="{ open }" :aria-hidden="!open" :inert="!open">
    <header>
      <b>{{ t('pl.subSearch') }}</b>
      <IconBtn icon="x" :label="t('act.close')" @click="$emit('close')" />
    </header>
    <div class="pl-eps">
      <p v-if="state === 'busy'" class="pl-eps-note" role="status">{{ t('pl.subSearching') }}</p>
      <p v-else-if="state === 'failed' || state === 'limited'" class="pl-eps-note">
        {{ state === 'limited' ? t('errors.rate_limited') : t('pl.subSearchFailed') }}
        <button type="button" @click="search">{{ t('pl.retry') }}</button>
      </p>
      <p v-else-if="state === 'done' && !results.length" class="pl-eps-note">{{ t('pl.subNone') }}</p>
      <button
        v-for="hit in results"
        v-show="state === 'done'"
        :key="hit.key"
        type="button"
        class="pl-sub"
        :class="{ busy: fetching === hit.key }"
        :disabled="!!fetching"
        @click="pick(hit)"
      >
        <span>
          {{ languageName(hit.language) || t('pl.subUnknownLang') }}　{{ hit.format.toUpperCase() }}　{{
            pluginName(hit.plugin)
          }}
        </span>
        <b>{{ hit.title }}</b>
        <em v-if="fetching === hit.key">{{ t('pl.subtitleLoading') }}</em>
        <em v-else-if="failedKey === hit.key" class="bad">{{ t('pl.subDownloadFailed') }}</em>
      </button>
    </div>
  </aside>
</template>

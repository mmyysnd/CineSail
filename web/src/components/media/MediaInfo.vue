<script setup lang="ts">
import { computed } from 'vue'
import type { AudioTrack, SubtitleTrack, Version } from '@/api/types'
import Icon from '@/components/base/Icon.vue'
import SelectInput from '@/components/base/SelectInput.vue'
import Tag from '@/components/base/Tag.vue'
import { t } from '@/i18n'
import { usePrefsStore } from '@/stores/prefs'
import { preferredTrack } from '@/utils/language'
import {
  audioLabel,
  hdrLabel,
  shouldShowVersionCards,
  subtitleLabel,
  versionCodecs,
  versionFile,
  videoLabel,
} from '@/utils/format'
import {
  defaultSubtitle,
  defaultVersion,
  formatSubtitleOptions,
  selectableSubtitles,
} from '@/utils/subtitles'

const props = defineProps<{
  versions: Version[]
  /** 文件所在位置；只有管理员拿得到。 */
  path?: string
  /** 登录用户上次播放该条目时记住的版本与字幕。 */
  lastVersionId?: number
  lastSubtitle?: string
}>()

/** 选中的版本（编号）。决定"播放"按钮播哪个文件。 */
const selected = defineModel<number>('selected')
/** 用户在详情页显式选中的字幕（ref 或 off）；未改过时为 undefined。 */
const subtitle = defineModel<string>('subtitle')

const prefs = usePrefsStore().player
const showCards = computed(() => shouldShowVersionCards(props.versions))
const current = computed(
  () =>
    props.versions.find((v) => v.id === selected.value) ??
    defaultVersion(props.versions, props.lastVersionId),
)

const selectable = computed(() => (current.value ? selectableSubtitles(current.value) : []))
const subtitleOptions = computed(() =>
  selectable.value.length
    ? [
        { value: 'off', label: t('detail.subOff') },
        ...formatSubtitleOptions(selectable.value, {
          external: t('detail.externalSubtitle'),
          embedded: t('detail.embeddedSubtitle'),
        }),
      ]
    : [],
)
const activeSubtitle = computed({
  get: () => {
    const version = current.value
    if (!version || !selectable.value.length) return 'off'
    const chosen = subtitle.value
    if (chosen === 'off' || (chosen && selectable.value.some((track) => track.ref === chosen))) {
      return chosen
    }
    return defaultSubtitle(version, props.lastVersionId, props.lastSubtitle, prefs.subtitleLang)
  },
  set: (value: string) => {
    subtitle.value = value
  },
})

function pickVersion(id: number) {
  if (current.value?.id === id) return
  selected.value = id
  subtitle.value = undefined
}

function isHdr(version: Version): boolean {
  return Boolean(version.video && hdrLabel(version.video.hdr) !== 'SDR')
}

// 这里只预览本机偏好，最终音轨仍由服务端结合观看记录与播放能力决定。
const preferredAudio = computed(() => preferredTrack(current.value?.audio ?? [], prefs.audioLang))

/** 没有偏好时突出文件默认轨道，没有标明默认的，第一条算。 */
function isMain(
  track: AudioTrack | SubtitleTrack,
  index: number,
  all: readonly (AudioTrack | SubtitleTrack)[],
): boolean {
  return all.some((x) => x.isDefault) ? track.isDefault : index === 0
}

const hasTracks = computed(() => {
  const version = current.value
  if (!version) return false
  return !showCards.value || version.audio.length > 0 || version.subtitles.length > 0 || Boolean(props.path)
})
</script>

<template>
  <section class="sec">
    <h2>{{ t(showCards ? 'detail.versions' : 'detail.media') }}</h2>

    <!-- 多个文件，或单文件打了明确版本标签时，展示版本卡片。 -->
    <div v-if="showCards" class="vers">
      <button
        v-for="version in versions"
        :key="version.id"
        type="button"
        class="ver"
        :class="{ on: version.id === current?.id }"
        :aria-pressed="version.id === current?.id"
        @click="pickVersion(version.id)"
      >
        <span class="ver-top">
          <b>{{ version.label }}</b>
          <Tag v-if="version.video" :tone="isHdr(version) ? 'gold' : undefined">
            {{ hdrLabel(version.video.hdr) }}
          </Tag>
        </span>
        <template v-if="version.video">
          <span class="ver-l">{{ versionCodecs(version) }}</span>
          <span class="ver-l dim">{{ versionFile(version) }}</span>
        </template>
        <template v-else>
          <span class="ver-l">{{ t(version.remote ? 'detail.remote' : 'detail.noInfo') }}</span>
          <span v-if="version.remote" class="ver-l dim">{{ t('detail.remoteHint') }}</span>
        </template>
        <Icon name="check" :size="16" class="ver-tick" />
      </button>
    </div>

    <div v-if="current && hasTracks" class="tracks" :class="{ solo: !showCards }">
      <!-- 单文件且未打版本标签时没有版本卡片，画面规格写在这里。 -->
      <div v-if="!showCards">
        <span>{{ t('detail.video') }}</span>
        <template v-if="current.video">
          <b>{{ videoLabel(current.video) }}</b>
          <b class="dim">{{ versionFile(current) }}</b>
        </template>
        <template v-else>
          <b>{{ t(current.remote ? 'detail.remote' : 'detail.noInfo') }}</b>
          <b v-if="current.remote" class="dim">{{ t('detail.remoteHint') }}</b>
        </template>
      </div>
      <div v-if="current.audio.length">
        <span>{{ t('detail.audio') }}</span>
        <b
          v-for="(track, i) in current.audio"
          :key="track.index"
          :class="{ dim: preferredAudio ? track !== preferredAudio : !isMain(track, i, current.audio) }"
        >
          {{ audioLabel(track) }}
        </b>
      </div>
      <div v-if="current.subtitles.length">
        <span>{{ t('detail.subs') }}</span>
        <SelectInput
          v-if="subtitleOptions.length"
          v-model="activeSubtitle"
          :options="subtitleOptions"
          :aria-label="t('detail.subs')"
          class="sub-select"
          :class="{ off: activeSubtitle === 'off' }"
        />
        <template v-else>
          <b
            v-for="(track, i) in current.subtitles"
            :key="track.ref"
            :class="{ dim: !isMain(track, i, current.subtitles) }"
          >
            {{ subtitleLabel(track) }}
          </b>
        </template>
      </div>
      <div v-if="path">
        <span>{{ t('detail.path') }}</span>
        <code>{{ path }}</code>
      </div>
    </div>
  </section>
</template>

<style>
.vers {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 14px;
  max-width: 900px;
}
.ver {
  position: relative;
  text-align: left;
  padding: 18px 20px;
  border-radius: var(--r-m);
  background: var(--surface);
  border: 1.5px solid transparent;
  box-shadow: 0 0 0 0.5px var(--hairline);
  display: grid;
  gap: 6px;
  transition:
    border-color var(--t-fast),
    background var(--t-fast),
    transform var(--t-fast) var(--ease);
}
.ver:hover {
  background: var(--surface-2);
}
.ver.on {
  border-color: var(--accent);
  background: var(--accent-soft);
}
.ver:focus-visible {
  border-radius: var(--r-m);
}
.ver-top {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  padding-right: 24px;
  min-width: 0;
}
.ver-top b {
  font-size: var(--fs-20);
  font-weight: 700;
  overflow-wrap: anywhere;
}
.ver-l {
  font-size: var(--fs-13);
  color: var(--text-2);
}
.ver .dim,
.tracks .dim {
  color: var(--text-3);
}
.ver-tick {
  position: absolute;
  right: 16px;
  top: 18px;
  color: var(--accent);
  opacity: 0;
}
.ver.on .ver-tick {
  opacity: 1;
}
.tracks {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 22px 40px;
  margin-top: 26px;
  max-width: 1100px;
  padding-top: 24px;
  border-top: 0.5px solid var(--hairline-strong);
}
/* 上面没有版本卡片时，不需要那条分隔线。 */
.tracks.solo {
  margin-top: 0;
  padding-top: 0;
  border-top: 0;
}
.tracks > div {
  display: grid;
  gap: 5px;
  align-content: start;
  min-width: 0;
}
.tracks > div > span {
  font-size: var(--fs-12);
  color: var(--text-3);
  font-weight: 600;
  margin-bottom: 3px;
}
.tracks b {
  font-size: var(--fs-13);
  font-weight: 500;
}
.tracks code {
  color: var(--text-2);
  word-break: break-all;
}
.tracks .sub-select {
  height: 36px;
  max-width: 280px;
  padding: 0 10px 0 12px;
  font-size: var(--fs-13);
  font-weight: 500;
  color: var(--text);
}
.tracks .sub-select:hover:not(:disabled):not(:focus) {
  background: var(--fill-hover);
}
.tracks .sub-select.off {
  color: var(--text-2);
}
@media (max-width: 820px) {
  .tracks .sub-select {
    max-width: none;
  }
}
</style>

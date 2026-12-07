<script setup lang="ts">
import { computed } from 'vue'
import type { AudioTrack, SubtitleTrack, Version } from '@/api/types'
import Icon from '@/components/base/Icon.vue'
import Tag from '@/components/base/Tag.vue'
import { t } from '@/i18n'
import {
  audioLabel,
  hdrLabel,
  shouldShowVersionCards,
  subtitleLabel,
  versionCodecs,
  versionFile,
  videoLabel,
} from '@/utils/format'

const props = defineProps<{
  versions: Version[]
  /** 文件所在位置；只有管理员拿得到。 */
  path?: string
}>()

/** 选中的版本（编号）。接通播放之后，它决定"播放"按钮播哪个文件。 */
const selected = defineModel<number>('selected')

const showCards = computed(() => shouldShowVersionCards(props.versions))
const current = computed(
  () =>
    props.versions.find((v) => v.id === selected.value) ??
    props.versions.find((v) => v.isDefault) ??
    props.versions[0],
)

function isHdr(version: Version): boolean {
  return Boolean(version.video && hdrLabel(version.video.hdr) !== 'SDR')
}

/** 播放时默认用的那一条正常显示，其余调淡；没有标明默认的，第一条算。 */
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
        @click="selected = version.id"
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
          :class="{ dim: !isMain(track, i, current.audio) }"
        >
          {{ audioLabel(track) }}
        </b>
      </div>
      <div v-if="current.subtitles.length">
        <span>{{ t('detail.subs') }}</span>
        <b
          v-for="(track, i) in current.subtitles"
          :key="track.ref"
          :class="{ dim: !isMain(track, i, current.subtitles) }"
        >
          {{ subtitleLabel(track) }}
        </b>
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
.tracks div {
  display: grid;
  gap: 5px;
  align-content: start;
  min-width: 0;
}
.tracks span {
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
</style>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import Icon from '@/components/base/Icon.vue'
import IconBtn from '@/components/base/IconBtn.vue'
import { t } from '@/i18n'
import type { Extensions } from '@/plugins-host'
import { clock } from '@/utils/playback'
import type { bufferedRanges } from './media'
import PlayerPanel from './PlayerPanel.vue'
import PlayerProgress from './PlayerProgress.vue'
import PlayerRange from './PlayerRange.vue'
import PluginControls from './PluginControls.vue'
import { controlLayout } from './settings'

const more = defineModel<boolean>('more', { required: true })
const props = defineProps<{
  visible: boolean
  paused: boolean
  hasNext: boolean
  hasEpisodes: boolean
  live: boolean
  sourceKey: string
  time: number
  duration: number
  buffered: ReturnType<typeof bufferedRanges>
  volume: number
  muted: boolean
  canAdjustVolume: boolean
  fullscreen: boolean
  pip: boolean
  canPip: boolean
  controls: Extensions['controls']
  settings: boolean
}>()

const emit = defineEmits<{
  play: []
  next: []
  seek: [time: number]
  dragging: [active: boolean]
  mute: []
  volume: [level: number]
  episodes: []
  settings: []
  fullscreen: []
  pip: []
}>()

const actions = ref<HTMLElement | null>(null)
const sound = ref<HTMLElement | null>(null)
const sizes = ref<HTMLElement | null>(null)
const items = computed(() => [...props.controls])
const layout = shallowRef(controlLayout(0, 0, false, false, []))
function measure() {
  if (!actions.value || !sound.value) return
  const { width, height } = actions.value.getBoundingClientRect()
  const volumeWidth = sound.value.getBoundingClientRect().width
  const widths = Array.from(sizes.value?.children ?? [], (el) => el.getBoundingClientRect().width)
  layout.value = controlLayout(width, height, props.hasEpisodes, props.canPip, widths, volumeWidth)
  if (!layout.value.more) more.value = false
}
const observer = new ResizeObserver(measure)
onMounted(() => {
  observer.observe(actions.value!)
  observer.observe(sound.value!)
})
onBeforeUnmount(() => observer.disconnect())
watch([items, () => props.hasEpisodes, () => props.canPip], measure, { flush: 'post' })
const plugins = computed(() => {
  const all = items.value
  const inline = all.slice(0, layout.value.plugins)
  return {
    left: inline.filter(([, control]) => control.position === 'left'),
    right: inline.filter(([, control]) => control.position === 'right'),
    menu: all.slice(inline.length),
  }
})

function openPip() {
  more.value = false
  emit('pip')
}
</script>

<template>
  <div class="pl-bottom" :inert="!visible">
    <div class="pl-timeline">
      <span v-if="live" class="pl-live">{{ t('pl.live') }}</span>
      <template v-else>
        <span>{{ clock(time) }}</span>
        <PlayerProgress
          :key="sourceKey"
          :time="time"
          :duration="duration"
          :buffered="buffered"
          @dragging="emit('dragging', $event)"
          @seek="emit('seek', $event)"
        />
        <span>{{ clock(duration) }}</span>
      </template>
    </div>
    <div class="pl-tools">
      <IconBtn
        :icon="paused ? 'play' : 'pause'"
        :label="t(paused ? 'act.play' : 'pl.pause')"
        :icon-size="26"
        @click="emit('play')"
      />
      <IconBtn v-if="hasNext" icon="next" :icon-size="23" :label="t('pl.next')" @click="emit('next')" />
      <IconBtn
        :icon="muted ? 'mute' : 'volume'"
        :label="t(muted ? 'pl.unmute' : 'pl.mute')"
        :icon-size="22"
        @click="emit('mute')"
      />
      <div ref="actions" class="pl-actions">
        <div ref="sound" class="pl-sound" :inert="!layout.volume">
          <PlayerRange
            v-if="canAdjustVolume"
            :min="0"
            :max="1"
            :step="0.01"
            :value="muted ? 0 : volume"
            :label="t('pl.volume')"
            :value-text="t('pl.percent', { n: muted ? 0 : Math.round(volume * 100) })"
            @input="emit('volume', $event)"
          />
        </div>
        <div v-if="items.length" ref="sizes" class="pl-measure" aria-hidden="true">
          <span v-for="[key, item] in items" :key="key">{{
            item.icon ? '' : (item.text ?? item.label)
          }}</span>
        </div>
        <PluginControls :items="plugins.left" />
        <div class="pl-spacer" />
        <PluginControls :items="plugins.right" />
        <IconBtn
          v-if="layout.more"
          icon="more"
          :label="t('pl.more')"
          aria-haspopup="dialog"
          :aria-expanded="more"
          @click="more = true"
        />
        <IconBtn
          v-if="layout.episodes"
          class="pl-episodes"
          icon="list"
          :label="t('pl.episodes')"
          :icon-size="23"
          @click="emit('episodes')"
        />
        <IconBtn
          v-if="layout.pip"
          icon="pip"
          :label="t(pip ? 'pl.pipExit' : 'pl.pip')"
          :icon-size="23"
          :aria-pressed="pip"
          @click="emit('pip')"
        />
      </div>
      <IconBtn
        class="pl-gear"
        icon="sliders"
        :label="t('pl.settings')"
        :icon-size="23"
        :aria-expanded="settings"
        aria-haspopup="dialog"
        @click="emit('settings')"
      />
      <IconBtn
        :icon="fullscreen ? 'shrink' : 'expand'"
        :label="t(fullscreen ? 'pl.exit' : 'pl.fullscreen')"
        :icon-size="23"
        @click="emit('fullscreen')"
      />
    </div>
  </div>
  <PlayerPanel v-if="layout.more" :open="more" :title="t('pl.more')" @close="more = false">
    <div class="pl-page">
      <PluginControls :items="plugins.menu" menu @select="more = false" />
      <button v-if="hasEpisodes && !layout.episodes" type="button" class="pl-row" @click="emit('episodes')">
        <Icon name="list" />{{ t('pl.episodes') }}
      </button>
      <button v-if="canPip && !layout.pip" type="button" class="pl-row" @click="openPip">
        <Icon name="pip" />{{ t(pip ? 'pl.pipExit' : 'pl.pip') }}
      </button>
    </div>
  </PlayerPanel>
</template>

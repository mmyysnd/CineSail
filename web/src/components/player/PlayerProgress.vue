<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { t } from '@/i18n'
import { clock } from '@/utils/playback'
import { clamp, type bufferedRanges } from './media'

const props = defineProps<{
  duration: number
  time: number
  buffered: ReturnType<typeof bufferedRanges>
}>()
const emit = defineEmits<{ seek: [seconds: number]; dragging: [active: boolean] }>()
const preview = ref<number>()
const drag = ref<number>()
const played = computed(() => (props.duration ? clamp(props.time / props.duration) : 0))
const position = computed(() => (drag.value === undefined ? played.value : (preview.value ?? played.value)))

function move(e: PointerEvent) {
  if (!props.duration || (drag.value !== undefined && e.pointerId !== drag.value)) return
  const box = (e.currentTarget as HTMLElement).getBoundingClientRect()
  if (box.width) preview.value = clamp((e.clientX - box.left) / box.width)
}
function start(e: PointerEvent) {
  if (drag.value !== undefined || !e.isPrimary || e.button !== 0 || !props.duration) return
  const el = e.currentTarget as HTMLElement
  el.setPointerCapture(e.pointerId)
  drag.value = e.pointerId
  emit('dragging', true)
  move(e)
}
function cancel() {
  if (drag.value !== undefined) emit('dragging', false)
  drag.value = undefined
  preview.value = undefined
}
function finish(e: PointerEvent) {
  if (e.pointerId !== drag.value) return
  move(e)
  if (preview.value !== undefined) emit('seek', preview.value * props.duration)
  cancel()
}
function key(e: KeyboardEvent) {
  // 左右键冒泡到播放器，和画面快捷键共用当前步长，只跳一次。
  if (!props.duration || (e.key !== 'Home' && e.key !== 'End')) return
  e.preventDefault()
  e.stopPropagation()
  emit('seek', e.key === 'Home' ? 0 : props.duration)
}
onBeforeUnmount(cancel)
</script>

<template>
  <div
    class="pl-progress"
    :class="{ dragging: drag !== undefined }"
    role="slider"
    tabindex="0"
    :aria-label="t('pl.progress')"
    :aria-valuemin="0"
    :aria-valuemax="duration"
    :aria-valuenow="position * duration"
    :aria-valuetext="clock(position * duration)"
    @keydown="key"
    @pointerdown="start"
    @pointermove="move"
    @pointerup="finish"
    @pointercancel="cancel"
    @lostpointercapture="cancel"
    @pointerleave="drag === undefined && cancel()"
  >
    <div class="pl-track">
      <i
        v-for="range in buffered"
        :key="range.start"
        :style="{ left: range.start * 100 + '%', width: (range.end - range.start) * 100 + '%' }"
      />
      <i class="pl-played" :style="{ transform: 'scaleX(' + position + ')' }" />
    </div>
    <span class="pl-knob" :style="{ left: position * 100 + '%' }" />
    <output v-if="preview !== undefined" class="pl-preview" :style="{ '--pl-preview': preview * 100 + '%' }">
      {{ clock(preview * duration) }}
    </output>
  </div>
</template>

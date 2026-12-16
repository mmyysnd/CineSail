<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import type { PlaybackChoice, PlaybackInfo } from '@/api/types'
import Icon from '@/components/base/Icon.vue'
import IconBtn from '@/components/base/IconBtn.vue'
import { t } from '@/i18n'
import type { Extensions } from '@/plugins-host'
import type { SeekStep } from '@/stores/prefs'
import { clamp } from './media'
import PlayerPanel from './PlayerPanel.vue'
import PlayerRange from './PlayerRange.vue'
import { offsetLabel, settingRows, type Aspect } from './settings'

const props = defineProps<{
  open: boolean
  info: PlaybackInfo
  rate: number
  seekStep: SeekStep
  aspect: Aspect
  subtitle: string
  offset: number
  settings: Extensions['settings']
}>()
const emit = defineEmits<{
  close: []
  search: []
  rate: [value: number]
  seekStep: [value: SeekStep]
  aspect: [value: Aspect]
  offset: [value: number]
  choice: [choice: PlaybackChoice]
}>()

const page = ref('')
const body = ref<HTMLElement | null>(null)
const rows = computed(() =>
  settingRows(
    props.info,
    props,
    props.settings,
    (value) => emit('choice', value),
    (value) => emit('rate', value),
    (value) => emit('aspect', value),
    (value) => emit('seekStep', value),
  ),
)
const current = computed(() => rows.value.find((row) => row.id === page.value))

function enter(id: string) {
  const row = rows.value.find((item) => item.id === id)
  if (id === 'search') emit('search')
  else if (row?.plugin) row.plugin.onChange(!row.switch)
  else page.value = id
}

function select(id: number | string) {
  const row = current.value
  if (row && id !== row.selected) row.select?.(id)
  emit('close')
}

function adjust(value: number) {
  emit('offset', clamp(value, 10, -10))
}

// 过渡中两页会短暂共存，退场页从第一帧起就不再参与键盘导航。
function leavePage(el: Element) {
  el.setAttribute('inert', '')
}

watch(
  () => props.open,
  (open) => {
    if (!open) page.value = ''
  },
)
watch(current, (row) => {
  if (!row && page.value) page.value = ''
})
watch(page, async (id, old) => {
  await nextTick()
  if (!props.open || page.value !== id) return
  const active = body.value
  if (!active) return
  const preferred = id
    ? active.querySelector<HTMLElement>('[aria-pressed="true"], input')
    : Array.from(active.querySelectorAll<HTMLElement>('[data-setting]')).find(
        (el) => el.dataset.setting === old,
      )
  const target = preferred ?? active.querySelector<HTMLElement>('button:not(:disabled)') ?? active
  target.focus({ preventScroll: true })
  target.scrollIntoView({ block: 'nearest', behavior: 'instant' })
})
</script>

<template>
  <PlayerPanel
    :open="open"
    :title="current?.label ?? t('pl.settings')"
    settings
    :nested="!!current"
    @back="page = ''"
    @close="emit('close')"
  >
    <div class="pl-pages">
      <Transition :name="page ? 'pl-forward' : 'pl-back'" @before-leave="leavePage">
        <div :key="page" ref="body" class="pl-page" tabindex="-1">
          <template v-if="!current">
            <button
              v-for="row in rows"
              :key="row.id"
              type="button"
              class="pl-row"
              :data-setting="row.id"
              :role="row.switch === undefined ? undefined : 'switch'"
              :aria-checked="row.switch"
              :title="row.value || row.label"
              @click="enter(row.id)"
            >
              <Icon :name="row.icon" />
              <span>{{ row.label }}</span>
              <i v-if="row.switch !== undefined" class="switch" :aria-checked="row.switch" />
              <template v-else>
                <small v-if="row.value">{{ row.value }}</small>
                <Icon name="chevR" :size="16" />
              </template>
            </button>
          </template>
          <div v-else-if="page === 'offset'" class="pl-offset">
            <output>{{ offsetLabel(offset) }}</output>
            <div>
              <IconBtn
                icon="minus"
                :disabled="offset <= -10"
                :label="t('pl.earlier')"
                @click="adjust(offset - 0.5)"
              />
              <PlayerRange
                :min="-10"
                :max="10"
                :step="0.5"
                :value="offset"
                :label="current.label"
                :value-text="offsetLabel(offset)"
                @input="adjust"
              />
              <IconBtn
                icon="plus"
                :disabled="offset >= 10"
                :label="t('pl.later')"
                @click="adjust(offset + 0.5)"
              />
            </div>
            <button type="button" :disabled="!offset" @click="adjust(0)">{{ t('pl.reset') }}</button>
          </div>
          <template v-else>
            <button
              v-for="option in current.entries"
              :key="option.id"
              type="button"
              class="pl-row pl-option"
              :aria-pressed="option.id === current.selected"
              @click="select(option.id)"
            >
              <span>{{ option.label }}</span>
              <Icon v-if="option.id === current.selected" name="check" :size="18" />
            </button>
          </template>
        </div>
      </Transition>
    </div>
  </PlayerPanel>
</template>

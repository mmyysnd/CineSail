<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { fetchSettings } from '@/api/console'
import type { HardwareKind } from '@/api/types'
import Btn from '@/components/base/Btn.vue'
import Confirm from '@/components/base/Confirm.vue'
import Field from '@/components/base/Field.vue'
import Icon from '@/components/base/Icon.vue'
import NumberInput from '@/components/base/NumberInput.vue'
import SelectInput from '@/components/base/SelectInput.vue'
import Switch from '@/components/base/Switch.vue'
import ErrorState from '@/components/media/ErrorState.vue'
import { t } from '@/i18n'
import ConsolePage from './ConsolePage.vue'
import PresetNumber from './PresetNumber.vue'
import { numberRange, useSettingsForm, type SettingKey } from './settings'

type Section = 'transcode'

const sections = {
  transcode: [
    'transcode.hwaccel',
    'transcode.max_video',
    'transcode.cache_limit_gb',
    'transcode.idle_release',
  ],
} as const satisfies Record<Section, readonly SettingKey[]>

const hardwareNames: Record<HardwareKind, string> = {
  vaapi: 'VAAPI',
  nvenc: 'NVENC',
  qsv: 'Quick Sync',
  videotoolbox: 'VideoToolbox',
}
/** 改了硬件加速之后服务器要重新检测一遍：每隔这么久看一次结果，最多看这么多次。 */
const DETECT_POLL_MS = 2000
const DETECT_POLLS = 30
/** 缓存上限的单位，各语言写法相同。 */
const GIGABYTES = 'GB'

const loaded = ref(false)
const loading = ref(false)
const error = shallowRef<unknown>(null)
const controller = new AbortController()
let detectTimer: ReturnType<typeof setTimeout> | undefined

const { saved, draft, info, saving, fieldErrors, applyState, isDirty, revert, save, leaveOpen, leave } =
  useSettingsForm<Section>({
    sections,
    onSaved: () => watchDetection(),
  })

async function load() {
  loading.value = true
  error.value = null
  try {
    applyState(await fetchSettings(controller.signal))
    loaded.value = true
    watchDetection()
  } catch (reason) {
    if (!controller.signal.aborted) error.value = reason
  } finally {
    loading.value = false
  }
}

onMounted(() => void load())
onBeforeUnmount(() => {
  controller.abort()
  clearTimeout(detectTimer)
})

// ── 选项

const hwOptions = computed(() => {
  const hardware = info.value?.hardware
  // "自动选择"后面写出实际选中的是哪一种（检测完成、且确实用上了硬件时）。
  const picked =
    hardware?.ready && hardware.active !== 'software' && saved.value?.['transcode.hwaccel'] === 'auto'
      ? t('c.set.hw.autoPicked', { name: hardwareNames[hardware.active] })
      : t('c.set.hw.auto')
  return [
    { value: 'auto' as const, label: picked },
    { value: 'vaapi' as const, label: hardwareNames.vaapi },
    { value: 'nvenc' as const, label: hardwareNames.nvenc },
    { value: 'qsv' as const, label: hardwareNames.qsv },
    { value: 'videotoolbox' as const, label: hardwareNames.videotoolbox },
    { value: 'none' as const, label: t('c.set.hw.none') },
  ]
})
// "自动"后面写出按这台服务器的硬件算出来的数；另有一项"自定义"可以直接填数字。
const maxVideoPresets = computed(() =>
  [0, 1, 2, 3, 4, 6].map((n) => ({
    value: n,
    label: n ? String(n) : t('c.set.autoN', { n: info.value?.hardware.autoVideoLimit ?? 1 }),
  })),
)

// ── 硬件加速的检测结果

function watchDetection(left = DETECT_POLLS) {
  clearTimeout(detectTimer)
  if (controller.signal.aborted || !info.value || info.value.hardware.ready || left <= 0) return
  detectTimer = setTimeout(async () => {
    try {
      info.value = (await fetchSettings(controller.signal)).info
    } catch {
      // 这一次没取到就等下一次。
    }
    watchDetection(left - 1)
  }, DETECT_POLL_MS)
}

const hardwareNote = computed<{ text: string; warn: boolean }>(() => {
  const hardware = info.value?.hardware
  const chosen = saved.value?.['transcode.hwaccel']
  if (!hardware) return { text: '', warn: false }
  if (!hardware.available) return { text: t('c.set.hw.noFfmpeg'), warn: true }
  if (!hardware.ready) return { text: t('c.set.hw.detecting'), warn: false }
  const found = hardware.detected.map((kind) => hardwareNames[kind]).join(t('c.listSep'))
  if (chosen && chosen !== 'auto' && chosen !== 'none' && !hardware.detected.includes(chosen))
    return { text: t('c.set.hw.unavailable', { name: hardwareNames[chosen] }), warn: true }
  if (!found) return { text: t('c.set.hw.nothing'), warn: false }
  return hardware.active === 'software'
    ? { text: t('c.set.hw.foundSoftware', { found }), warn: false }
    : { text: t('c.set.hw.found', { found, name: hardwareNames[hardware.active] }), warn: false }
})
</script>

<template>
  <ConsolePage :title="t('c.pb.title')" :subtitle="t('c.pb.sub')">
    <ErrorState v-if="error && !loaded" :busy="loading" @retry="load" />

    <div v-else-if="loaded && draft && info" class="board reveal">
      <section class="mod s6" :style="{ '--i': 0 }">
        <header class="mod-h">
          <h2>{{ t('c.set.transcode') }}</h2>
        </header>
        <div class="two">
          <Field v-slot="attrs" :label="t('c.set.hw')">
            <SelectInput v-model="draft['transcode.hwaccel']" v-bind="attrs" :options="hwOptions" />
          </Field>
          <Field v-slot="attrs" :label="t('c.set.maxVideo')" :error="fieldErrors['transcode.max_video']">
            <PresetNumber
              v-model="draft['transcode.max_video']"
              v-bind="{ ...attrs, ...numberRange('transcode.max_video') }"
              :presets="maxVideoPresets"
              :label="t('c.set.maxVideo')"
              @update:model-value="delete fieldErrors['transcode.max_video']"
            />
          </Field>
        </div>
        <p class="mod-hint" :class="{ warn: hardwareNote.warn }" aria-live="polite">
          <Icon :name="hardwareNote.warn ? 'warn' : 'bolt'" :size="15" />{{ hardwareNote.text }}
        </p>
        <div class="two">
          <Field v-slot="attrs" :label="t('c.set.cacheDir')" :hint="t('c.set.deployOnly')">
            <input class="input mono" :aria-describedby="attrs.describedby" :value="info.cacheDir" readonly />
          </Field>
          <Field
            v-slot="attrs"
            :label="t('c.set.cacheLimit')"
            :error="fieldErrors['transcode.cache_limit_gb']"
          >
            <NumberInput
              v-model="draft['transcode.cache_limit_gb']"
              v-bind="{ ...attrs, ...numberRange('transcode.cache_limit_gb') }"
              :unit="GIGABYTES"
              @update:model-value="delete fieldErrors['transcode.cache_limit_gb']"
            />
          </Field>
        </div>
        <div class="set-row">
          <span class="set-ic"><Icon name="bolt" :size="18" /></span>
          <div>
            <b>{{ t('c.set.idle') }}</b><span>{{ t('c.set.idleD') }}</span>
          </div>
          <Switch v-model="draft['transcode.idle_release']" :label="t('c.set.idle')" />
        </div>
        <footer v-if="isDirty('transcode')" class="mod-f">
          <Btn size="sm" :disabled="!!saving" @click="revert('transcode')">{{ t('c.set.revert') }}</Btn>
          <Btn
            size="sm"
            variant="solid"
            :busy="saving === 'transcode'"
            :disabled="!!saving"
            @click="save('transcode')"
          >
            {{ t('act.save') }}
          </Btn>
        </footer>
      </section>
    </div>

    <div v-else class="board" aria-busy="true">
      <div class="mod s6">
        <div class="sk sk-line short" />
        <div class="sk sk-line" />
        <div class="sk sk-line" />
      </div>
    </div>

    <Confirm
      v-model:open="leaveOpen"
      :title="t('c.unsaved.t')"
      :message="t('c.pb.leaveD')"
      :confirm-label="t('c.unsaved.discard')"
      :cancel-label="t('c.unsaved.keep')"
      danger
      @confirm="leave"
    />
  </ConsolePage>
</template>

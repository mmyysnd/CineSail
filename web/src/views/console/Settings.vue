<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, shallowRef } from 'vue'
import { onBeforeRouteLeave, useRouter, type RouteLocationNormalized } from 'vue-router'
import { ApiError, errorText } from '@/api/client'
import {
  checkUpdate,
  createBackup,
  fetchAbout,
  fetchBackups,
  fetchSettings,
  saveSettings,
} from '@/api/console'
import type {
  AboutInfo,
  BackupFile,
  HardwareKind,
  SettingsInfo,
  SettingValues,
  UpdateResult,
} from '@/api/types'
import Btn from '@/components/base/Btn.vue'
import Confirm from '@/components/base/Confirm.vue'
import Drawer from '@/components/base/Drawer.vue'
import Field from '@/components/base/Field.vue'
import Icon from '@/components/base/Icon.vue'
import Logo from '@/components/base/Logo.vue'
import SelectInput from '@/components/base/SelectInput.vue'
import Switch from '@/components/base/Switch.vue'
import Tag from '@/components/base/Tag.vue'
import TextInput from '@/components/base/TextInput.vue'
import { toast } from '@/components/base/toast'
import ErrorState from '@/components/media/ErrorState.vue'
import { t, type MessageKey } from '@/i18n'
import { useSiteStore } from '@/stores/site'
import ConsolePage from './ConsolePage.vue'
import { pastLabel, sizeLabel } from './text'

type Key = keyof SettingValues
type Section = 'site' | 'access' | 'transcode' | 'network' | 'maintenance'

/** 每个模块管哪几项设置。模块各自保存、各自撤销。 */
const sections: Record<Section, readonly Key[]> = {
  site: ['site.name', 'site.language', 'site.theme'],
  access: ['access.guest', 'access.registration', 'access.session_days'],
  transcode: [
    'transcode.hwaccel',
    'transcode.max_video',
    'transcode.cache_limit_gb',
    'transcode.idle_release',
  ],
  network: ['network.proxy_concurrency', 'network.trusted_proxies'],
  maintenance: ['backup.enabled', 'backup.time', 'backup.keep', 'history.retention_days', 'scan.daily_time'],
}
const hardwareNames: Record<HardwareKind, string> = {
  vaapi: 'VAAPI',
  nvenc: 'NVENC',
  qsv: 'Quick Sync',
  videotoolbox: 'VideoToolbox',
}
/** 改了硬件加速之后服务器要重新检测一遍：每隔这么久看一次结果，最多看这么多次。 */
const DETECT_POLL_MS = 2000
const DETECT_POLLS = 30

const site = useSiteStore()
const router = useRouter()

const saved = ref<SettingValues>()
const draft = ref<SettingValues>()
const info = ref<SettingsInfo>()
const about = ref<AboutInfo>()
const backups = ref<BackupFile[]>([])
const loaded = ref(false)
const loading = ref(false)
const error = shallowRef<unknown>(null)
const now = ref(Date.now())
const saving = ref<Section>()
const fieldErrors = reactive<Partial<Record<Key, string>>>({})
/** 受信任的反向代理在输入框里是一行文字，保存时拆成列表。 */
const proxyText = ref('')
const controller = new AbortController()
let detectTimer: ReturnType<typeof setTimeout> | undefined
let clock: ReturnType<typeof setInterval> | undefined

function clone(values: SettingValues): SettingValues {
  return JSON.parse(JSON.stringify(values)) as SettingValues
}

function proxyList(text: string): string[] {
  return text
    .split(/[\s,，;；]+/)
    .map((part) => part.trim())
    .filter(Boolean)
}

async function load() {
  loading.value = true
  error.value = null
  try {
    const [state, aboutInfo, backupList] = await Promise.all([
      fetchSettings(controller.signal),
      fetchAbout(controller.signal),
      fetchBackups(controller.signal),
    ])
    saved.value = state.values
    draft.value = clone(state.values)
    proxyText.value = state.values['network.trusted_proxies'].join(', ')
    info.value = state.info
    about.value = aboutInfo
    backups.value = backupList.items
    now.value = Date.now()
    loaded.value = true
    watchDetection()
  } catch (reason) {
    if (!controller.signal.aborted) error.value = reason
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  clock = setInterval(() => (now.value = Date.now()), 60_000)
  void load()
})
onBeforeUnmount(() => {
  controller.abort()
  clearTimeout(detectTimer)
  clearInterval(clock)
})

// ── 改动、撤销与保存

function current(key: Key): unknown {
  if (key === 'network.trusted_proxies') return proxyList(proxyText.value)
  return draft.value?.[key]
}

function isDirty(section: Section): boolean {
  const base = saved.value
  if (!base) return false
  return sections[section].some((key) => JSON.stringify(current(key)) !== JSON.stringify(base[key]))
}
const anyDirty = computed(() => (Object.keys(sections) as Section[]).some(isDirty))

function clearErrors(section: Section) {
  for (const key of sections[section]) delete fieldErrors[key]
}

function revert(section: Section) {
  const base = saved.value
  const target = draft.value
  if (!base || !target) return
  const copy = clone(base)
  for (const key of sections[section]) Object.assign(target, { [key]: copy[key] })
  if (section === 'network') proxyText.value = base['network.trusted_proxies'].join(', ')
  clearErrors(section)
}

function validate(section: Section): boolean {
  clearErrors(section)
  const values = draft.value
  if (!values) return false
  if (section === 'site') {
    const length = [...values['site.name'].trim()].length
    if (length < 1 || length > 40) fieldErrors['site.name'] = t('c.set.err.siteName')
  }
  if (section === 'maintenance') {
    for (const key of ['backup.time', 'scan.daily_time'] as const)
      if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(values[key])) fieldErrors[key] = t('c.set.err.time')
  }
  return !sections[section].some((key) => fieldErrors[key])
}

async function save(section: Section) {
  const values = draft.value
  if (!values || saving.value) return
  if (!validate(section)) return
  if (section === 'site') values['site.name'] = values['site.name'].trim()
  const patch: Partial<SettingValues> = {}
  for (const key of sections[section]) Object.assign(patch, { [key]: current(key) })
  saving.value = section
  try {
    const state = await saveSettings(patch)
    // 只换掉这个模块的内容：别的模块里还没保存的改动留着。
    const copy = clone(state.values)
    for (const key of sections[section]) Object.assign(values, { [key]: copy[key] })
    saved.value = state.values
    info.value = state.info
    if (section === 'network') proxyText.value = state.values['network.trusted_proxies'].join(', ')
    toast(t('c.set.saved'))
    // 站点名称、默认语言与外观、访客与注册都在前台的启动数据里。
    if (section === 'site' || section === 'access') void site.load(true)
    if (section === 'transcode') watchDetection()
  } catch (reason) {
    if (reason instanceof ApiError && reason.code === 'validation' && Object.keys(reason.fields).length) {
      for (const key of sections[section])
        if (reason.fields[key])
          fieldErrors[key] = t(key === 'network.trusted_proxies' ? 'c.set.err.proxies' : 'c.set.err.value')
    } else toast(errorText(reason), 'warn')
  } finally {
    saving.value = undefined
  }
}

// 还有没保存的改动就离开这一页：先问一句。
const leaveOpen = ref(false)
let leavingTo: RouteLocationNormalized | undefined
let leaveConfirmed = false

onBeforeRouteLeave((to) => {
  if (leaveConfirmed || !anyDirty.value) return true
  leavingTo = to
  leaveOpen.value = true
  return false
})

function leave() {
  leaveOpen.value = false
  leaveConfirmed = true
  if (leavingTo) void router.push(leavingTo.fullPath)
}

// ── 选项

function text(value: number): string {
  return String(value)
}

/** 数字设置的下拉选项。已经存着的值不在常用选项里时也列出来，不悄悄改掉它。 */
function numberOptions(key: Key, values: number[], label: (n: number) => string) {
  const stored = Number(saved.value?.[key] ?? values[0])
  const all = values.includes(stored) ? values : [...values, stored].sort((a, b) => a - b)
  return all.map((value) => ({ value: text(value), label: label(value) }))
}

function numberModel(key: Key) {
  return computed({
    get: () => text(Number(draft.value?.[key] ?? 0)),
    set: (value: string) => {
      if (draft.value) Object.assign(draft.value, { [key]: Number(value) })
    },
  })
}

const languages = [
  { value: 'zh-CN', label: '简体中文' },
  { value: 'en', label: 'English' },
] as const
const themes = computed(() => [
  { value: 'auto' as const, label: t('c.set.theme.auto') },
  { value: 'dark' as const, label: t('c.set.theme.dark') },
  { value: 'light' as const, label: t('c.set.theme.light') },
])
const sessionDays = numberModel('access.session_days')
const sessionOptions = computed(() =>
  numberOptions('access.session_days', [30, 7, 0], (n) =>
    n ? t('c.set.days', { n }) : t('c.set.sessionBrowser'),
  ),
)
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
const maxVideo = numberModel('transcode.max_video')
const maxVideoOptions = computed(() =>
  numberOptions('transcode.max_video', [0, 1, 2, 3, 4, 6], (n) =>
    n ? text(n) : t('c.set.autoN', { n: info.value?.hardware.autoVideoLimit ?? 1 }),
  ),
)
const cacheLimit = numberModel('transcode.cache_limit_gb')
const cacheOptions = computed(() =>
  numberOptions('transcode.cache_limit_gb', [10, 20, 50, 100], (n) => `${n} GB`),
)
const proxyConcurrency = numberModel('network.proxy_concurrency')
const proxyOptions = computed(() => numberOptions('network.proxy_concurrency', [4, 8, 16, 32], text))
const backupKeep = numberModel('backup.keep')
const keepOptions = computed(() => numberOptions('backup.keep', [7, 14, 30], text))
const retention = numberModel('history.retention_days')
const retentionOptions = computed(() =>
  numberOptions('history.retention_days', [0, 365, 180, 90], (n) =>
    n === 0 ? t('c.set.forever') : n === 365 ? t('c.set.year') : t('c.set.days', { n }),
  ),
)

// ── 硬件加速的检测结果

function watchDetection(left = DETECT_POLLS) {
  clearTimeout(detectTimer)
  if (!info.value || info.value.hardware.ready || left <= 0) return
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

const clientNote = computed(() => {
  const client = info.value?.client
  if (!client) return ''
  return [
    client.ip,
    client.proto.toUpperCase(),
    t(client.viaProxy ? 'c.set.client.proxied' : 'c.set.client.direct'),
  ].join('　')
})

// ── 备份

const backingUp = ref(false)
const backupsOpen = ref(false)
const latestBackup = computed(() => backups.value[0])
const backupKinds: Record<BackupFile['kind'], MessageKey> = {
  auto: 'c.set.backup.kind.auto',
  manual: 'c.set.backup.kind.manual',
  'pre-migrate': 'c.set.backup.kind.upgrade',
}

async function backupNow() {
  if (backingUp.value) return
  backingUp.value = true
  try {
    const list = await createBackup()
    backups.value = list.items
    now.value = Date.now()
    toast(t('c.set.backup.done'))
  } catch (reason) {
    toast(errorText(reason), 'warn')
  } finally {
    backingUp.value = false
  }
}

// ── 关于与检查更新

const checking = ref(false)
const update = computed<UpdateResult | null>(() => about.value?.update ?? null)
const updateTitle = computed(() => {
  const result = update.value
  if (!result) return t('c.set.update.never')
  if (result.hasUpdate) return t('c.set.update.available', { version: result.latest })
  return result.latest ? t('c.set.update.latest') : t('c.set.update.none')
})

/**
 * 有新版本时列出的升级命令：两种安装方式各一条（docs/09-deployment.md 3.5 与 4.1）。
 * 命令本身不翻译；程序只是把它们写出来，不会代为执行。
 */
const upgradeWays: readonly { label: MessageKey; command: string }[] = [
  { label: 'c.set.update.docker', command: 'docker compose pull && docker compose up -d' },
  {
    label: 'c.set.update.script',
    command:
      'curl -fsSL https://raw.githubusercontent.com/mmyysnd/CineSail/main/deploy/install.sh | sudo bash -s -- --update',
  },
]

/** 只在点击时请求一次；服务器由此访问 GitHub，平时没有任何对外请求。 */
async function check() {
  if (checking.value || !about.value) return
  checking.value = true
  try {
    const result = await checkUpdate()
    about.value = { ...about.value, update: result }
    now.value = Date.now()
    toast(
      result.hasUpdate
        ? t('c.set.update.available', { version: result.latest })
        : result.latest
          ? t('c.set.update.latest')
          : t('c.set.update.none'),
    )
  } catch (reason) {
    toast(errorText(reason), 'warn')
  } finally {
    checking.value = false
  }
}
</script>

<template>
  <ConsolePage :title="t('c.set.title')" :subtitle="t('c.set.sub')">
    <ErrorState v-if="error && !loaded" :busy="loading" @retry="load" />

    <div v-else-if="loaded && draft && info && about" class="board reveal">
      <section class="mod s6" :style="{ '--i': 0 }">
        <header class="mod-h">
          <h2>{{ t('c.set.site') }}</h2>
        </header>
        <Field v-slot="attrs" :label="t('c.set.siteName')" :error="fieldErrors['site.name']">
          <TextInput
            v-model="draft['site.name']"
            v-bind="attrs"
            maxlength="40"
            autocomplete="off"
            @input="delete fieldErrors['site.name']"
          />
        </Field>
        <div class="two">
          <Field v-slot="attrs" :label="t('c.set.language')" :hint="t('c.set.languageHint')">
            <SelectInput v-model="draft['site.language']" v-bind="attrs" :options="languages" />
          </Field>
          <Field v-slot="attrs" :label="t('c.set.theme')">
            <SelectInput v-model="draft['site.theme']" v-bind="attrs" :options="themes" />
          </Field>
        </div>
        <footer v-if="isDirty('site')" class="mod-f">
          <Btn size="sm" :disabled="!!saving" @click="revert('site')">{{ t('c.set.revert') }}</Btn>
          <Btn size="sm" variant="solid" :busy="saving === 'site'" :disabled="!!saving" @click="save('site')">
            {{ t('act.save') }}
          </Btn>
        </footer>
      </section>

      <section class="mod s6" :style="{ '--i': 1 }">
        <header class="mod-h">
          <h2>{{ t('c.set.access') }}</h2>
        </header>
        <div class="set-row">
          <span class="set-ic"><Icon name="eye" :size="18" /></span>
          <div>
            <b>{{ t('c.guest.title') }}</b><span>{{ t('c.set.guestD') }}</span>
          </div>
          <Switch v-model="draft['access.guest']" :label="t('c.guest.title')" />
        </div>
        <div class="set-row">
          <span class="set-ic"><Icon name="users" :size="18" /></span>
          <div>
            <b>{{ t('c.set.registration') }}</b><span>{{ t('c.set.registrationD') }}</span>
          </div>
          <Switch v-model="draft['access.registration']" :label="t('c.set.registration')" />
        </div>
        <Field v-slot="attrs" :label="t('c.set.session')" :hint="t('c.set.sessionHint')">
          <SelectInput v-model="sessionDays" v-bind="attrs" :options="sessionOptions" />
        </Field>
        <footer v-if="isDirty('access')" class="mod-f">
          <Btn size="sm" :disabled="!!saving" @click="revert('access')">{{ t('c.set.revert') }}</Btn>
          <Btn
            size="sm"
            variant="solid"
            :busy="saving === 'access'"
            :disabled="!!saving"
            @click="save('access')"
          >
            {{ t('act.save') }}
          </Btn>
        </footer>
      </section>

      <section class="mod s6" :style="{ '--i': 2 }">
        <header class="mod-h">
          <h2>{{ t('c.set.transcode') }}</h2>
        </header>
        <div class="two">
          <Field v-slot="attrs" :label="t('c.set.hw')">
            <SelectInput v-model="draft['transcode.hwaccel']" v-bind="attrs" :options="hwOptions" />
          </Field>
          <Field v-slot="attrs" :label="t('c.set.maxVideo')">
            <SelectInput v-model="maxVideo" v-bind="attrs" :options="maxVideoOptions" />
          </Field>
        </div>
        <p class="mod-hint" :class="{ warn: hardwareNote.warn }" aria-live="polite">
          <Icon :name="hardwareNote.warn ? 'warn' : 'bolt'" :size="15" />{{ hardwareNote.text }}
        </p>
        <div class="two">
          <Field v-slot="attrs" :label="t('c.set.cacheDir')" :hint="t('c.set.deployOnly')">
            <input class="input mono" v-bind="attrs" :value="info.cacheDir" readonly />
          </Field>
          <Field v-slot="attrs" :label="t('c.set.cacheLimit')">
            <SelectInput v-model="cacheLimit" v-bind="attrs" :options="cacheOptions" />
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

      <section class="mod s6" :style="{ '--i': 3 }">
        <header class="mod-h">
          <h2>{{ t('c.set.network') }}</h2>
        </header>
        <div class="two">
          <Field v-slot="attrs" :label="t('c.set.port')" :hint="t('c.set.deployOnly')">
            <input class="input mono" v-bind="attrs" :value="info.port" readonly />
          </Field>
          <Field v-slot="attrs" :label="t('c.set.proxyConcurrency')">
            <SelectInput v-model="proxyConcurrency" v-bind="attrs" :options="proxyOptions" />
          </Field>
        </div>
        <Field
          v-slot="attrs"
          :label="t('c.set.proxies')"
          :hint="t('c.set.proxiesHint')"
          :error="fieldErrors['network.trusted_proxies']"
        >
          <input
            v-model="proxyText"
            class="input mono"
            v-bind="attrs"
            :aria-invalid="fieldErrors['network.trusted_proxies'] ? true : undefined"
            autocomplete="off"
            autocapitalize="none"
            spellcheck="false"
            maxlength="2000"
            @input="delete fieldErrors['network.trusted_proxies']"
          />
        </Field>
        <div class="set-row">
          <span class="set-ic"><Icon name="globe" :size="18" /></span>
          <div>
            <b>{{ t('c.set.client') }}</b><span>{{ clientNote }}</span>
          </div>
        </div>
        <footer v-if="isDirty('network')" class="mod-f">
          <Btn size="sm" :disabled="!!saving" @click="revert('network')">{{ t('c.set.revert') }}</Btn>
          <Btn
            size="sm"
            variant="solid"
            :busy="saving === 'network'"
            :disabled="!!saving"
            @click="save('network')"
          >
            {{ t('act.save') }}
          </Btn>
        </footer>
      </section>

      <section class="mod s6" :style="{ '--i': 4 }">
        <header class="mod-h">
          <h2>{{ t('c.set.maintenance') }}</h2>
        </header>
        <div class="set-row">
          <span class="set-ic"><Icon name="database" :size="18" /></span>
          <div>
            <b>{{ t('c.set.backup.daily') }}</b>
            <span>{{ t('c.set.backup.dailyD', { dir: info.backupDir }) }}</span>
          </div>
          <Switch v-model="draft['backup.enabled']" :label="t('c.set.backup.daily')" />
        </div>
        <div class="two">
          <Field v-slot="attrs" :label="t('c.set.backup.time')" :error="fieldErrors['backup.time']">
            <input
              v-model="draft['backup.time']"
              class="input"
              type="time"
              v-bind="attrs"
              :aria-invalid="fieldErrors['backup.time'] ? true : undefined"
              :disabled="!draft['backup.enabled']"
              @input="delete fieldErrors['backup.time']"
            />
          </Field>
          <Field v-slot="attrs" :label="t('c.set.backup.keep')">
            <SelectInput v-model="backupKeep" v-bind="attrs" :options="keepOptions" />
          </Field>
        </div>
        <div class="two">
          <Field v-slot="attrs" :label="t('c.set.retention')">
            <SelectInput v-model="retention" v-bind="attrs" :options="retentionOptions" />
          </Field>
          <Field v-slot="attrs" :label="t('c.set.scanTime')" :error="fieldErrors['scan.daily_time']">
            <input
              v-model="draft['scan.daily_time']"
              class="input"
              type="time"
              v-bind="attrs"
              :aria-invalid="fieldErrors['scan.daily_time'] ? true : undefined"
              @input="delete fieldErrors['scan.daily_time']"
            />
          </Field>
        </div>
        <div class="set-row">
          <div>
            <b>{{ t('c.set.backup.now') }}</b>
            <span v-if="latestBackup">{{
              t('c.set.backup.last', {
                time: pastLabel(latestBackup.createdAt, now),
                size: sizeLabel(latestBackup.sizeBytes),
              })
            }}</span>
            <span v-else>{{ t('c.set.backup.never') }}</span>
          </div>
          <Btn v-if="backups.length" size="sm" variant="ghost" @click="backupsOpen = true">
            {{ t('c.set.backup.all') }}
          </Btn>
          <Btn size="sm" :busy="backingUp" @click="backupNow">{{ t('c.set.backup.start') }}</Btn>
        </div>
        <footer v-if="isDirty('maintenance')" class="mod-f">
          <Btn size="sm" :disabled="!!saving" @click="revert('maintenance')">{{ t('c.set.revert') }}</Btn>
          <Btn
            size="sm"
            variant="solid"
            :busy="saving === 'maintenance'"
            :disabled="!!saving"
            @click="save('maintenance')"
          >
            {{ t('act.save') }}
          </Btn>
        </footer>
      </section>

      <section class="mod s6" :style="{ '--i': 5 }">
        <header class="mod-h">
          <h2>{{ t('c.set.about') }}</h2>
        </header>
        <div class="about">
          <Logo :size="30" />
          <dl class="kv">
            <dt>{{ t('c.set.version') }}</dt>
            <dd>{{ about.version }}</dd>
            <dt>{{ t('c.set.pluginApi') }}</dt>
            <dd>{{ about.pluginApi }}</dd>
            <dt>{{ t('c.set.ffmpeg') }}</dt>
            <dd>
              <template v-if="about.ffmpeg.found">
                <Tag v-if="about.ffmpeg.outdated" tone="warn">{{ t('c.set.ffmpegOld') }}</Tag>
                {{ about.ffmpeg.version || t('c.set.ffmpegUnknown') }}
              </template>
              <Tag v-else tone="warn">{{ t('c.srv.noFfmpeg') }}</Tag>
            </dd>
            <dt>{{ t('c.set.platform') }}</dt>
            <dd>{{ about.platform }}</dd>
            <dt>{{ t('c.set.dataDir') }}</dt>
            <dd>
              <code>{{ about.dataDir }}</code>
            </dd>
          </dl>
        </div>
        <div class="set-row">
          <div>
            <b>{{ updateTitle }}</b>
            <span v-if="update">{{
              t('c.set.update.checked', { time: pastLabel(update.checkedAt, now) })
            }}</span>
            <span v-else>{{ t('c.set.update.neverD') }}</span>
          </div>
          <Btn size="sm" :busy="checking" @click="check">{{ t('c.set.update.check') }}</Btn>
        </div>
        <!-- 有新版本：怎么升级。命令占满模块的宽度，不和按钮挤在一行里。 -->
        <div v-if="update?.hasUpdate" class="upgrade">
          <p>{{ t('c.set.update.how') }}</p>
          <dl>
            <div v-for="way in upgradeWays" :key="way.label">
              <dt>{{ t(way.label) }}</dt>
              <dd>
                <code>{{ way.command }}</code>
              </dd>
            </div>
          </dl>
          <a v-if="update.url" class="set-link" :href="update.url" target="_blank" rel="noopener noreferrer">
            {{ t('c.set.update.notes') }}<Icon name="chevR" :size="15" />
          </a>
        </div>
      </section>
    </div>

    <div v-else class="board" aria-busy="true">
      <div v-for="n in 6" :key="n" class="mod s6">
        <div class="sk sk-line short" />
        <div class="sk sk-line" />
        <div class="sk sk-line" />
      </div>
    </div>

    <Drawer
      v-model:open="backupsOpen"
      :title="t('c.set.backup.listT')"
      :subtitle="info ? info.backupDir : undefined"
    >
      <section class="dr-g">
        <div v-for="file in backups" :key="file.name" class="set-row">
          <span class="set-ic"><Icon name="database" :size="18" /></span>
          <div>
            <b>{{ pastLabel(file.createdAt, now) }}</b>
            <span class="mono">{{ file.name }}</span>
          </div>
          <span class="backup-meta">
            <Tag>{{ t(backupKinds[file.kind]) }}</Tag>
            <span>{{ sizeLabel(file.sizeBytes) }}</span>
          </span>
        </div>
      </section>
      <p class="dr-note">{{ t('c.set.backup.restore') }}</p>
    </Drawer>
    <Confirm
      v-model:open="leaveOpen"
      :title="t('c.unsaved.t')"
      :message="t('c.set.leaveD')"
      :confirm-label="t('c.unsaved.discard')"
      :cancel-label="t('c.unsaved.keep')"
      danger
      @confirm="leave"
    />
  </ConsolePage>
</template>

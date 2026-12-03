<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { errorText } from '@/api/client'
import { checkUpdate, createBackup, fetchAbout, fetchBackups, fetchSettings } from '@/api/console'
import type { AboutInfo, BackupFile, UpdateResult } from '@/api/types'
import Btn from '@/components/base/Btn.vue'
import Confirm from '@/components/base/Confirm.vue'
import Drawer from '@/components/base/Drawer.vue'
import Field from '@/components/base/Field.vue'
import Icon from '@/components/base/Icon.vue'
import Logo from '@/components/base/Logo.vue'
import NumberInput from '@/components/base/NumberInput.vue'
import SelectInput from '@/components/base/SelectInput.vue'
import Switch from '@/components/base/Switch.vue'
import Tag from '@/components/base/Tag.vue'
import TextInput from '@/components/base/TextInput.vue'
import { toast } from '@/components/base/toast'
import ErrorState from '@/components/media/ErrorState.vue'
import { t, type MessageKey } from '@/i18n'
import { useSiteStore } from '@/stores/site'
import ConsolePage from './ConsolePage.vue'
import PresetNumber from './PresetNumber.vue'
import { numberRange, useSettingsForm, type SettingKey } from './settings'
import { pastLabel, sizeLabel } from './text'

type Section = 'site' | 'access' | 'network' | 'maintenance'

/** 每个模块管哪几项设置。模块各自保存、各自撤销。 */
const sections = {
  site: ['site.name', 'site.language', 'site.theme'],
  access: ['access.guest', 'access.registration', 'access.session_days'],
  network: ['network.proxy_concurrency', 'network.trusted_proxies'],
  maintenance: ['backup.enabled', 'backup.time', 'backup.keep', 'history.retention_days', 'scan.daily_time'],
} as const satisfies Record<Section, readonly SettingKey[]>

const site = useSiteStore()

const about = ref<AboutInfo>()
const backups = ref<BackupFile[]>([])
const loaded = ref(false)
const loading = ref(false)
const error = shallowRef<unknown>(null)
const now = ref(Date.now())
/** 受信任的反向代理在输入框里是一行文字，保存时拆成列表。 */
const proxyText = ref('')
const controller = new AbortController()
let clock: ReturnType<typeof setInterval> | undefined

function proxyList(text: string): string[] {
  return text
    .split(/[\s,，;；]+/)
    .map((part) => part.trim())
    .filter(Boolean)
}

const { draft, info, saving, fieldErrors, applyState, isDirty, revert, save, leaveOpen, leave } =
  useSettingsForm<Section>({
    sections,
    current: (key, values) => (key === 'network.trusted_proxies' ? proxyList(proxyText.value) : values[key]),
    validate: (section, values, errors) => {
      if (section === 'site') {
        const length = [...values['site.name'].trim()].length
        if (length < 1 || length > 40) errors['site.name'] = t('c.set.err.siteName')
      }
      if (section === 'maintenance') {
        for (const key of ['backup.time', 'scan.daily_time'] as const)
          if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(values[key])) errors[key] = t('c.set.err.time')
      }
    },
    prepare: (section, values) => {
      if (section === 'site') values['site.name'] = values['site.name'].trim()
    },
    onRevert: (section, base) => {
      if (section === 'network') proxyText.value = base['network.trusted_proxies'].join(', ')
    },
    onSaved: (section, state) => {
      if (section === 'network') proxyText.value = state.values['network.trusted_proxies'].join(', ')
      // 站点名称、默认语言与外观、访客与注册都在前台的启动数据里。
      if (section === 'site' || section === 'access') void site.load(true)
    },
    errorKey: (key) => (key === 'network.trusted_proxies' ? 'c.set.err.proxies' : 'c.set.err.value'),
  })

async function load() {
  loading.value = true
  error.value = null
  try {
    const [state, aboutInfo, backupList] = await Promise.all([
      fetchSettings(controller.signal),
      fetchAbout(controller.signal),
      fetchBackups(controller.signal),
    ])
    applyState(state)
    proxyText.value = state.values['network.trusted_proxies'].join(', ')
    about.value = aboutInfo
    backups.value = backupList.items
    now.value = Date.now()
    loaded.value = true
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
  clearInterval(clock)
})

// ── 选项

const languages = [
  { value: 'zh-CN', label: '简体中文' },
  { value: 'en', label: 'English' },
] as const
const themes = computed(() => [
  { value: 'auto' as const, label: t('c.set.theme.auto') },
  { value: 'dark' as const, label: t('c.set.theme.dark') },
  { value: 'light' as const, label: t('c.set.theme.light') },
])
// 带特殊项的数值设置：下拉里是这几项常用值，另有一项"自定义"可以直接填数字。
const sessionPresets = computed(() =>
  [30, 7, 0].map((n) => ({ value: n, label: n ? t('c.set.days', { n }) : t('c.set.sessionBrowser') })),
)
const retentionPresets = computed(() =>
  [0, 365, 180, 90].map((n) => ({
    value: n,
    label: n === 0 ? t('c.set.forever') : n === 365 ? t('c.set.year') : t('c.set.days', { n }),
  })),
)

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
 * 有新版本时列出的升级命令：两种安装方式各一条。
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
        <Field
          v-slot="attrs"
          :label="t('c.set.session')"
          :hint="t('c.set.sessionHint')"
          :error="fieldErrors['access.session_days']"
        >
          <PresetNumber
            v-model="draft['access.session_days']"
            v-bind="{ ...attrs, ...numberRange('access.session_days') }"
            :presets="sessionPresets"
            :label="t('c.set.session')"
            :unit="t('c.num.days')"
            @update:model-value="delete fieldErrors['access.session_days']"
          />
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
          <h2>{{ t('c.set.network') }}</h2>
        </header>
        <div class="two">
          <Field v-slot="attrs" :label="t('c.set.port')" :hint="t('c.set.deployOnly')">
            <input class="input mono" v-bind="attrs" :value="info.port" readonly />
          </Field>
          <Field
            v-slot="attrs"
            :label="t('c.set.proxyConcurrency')"
            :error="fieldErrors['network.proxy_concurrency']"
          >
            <NumberInput
              v-model="draft['network.proxy_concurrency']"
              v-bind="{ ...attrs, ...numberRange('network.proxy_concurrency') }"
              @update:model-value="delete fieldErrors['network.proxy_concurrency']"
            />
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

      <section class="mod s6" :style="{ '--i': 3 }">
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
          <Field v-slot="attrs" :label="t('c.set.backup.keep')" :error="fieldErrors['backup.keep']">
            <NumberInput
              v-model="draft['backup.keep']"
              v-bind="{ ...attrs, ...numberRange('backup.keep') }"
              @update:model-value="delete fieldErrors['backup.keep']"
            />
          </Field>
        </div>
        <div class="two">
          <Field v-slot="attrs" :label="t('c.set.retention')" :error="fieldErrors['history.retention_days']">
            <PresetNumber
              v-model="draft['history.retention_days']"
              v-bind="{ ...attrs, ...numberRange('history.retention_days') }"
              :presets="retentionPresets"
              :label="t('c.set.retention')"
              :unit="t('c.num.days')"
              @update:model-value="delete fieldErrors['history.retention_days']"
            />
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

      <section class="mod s6" :style="{ '--i': 4 }">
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
      <div v-for="n in 5" :key="n" class="mod s6">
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

<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { ApiError, errorText } from '@/api/client'
import { checkFolder, createLibrary, removeLibrary, scanLibrary, updateLibrary } from '@/api/console'
import type { Kind, Library, LibraryInput, ScraperPlugin } from '@/api/types'
import FolderBrowser from '@/components/auth/FolderBrowser.vue'
import Banner from '@/components/base/Banner.vue'
import Btn from '@/components/base/Btn.vue'
import Confirm from '@/components/base/Confirm.vue'
import Drawer from '@/components/base/Drawer.vue'
import Field from '@/components/base/Field.vue'
import Icon from '@/components/base/Icon.vue'
import IconBtn from '@/components/base/IconBtn.vue'
import Switch from '@/components/base/Switch.vue'
import TextInput from '@/components/base/TextInput.vue'
import { toast } from '@/components/base/toast'
import { t, tn, type MessageKey } from '@/i18n'
import ScraperList from './ScraperList.vue'
import { canRefill, chosenScrapers, sameScrapers, scrapersToSave } from './scrapers'
import { kindIcons, pastLabel, scanBusy, scanPercent, scanText, tookLabel } from './text'

/** 提醒最多列出多少条；再多的只说还有几条。 */
const WARNINGS_SHOWN = 50
const kinds: Kind[] = ['movie', 'series', 'video']
const knownWarnings = new Set([
  'depth_limit',
  'episode_unnumbered',
  'episode_unrecognized',
  'file_changing',
  'file_unreadable',
  'folder_unavailable',
  'folder_unreadable',
  'generated_directory',
  'invalid_kind',
  'local_target_unavailable',
  'nfo_invalid',
  'probe_failed',
  'sidecar_too_large',
  'strm_invalid',
  'symlink_loop',
  'thumbnail_failed',
  'unsupported_disc',
  'unsupported_format',
])

const props = defineProps<{
  /** 正在编辑的分类；新建时不传。扫描状态随页面的刷新实时更新。 */
  library?: Library
  /** 每天定时扫描的时间（HH:MM）。 */
  dailyScanTime: string
  /** 页面当前的时刻，用来写"几分钟前"。 */
  now: number
  /** 分类可以选用的刮削插件：已启用，提供文件识别、元数据或海报，按「插件」页的顺序。 */
  scraperPlugins: ScraperPlugin[]
}>()
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{
  saved: [library: Library, created: boolean]
  removed: [id: number]
  /** 手动触发了扫描：页面应当立刻刷新一次状态。 */
  scan: []
}>()

interface Form {
  name: string
  kind: Kind
  folders: string[]
  watch: boolean
  dailyScan: boolean
  localMeta: boolean
  /** 选用的刮削插件，按优先顺序。普通视频分类不使用。 */
  scrapers: string[]
}

const form = reactive<Form>({
  name: '',
  kind: 'movie',
  folders: [],
  watch: true,
  dailyScan: true,
  localMeta: true,
  scrapers: [],
})
/** 打开时的内容：用来判断有没有改动。 */
let initial = ''
const editing = ref<Library>()
/** 打开时可以选用的刮削插件，以及当时的选择：编辑过程中页面的定时刷新不会改写它们。 */
const offered = ref<ScraperPlugin[]>([])
const initialScrapers = ref<string[]>([])
/** 每打开一次换一个值：刮削插件的列表从这一次的选择重新排起。 */
const session = ref(0)
const pending = ref('')
const errors = reactive({ name: '', folders: '' })
const failure = ref('')
const busy = ref(false)
const checking = ref(false)
const browsing = ref(false)
const discardOpen = ref(false)
const removeOpen = ref(false)
const removing = ref(false)
const starting = ref(false)
const rescanOpen = ref(false)
const body = ref<HTMLElement | null>(null)

function snapshot(): string {
  return JSON.stringify([
    form.name.trim(),
    form.kind,
    form.folders,
    form.watch,
    form.dailyScan,
    form.localMeta,
    form.scrapers,
  ])
}
const dirty = computed(() => snapshot() !== initial || pending.value.trim() !== '')
/** 刮削插件的选择或顺序动过、还没保存。 */
const scrapersDirty = computed(
  () => form.kind !== 'video' && !sameScrapers(form.scrapers, initialScrapers.value),
)
/** 从没单独设置过、这一次也没动：这个分类跟着全部刮削插件走。 */
const scrapersUnset = computed(() => !editing.value?.scrapers && !scrapersDirty.value)

// 每次打开都从分类当前的设置开始；编辑过程中页面的定时刷新不会改写表单。
watch(open, (now) => {
  if (!now) return
  const source = props.library
  editing.value = source
  form.name = source?.name ?? ''
  form.kind = source?.kind ?? 'movie'
  form.folders = [...(source?.folders ?? [])]
  form.watch = source?.watch ?? true
  form.dailyScan = source?.dailyScan ?? true
  form.localMeta = source?.localMeta ?? true
  offered.value = props.scraperPlugins
  form.scrapers = chosenScrapers(source?.scrapers, offered.value)
  initialScrapers.value = [...form.scrapers]
  session.value += 1
  pending.value = ''
  errors.name = ''
  errors.folders = ''
  failure.value = ''
  initial = snapshot()
  void nextTick(() => body.value?.parentElement?.scrollTo({ top: 0 }))
})

/** 抽屉里显示的扫描情况取自页面最新的数据。 */
const current = computed(() =>
  editing.value && props.library?.id === editing.value.id ? props.library : undefined,
)
const percent = computed(() => (current.value ? scanPercent(current.value) : undefined))
const warnings = computed(() => current.value?.lastScan?.warnings ?? [])
/** 电影与剧集分类才使用刮削插件。 */
const scrapes = computed(() => !!current.value && current.value.kind !== 'video')
/** 按已经保存的选择，重新读取之后有没有插件能把资料刮回来。 */
const refillable = computed(() => canRefill(current.value?.scrapers, props.scraperPlugins))

function warningText(code: string): string {
  return t((knownWarnings.has(code) ? `c.lib.warn.${code}` : 'c.lib.warn.other') as MessageKey)
}

// ── 关闭

function requestClose(next: boolean) {
  if (next) {
    open.value = true
    return
  }
  if (busy.value || removing.value) return
  if (dirty.value) discardOpen.value = true
  else open.value = false
}

function discard() {
  discardOpen.value = false
  open.value = false
}

// ── 文件夹

function isAbsolute(path: string): boolean {
  return path.startsWith('/') || /^[A-Za-z]:[\\/]/.test(path) || path.startsWith('\\\\')
}

/** 比较两个路径时不计较末尾的分隔符。 */
function same(a: string, b: string): boolean {
  const trim = (path: string) => (path.length > 1 ? path.replace(/[\\/]+$/, '') : path)
  return trim(a) === trim(b)
}

/** 把一个文件夹加进列表：先请服务器看一眼它是否存在、能否读取。 */
async function addFolder(raw: string): Promise<boolean> {
  const path = raw.trim()
  if (!path || checking.value) return false
  if (!isAbsolute(path)) {
    errors.folders = t('c.lib.err.invalid')
    return false
  }
  if (form.folders.some((folder) => same(folder, path))) {
    errors.folders = t('c.lib.err.duplicate')
    return false
  }
  checking.value = true
  errors.folders = ''
  try {
    const checked = await checkFolder(path)
    if (!checked.exists || !checked.isDir || !checked.readable) {
      errors.folders = t('fields.path')
      return false
    }
    form.folders.push(path)
    if (same(pending.value.trim(), path)) pending.value = ''
    return true
  } catch (reason) {
    errors.folders =
      reason instanceof ApiError && reason.code === 'validation' ? t('c.lib.err.invalid') : errorText(reason)
    return false
  } finally {
    checking.value = false
  }
}

function removeFolder(index: number) {
  form.folders.splice(index, 1)
  errors.folders = ''
}

// ── 保存

function folderError(code: string): string {
  if (code === 'unreadable') return t('fields.path')
  if (code === 'overlaps_data') return t('fields.overlapsData')
  if (code === 'overlap') return t('c.lib.err.overlap')
  return t('c.lib.err.invalid')
}

async function focusInvalid() {
  await nextTick()
  body.value?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
}

async function save() {
  if (busy.value) return
  failure.value = ''
  const length = [...form.name.trim()].length
  errors.name = length >= 1 && length <= 80 ? '' : t('fields.libraryName')
  // 输入框里还有没点"添加"的路径：当作要添加的文件夹。
  if (pending.value.trim() && !(await addFolder(pending.value))) {
    void focusInvalid()
    return
  }
  if (!form.folders.length) errors.folders = t('c.lib.err.none')
  if (errors.name || errors.folders) {
    void focusInvalid()
    return
  }
  busy.value = true
  try {
    const target = editing.value
    const input: LibraryInput = {
      name: form.name.trim(),
      folders: [...form.folders],
      watch: form.watch,
      dailyScan: form.dailyScan,
      localMeta: form.localMeta,
    }
    // 刮削插件只在动过之后才提交：没动过的分类继续使用全部刮削插件，以后新启用的也自动用于它。
    if (scrapersDirty.value) input.scrapers = scrapersToSave(form.scrapers, target?.scrapers, offered.value)
    const saved = target
      ? await updateLibrary(target.id, input)
      : await createLibrary({ ...input, kind: form.kind })
    toast(target ? t('c.lib.saved') : t('c.lib.created', { name: saved.name }))
    emit('saved', saved, !target)
    open.value = false
  } catch (reason) {
    if (reason instanceof ApiError && (reason.fields.name || reason.fields.folders)) {
      if (reason.fields.name) errors.name = t('fields.libraryName')
      if (reason.fields.folders) errors.folders = folderError(reason.fields.folders)
      void focusInvalid()
    } else failure.value = errorText(reason)
  } finally {
    busy.value = false
  }
}

// ── 手动扫描

async function scan(full: boolean) {
  const target = editing.value
  if (!target || starting.value) return
  starting.value = true
  try {
    await scanLibrary(target.id, full)
    toast(t('c.scan.started', { name: target.name }))
    emit('scan')
  } catch (reason) {
    toast(errorText(reason), 'warn')
  } finally {
    starting.value = false
  }
}

/**
 * 重新读取全部信息会清掉插件此前刮削的资料：电影与剧集分类先确认。
 * 普通视频分类不使用刮削插件，没有会丢的东西，直接开始。
 */
function requestRescan() {
  if (scrapes.value) rescanOpen.value = true
  else void scan(true)
}

function rescan() {
  rescanOpen.value = false
  void scan(true)
}

// ── 移除

async function remove() {
  const target = editing.value
  if (!target || removing.value) return
  removing.value = true
  try {
    await removeLibrary(target.id)
    toast(t('c.lib.removed'))
    removeOpen.value = false
    emit('removed', target.id)
    open.value = false
  } catch (reason) {
    removeOpen.value = false
    failure.value = errorText(reason)
  } finally {
    removing.value = false
  }
}
</script>

<template>
  <Drawer
    :open="open"
    :title="editing ? editing.name : t('c.lib.new')"
    :subtitle="editing ? t('c.lib.edit') : t('c.lib.newSub')"
    @update:open="requestClose"
  >
    <div ref="body" class="dr-body">
      <Banner v-if="failure" tone="bad">{{ failure }}</Banner>

      <section class="dr-g">
        <Field v-slot="attrs" :label="t('c.lib.name')" :error="errors.name">
          <TextInput
            v-model="form.name"
            v-bind="attrs"
            :placeholder="t('c.lib.namePh')"
            maxlength="80"
            :disabled="busy"
            :data-autofocus="editing ? undefined : true"
            @input="errors.name = ''"
          />
        </Field>
        <div class="field" role="group" :aria-label="t('c.lib.kind')">
          <span>{{ t('c.lib.kind') }}</span>
          <div class="kinds">
            <button
              v-for="kind in kinds"
              :key="kind"
              type="button"
              class="kind"
              :class="{ on: form.kind === kind }"
              :aria-pressed="form.kind === kind"
              :disabled="!!editing || busy"
              @click="form.kind = kind"
            >
              <Icon :name="kindIcons[kind]" :size="22" />
              <b>{{ t(`c.lib.kind.${kind}`) }}</b>
              <span>{{ t(`c.lib.kindD.${kind}`) }}</span>
            </button>
          </div>
          <em v-if="editing">{{ t('c.lib.kindLocked') }}</em>
        </div>
      </section>

      <section class="dr-g">
        <h3>{{ t('c.lib.foldersT') }}</h3>
        <div v-if="form.folders.length" class="folders">
          <div v-for="(folder, index) in form.folders" :key="folder" class="folder">
            <span class="set-ic"><Icon name="folder" :size="18" /></span>
            <code>{{ folder }}</code>
            <IconBtn
              icon="x"
              :icon-size="16"
              :label="t('c.lib.removeFolder', { path: folder })"
              :disabled="busy"
              @click="removeFolder(index)"
            />
          </div>
        </div>
        <div class="addrow" :class="{ first: !form.folders.length }">
          <input
            v-model="pending"
            class="input mono"
            :placeholder="t('c.lib.folderPh')"
            autocomplete="off"
            maxlength="4096"
            spellcheck="false"
            autocapitalize="none"
            :aria-label="t('c.lib.folderPath')"
            :aria-invalid="errors.folders ? true : undefined"
            :disabled="busy"
            @input="errors.folders = ''"
            @keydown.enter.prevent="addFolder(pending)"
          />
          <Btn :disabled="busy" @click="browsing = true">{{ t('c.lib.browse') }}</Btn>
          <Btn :busy="checking" :disabled="busy || !pending.trim()" @click="addFolder(pending)">
            {{ t('c.lib.addFolder') }}
          </Btn>
        </div>
        <p v-if="errors.folders" class="hint err" role="alert">{{ errors.folders }}</p>
        <p v-else class="hint">{{ t('c.lib.folderHint') }}</p>
      </section>

      <section class="dr-g">
        <h3>{{ t('c.lib.scanT') }}</h3>
        <div class="set-row">
          <span class="set-ic"><Icon name="eye" :size="18" /></span>
          <div>
            <b>{{ t('c.lib.watch') }}</b><span>{{ t('c.lib.watchD') }}</span>
          </div>
          <Switch v-model="form.watch" :label="t('c.lib.watch')" :disabled="busy" />
        </div>
        <div class="set-row">
          <span class="set-ic"><Icon name="clock" :size="18" /></span>
          <div>
            <b>{{ t('c.lib.daily') }}</b><span>{{ t('c.lib.dailyD', { time: dailyScanTime }) }}</span>
          </div>
          <Switch v-model="form.dailyScan" :label="t('c.lib.daily')" :disabled="busy" />
        </div>
        <div class="set-row">
          <span class="set-ic"><Icon name="film" :size="18" /></span>
          <div>
            <b>{{ t('c.lib.localMeta') }}</b><span>{{ t('c.lib.localMetaD') }}</span>
          </div>
          <Switch v-model="form.localMeta" :label="t('c.lib.localMeta')" :disabled="busy" />
        </div>
      </section>

      <section v-if="form.kind !== 'video'" class="dr-g">
        <h3>{{ t('c.lib.scrapersT') }}</h3>
        <template v-if="offered.length">
          <ScraperList :key="session" v-model="form.scrapers" :plugins="offered" :disabled="busy" />
          <p class="hint">{{ t(offered.length > 1 ? 'c.lib.scrapersHint' : 'c.lib.scrapersHintOne') }}</p>
          <p class="hint">{{ t(scrapersUnset ? 'c.lib.scrapersDefault' : 'c.lib.scrapersCustom') }}</p>
          <p v-if="editing && scrapersDirty" class="hint">{{ t('c.lib.scrapersApply') }}</p>
        </template>
        <p v-else class="hint">{{ t('c.lib.scrapersEmpty') }}</p>
      </section>

      <section v-if="current" class="dr-g">
        <h3>{{ t('c.lib.lastT') }}</h3>
        <div class="set-row">
          <div>
            <b>{{ t('c.lib.scanNow') }}</b><span>{{ t('c.lib.scanNowD') }}</span>
          </div>
          <Btn size="sm" :disabled="current.scanState !== 'idle' || starting" @click="scan(false)">
            {{ t('c.lib.scanBtn') }}
          </Btn>
        </div>
        <div class="set-row">
          <div>
            <b>{{ t('c.lib.rescan') }}</b>
            <span>{{ t(scrapes ? 'c.lib.rescanDScrape' : 'c.lib.rescanD') }}</span>
            <span v-if="scrapersDirty" class="must">{{ t('c.lib.rescanSave') }}</span>
          </div>
          <Btn
            size="sm"
            :disabled="current.scanState !== 'idle' || starting || scrapersDirty"
            @click="requestRescan"
          >
            {{ t('c.lib.rescanBtn') }}
          </Btn>
        </div>
        <div class="scan-note" aria-live="polite">
          <template v-if="scanBusy(current)">
            <span>{{ scanText(current, now) }}</span>
            <div class="bar" :class="{ unknown: percent === null }">
              <i :style="percent === null || percent === undefined ? undefined : { width: percent + '%' }" />
            </div>
          </template>
          <template v-else-if="current.lastScanAt">
            <span>{{ pastLabel(current.lastScanAt, now) }}</span>
            <span v-if="current.lastScan">{{
              t('c.lib.result', {
                added: current.lastScan.added,
                updated: current.lastScan.updated,
                removed: current.lastScan.removed,
                time: tookLabel(current.lastScan.durationMs),
              })
            }}</span>
            <details v-if="warnings.length">
              <summary>{{ tn('c.lib.warnings', warnings.length) }}</summary>
              <ul class="warns">
                <li v-for="(warning, index) in warnings.slice(0, WARNINGS_SHOWN)" :key="index">
                  <span>{{ warningText(warning.code) }}</span>
                  <code v-if="warning.path">{{ warning.path }}</code>
                </li>
                <li v-if="warnings.length > WARNINGS_SHOWN">
                  {{ t('c.lib.warningsMore', { n: warnings.length - WARNINGS_SHOWN }) }}
                </li>
              </ul>
            </details>
          </template>
          <span v-else>{{ t('c.scan.never') }}</span>
        </div>
      </section>

      <section v-if="editing" class="dr-g">
        <h3>{{ t('c.lib.removeT') }}</h3>
        <div class="set-row">
          <div>
            <b>{{ t('c.lib.removeB') }}</b><span>{{ t('c.lib.removeD') }}</span>
          </div>
          <Btn size="sm" variant="danger" :disabled="busy" @click="removeOpen = true">
            {{ t('c.lib.remove') }}
          </Btn>
        </div>
      </section>
    </div>

    <template #footer>
      <Btn :disabled="busy" @click="requestClose(false)">{{ t('act.cancel') }}</Btn>
      <Btn variant="solid" :busy="busy" @click="save">
        {{ editing ? t('act.save') : t('c.lib.addAndScan') }}
      </Btn>
    </template>
  </Drawer>

  <FolderBrowser v-model:open="browsing" endpoint="/api/console/fs" @select="addFolder" />
  <Confirm
    v-model:open="discardOpen"
    :title="t('c.unsaved.t')"
    :message="t('c.unsaved.d')"
    :confirm-label="t('c.unsaved.discard')"
    :cancel-label="t('c.unsaved.keep')"
    danger
    @confirm="discard"
  />
  <Confirm
    v-model:open="removeOpen"
    :title="editing ? t('c.lib.removeQ', { name: editing.name }) : ''"
    :message="t('c.lib.removeQD')"
    :confirm-label="t('c.lib.remove')"
    danger
    :busy="removing"
    @confirm="remove"
  />
  <Confirm
    v-model:open="rescanOpen"
    :title="editing ? t('c.lib.rescanQ', { name: editing.name }) : ''"
    :message="t(refillable ? 'c.lib.rescanQD' : 'c.lib.rescanQDNone')"
    :confirm-label="t('c.lib.rescanBtn')"
    :danger="!refillable"
    @confirm="rescan"
  />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, shallowRef, watch } from 'vue'
import { ApiError, errorText } from '@/api/client'
import {
  fetchPlugin,
  removePlugin,
  runPluginTask,
  savePluginConfig,
  setPluginEnabled,
  testPluginConfig,
} from '@/api/console'
import type { PluginField, PluginFull, PluginInfo, PluginValidation } from '@/api/types'
import Banner from '@/components/base/Banner.vue'
import Btn from '@/components/base/Btn.vue'
import Confirm from '@/components/base/Confirm.vue'
import Drawer from '@/components/base/Drawer.vue'
import Field from '@/components/base/Field.vue'
import Icon from '@/components/base/Icon.vue'
import SelectInput from '@/components/base/SelectInput.vue'
import Switch from '@/components/base/Switch.vue'
import Tag from '@/components/base/Tag.vue'
import TextInput from '@/components/base/TextInput.vue'
import { toast } from '@/components/base/toast'
import { t, translate } from '@/i18n'
import { nameHue } from '@/utils/format'
import {
  networkLabel,
  pluginIcon,
  pluginNotice,
  pluginSchedule,
  pluginTaskState,
  pluginText,
  pointLabel,
  statusLabel,
  statusTone,
} from './pluginText'

/** 抽屉开着时多久看一次任务与状态有没有变化。 */
const POLL_MS = 5_000

const props = defineProps<{
  /** 列表里的这一项：抽屉打开时先用它显示标题，详情随后取来。 */
  plugin?: PluginInfo
}>()
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ changed: [] }>()

const full = shallowRef<PluginFull>()
const loadError = ref(false)
const failure = ref('')
const errors = reactive<Record<string, string>>({})
/** 表单里的值：文字、数字与下拉都按字符串编辑，开关按真假。 */
const form = reactive<Record<string, string | boolean>>({})
/** 要清除的机密项。 */
const cleared = reactive<Record<string, boolean>>({})
let pristine = ''
const now = ref(Date.now())

const saving = ref(false)
const testing = ref(false)
const switching = ref(false)
const removing = ref(false)
const removeOpen = ref(false)
const discardOpen = ref(false)
const runningTask = ref('')
const busy = computed(() => saving.value || testing.value || removing.value)

/** 抽屉滑出的过程中仍要有内容可显示，所以关上以后不清空。 */
const shown = shallowRef<PluginInfo>()
const current = computed<PluginInfo | undefined>(() => full.value ?? shown.value)
const title = computed(() => pluginText(current.value?.name))
const subtitle = computed(() => {
  const plugin = current.value
  if (!plugin) return undefined
  return plugin.author ? `${plugin.version}　${plugin.author}` : plugin.version
})
const notice = computed(() => (current.value ? pluginNotice(current.value) : undefined))

let controller: AbortController | undefined
let timer: ReturnType<typeof setInterval> | undefined

function snapshot(): string {
  return JSON.stringify([form, cleared])
}
const dirty = computed(() => !!full.value && snapshot() !== pristine)

function fillForm(plugin: PluginFull) {
  for (const key of Object.keys(form)) delete form[key]
  for (const key of Object.keys(cleared)) delete cleared[key]
  for (const key of Object.keys(errors)) delete errors[key]
  for (const field of plugin.fields) {
    const value = plugin.values[field.key] ?? field.default
    if (field.type === 'switch') form[field.key] = value === true
    else if (field.type === 'password') form[field.key] = ''
    else form[field.key] = value === undefined || value === null ? '' : String(value)
  }
  pristine = snapshot()
}

async function load(id: string) {
  controller?.abort()
  controller = new AbortController()
  const signal = controller.signal
  loadError.value = false
  try {
    const plugin = await fetchPlugin(id, signal)
    full.value = plugin
    fillForm(plugin)
  } catch (reason) {
    if (signal.aborted) return
    // 插件已经不在了（别处卸载了它）：关上抽屉，让列表刷新。
    if (reason instanceof ApiError && reason.code === 'not_found') {
      open.value = false
      emit('changed')
    } else loadError.value = true
  }
}

/** 只更新状态与任务，不动正在填写的表单。 */
async function refresh() {
  const id = full.value?.id
  if (!id || !open.value || busy.value || document.visibilityState !== 'visible') return
  try {
    const plugin = await fetchPlugin(id, controller?.signal)
    if (full.value?.id !== plugin.id) return
    now.value = Date.now()
    const edited = dirty.value
    full.value = plugin
    if (!edited) fillForm(plugin)
  } catch {
    // 这一次没取到，下一次再看。
  }
}

// 两个来源分开写：只有"开没开""是哪个插件"真的变了才重新载入。
// 合成一个返回数组的函数时，列表每次刷新（换了一批对象）都会被当成变化，
// 把正在填的表单清掉重来，展开着的下拉也跟着收起。
watch(
  [open, () => props.plugin?.id] as const,
  ([isOpen, id]) => {
    clearInterval(timer)
    if (!isOpen || !id) return
    shown.value = props.plugin
    full.value = undefined
    failure.value = ''
    now.value = Date.now()
    void load(id)
    timer = setInterval(() => void refresh(), POLL_MS)
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  controller?.abort()
  clearInterval(timer)
})

function requestClose(next: boolean) {
  if (next) {
    open.value = true
    return
  }
  if (busy.value) return
  if (dirty.value) discardOpen.value = true
  else open.value = false
}

function discard() {
  discardOpen.value = false
  open.value = false
}

// ── 启用与停用：立即生效

async function setEnabled(enabled: boolean) {
  const plugin = full.value
  if (!plugin || switching.value) return
  if (enabled && plugin.status === 'incompatible') {
    toast(t('c.plug.incompatible'), 'warn')
    return
  }
  switching.value = true
  try {
    const info = await setPluginEnabled(plugin.id, enabled)
    full.value = { ...plugin, ...info }
    toast(enabled ? t('c.plug.enabled') : t('c.plug.disabled'))
    emit('changed')
    void refresh()
  } catch (reason) {
    toast(errorText(reason), 'warn')
  } finally {
    switching.value = false
  }
}

// ── 设置

interface Group {
  name: string
  fields: PluginField[]
}

/** 按清单里的分组把配置项排成几段；没有分组的排在最前面。 */
const groups = computed<Group[]>(() => {
  const out: Group[] = []
  for (const field of full.value?.fields ?? []) {
    const name = pluginText(field.group)
    let group = out.find((item) => item.name === name)
    if (!group) out.push((group = { name, fields: [] }))
    group.fields.push(field)
  }
  return out
})

function fieldName(key: string): string {
  const field = full.value?.fields.find((item) => item.key === key)
  return field ? pluginText(field.label) : key
}

function hintOf(field: PluginField): string | undefined {
  const hint = pluginText(field.hint)
  if (field.type !== 'password' || !full.value?.secrets[field.key]) return hint || undefined
  const saved = cleared[field.key] ? t('c.plug.secret.cleared') : t('c.plug.secret.saved')
  return hint ? `${hint}　${saved}` : saved
}

function options(field: PluginField) {
  const list = (field.options ?? []).map((option) => ({
    value: option.value,
    label: pluginText(option.label),
  }))
  // 不是必填的下拉可以不选。
  return field.required ? list : [{ value: '', label: t('c.plug.unset') }, ...list]
}

function text(key: string): string {
  const value = form[key]
  return typeof value === 'string' ? value : ''
}

function setText(key: string, value: string) {
  form[key] = value
  errors[key] = ''
  if (value) cleared[key] = false
}

function toggleCleared(key: string) {
  cleared[key] = !cleared[key]
  if (cleared[key]) form[key] = ''
}

/** 提交给服务器的值：机密项没有改动时传 null（不修改），要清除时传空字符串。 */
function values(): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const field of full.value?.fields ?? []) {
    const value = form[field.key]
    if (field.type === 'switch') out[field.key] = value === true
    else if (field.type === 'password') out[field.key] = cleared[field.key] ? '' : value || null
    else if (field.type === 'number') out[field.key] = value === '' ? '' : Number(value)
    else out[field.key] = value
  }
  return out
}

/** 把校验结果显示到对应的配置项上；说不到具体哪一项的，显示在最上面。 */
function showProblems(result: PluginValidation) {
  for (const key of Object.keys(errors)) delete errors[key]
  for (const [key, message] of Object.entries(result.fields ?? {})) errors[key] = message
  let general = result.message ?? ''
  for (const [key, code] of Object.entries(result.codes ?? {})) {
    const id = `c.plug.err.${code}`
    const known = translate(id)
    if (key) errors[key] = known === id ? t('c.plug.err.invalid') : known
    else if (!general) general = t('c.plug.err.check')
  }
  const named = Object.keys(errors).some((key) => errors[key])
  failure.value = general || (named ? '' : t('c.plug.err.check'))
}

async function save() {
  const plugin = full.value
  if (!plugin || busy.value) return
  saving.value = true
  failure.value = ''
  try {
    const answer = await savePluginConfig(plugin.id, values())
    if (!answer.result.ok) {
      showProblems(answer.result)
      return
    }
    if (answer.plugin) {
      full.value = answer.plugin
      fillForm(answer.plugin)
    }
    toast(t('c.plug.saved'))
    emit('changed')
  } catch (reason) {
    failure.value = errorText(reason)
  } finally {
    saving.value = false
  }
}

async function test() {
  const plugin = full.value
  if (!plugin || busy.value) return
  testing.value = true
  failure.value = ''
  try {
    const result = await testPluginConfig(plugin.id, values())
    if (result.ok) {
      for (const key of Object.keys(errors)) delete errors[key]
      toast(result.message || t('c.plug.testOk'))
    } else showProblems(result)
  } catch (reason) {
    failure.value = errorText(reason)
  } finally {
    testing.value = false
  }
}

// ── 定时任务

async function runTask(task: string) {
  const plugin = full.value
  if (!plugin || runningTask.value) return
  runningTask.value = task
  try {
    await runPluginTask(plugin.id, task)
    toast(t('c.plug.taskStarted'))
  } catch (reason) {
    toast(errorText(reason), 'warn')
  } finally {
    runningTask.value = ''
    void refresh()
  }
}

// ── 卸载

async function remove() {
  const plugin = full.value
  if (!plugin || removing.value) return
  removing.value = true
  try {
    await removePlugin(plugin.id)
    removeOpen.value = false
    open.value = false
    toast(t('c.plug.removed'))
    emit('changed')
  } catch (reason) {
    removeOpen.value = false
    toast(errorText(reason), 'warn')
  } finally {
    removing.value = false
  }
}

function dateText(unixSeconds: number): string {
  const date = new Date(unixSeconds * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
}
</script>

<template>
  <Drawer :open="open" :title="title" :subtitle="subtitle" @update:open="requestClose">
    <div v-if="current" class="dr-body">
      <div class="plug-hero">
        <span class="plug-ic lg" :class="{ img: current.icon }" :style="{ '--h': nameHue(current.id) }">
          <img v-if="current.icon" :src="current.icon" alt="" />
          <Icon v-else :name="pluginIcon(current)" :size="32" />
        </span>
        <p>{{ pluginText(current.description) || t('c.plug.noDesc') }}</p>
      </div>
      <div v-if="notice" class="plug-msg" :class="notice.tone">
        <Icon name="warn" :size="15" /><span>{{ notice.text }}</span>
      </div>
      <Banner v-if="failure" tone="bad">{{ failure }}</Banner>

      <p v-if="loadError" class="dr-note">{{ t('errors.internal') }}</p>

      <template v-if="full">
        <section class="dr-g">
          <div class="set-row">
            <div>
              <b>{{ t('c.plug.enable') }}</b><span>{{ t('c.plug.enableD') }}</span>
            </div>
            <Switch
              :model-value="full.enabled"
              :label="t('c.plug.enable')"
              :disabled="switching || busy"
              @update:model-value="setEnabled"
            />
          </div>
        </section>

        <section v-for="(group, index) in groups" :key="group.name" class="dr-g">
          <h3>{{ group.name || (index === 0 ? t('c.plug.settings') : '') }}</h3>
          <template v-for="field in group.fields" :key="field.key">
            <div v-if="field.type === 'switch'" class="set-row">
              <div>
                <b>{{ pluginText(field.label) }}</b>
                <span v-if="errors[field.key]" class="err" role="alert">{{ errors[field.key] }}</span>
                <span v-else-if="field.hint">{{ pluginText(field.hint) }}</span>
              </div>
              <Switch
                :model-value="form[field.key] === true"
                :label="pluginText(field.label)"
                :disabled="busy"
                @update:model-value="((form[field.key] = $event), (errors[field.key] = ''))"
              />
            </div>
            <Field
              v-else
              v-slot="attrs"
              :label="
                field.required
                  ? t('c.plug.required', { name: pluginText(field.label) })
                  : pluginText(field.label)
              "
              :hint="hintOf(field)"
              :error="errors[field.key]"
            >
              <SelectInput
                v-if="field.type === 'select'"
                :model-value="text(field.key)"
                v-bind="attrs"
                :options="options(field)"
                :disabled="busy"
                @update:model-value="setText(field.key, $event)"
              />
              <textarea
                v-else-if="field.type === 'textarea'"
                class="input area mono"
                :aria-invalid="attrs.invalid || undefined"
                rows="3"
                spellcheck="false"
                :aria-describedby="attrs.describedby"
                :placeholder="pluginText(field.placeholder)"
                :maxlength="field.maxLength || undefined"
                :disabled="busy"
                :value="text(field.key)"
                @input="setText(field.key, ($event.target as HTMLTextAreaElement).value)"
              />
              <TextInput
                v-else
                :model-value="text(field.key)"
                v-bind="attrs"
                :class="{ mono: field.type === 'password' }"
                :type="field.type === 'number' ? 'number' : field.type === 'password' ? 'password' : 'text'"
                :placeholder="pluginText(field.placeholder)"
                :maxlength="field.maxLength || undefined"
                :min="field.min"
                :max="field.max"
                :step="field.step"
                :autocomplete="field.type === 'password' ? 'new-password' : 'off'"
                spellcheck="false"
                :disabled="busy"
                @update:model-value="setText(field.key, $event)"
              />
            </Field>
            <button
              v-if="field.type === 'password' && full.secrets[field.key]"
              type="button"
              class="plug-clear"
              :disabled="busy"
              @click="toggleCleared(field.key)"
            >
              {{ cleared[field.key] ? t('c.plug.secret.keep') : t('c.plug.secret.clear') }}
            </button>
          </template>
        </section>

        <section v-if="full.tasks.length" class="dr-g">
          <h3>{{ t('c.plug.tasks') }}</h3>
          <div v-for="task in full.tasks" :key="task.id" class="set-row">
            <span class="set-ic"><Icon name="clock" :size="18" /></span>
            <div>
              <b>{{ pluginText(task.name) }}</b>
              <span>{{ pluginSchedule(task.schedule) }}</span>
              <span v-if="full.status === 'running'">{{ pluginTaskState(task, now) }}</span>
            </div>
            <Btn
              size="sm"
              :busy="task.running || runningTask === task.id"
              :disabled="full.status !== 'running' || busy"
              @click="runTask(task.id)"
            >
              {{ t('c.plug.taskRun') }}
            </Btn>
          </div>
          <p v-if="full.status !== 'running'" class="hint">{{ t('c.plug.tasksOff') }}</p>
        </section>

        <section class="dr-g">
          <h3>{{ t('c.plug.access') }}</h3>
          <ul class="plug-access">
            <li v-for="rule in full.network" :key="rule.kind + (rule.host ?? rule.key ?? '')">
              <Icon name="globe" :size="16" />
              <code v-if="rule.host">{{ rule.host }}</code>
              <span v-else>{{ networkLabel(rule, fieldName) }}</span>
            </li>
            <li v-if="!full.network.length"><Icon name="globe" :size="16" />{{ t('c.plug.net.none') }}</li>
            <li v-if="full.library"><Icon name="film" :size="16" />{{ t('c.plug.access.library') }}</li>
            <li v-if="full.provides.includes('player')">
              <Icon name="play" :size="16" />{{ t('c.plug.access.player') }}
            </li>
          </ul>
        </section>

        <section class="dr-g">
          <h3>{{ t('c.plug.about') }}</h3>
          <dl class="kv">
            <dt>{{ t('c.plug.kv.status') }}</dt>
            <dd>
              <Tag :tone="statusTone(full.status)">{{ statusLabel(full.status) }}</Tag>
              <Tag v-if="full.dev">{{ t('c.plug.dev') }}</Tag>
            </dd>
            <dt>{{ t('c.plug.kv.points') }}</dt>
            <dd>{{ full.provides.map(pointLabel).join('　') }}</dd>
            <dt>{{ t('c.plug.kv.api') }}</dt>
            <dd>{{ full.apiVersion }}</dd>
            <dt>{{ t('c.plug.kv.id') }}</dt>
            <dd>
              <code>{{ full.id }}</code>
            </dd>
            <template v-if="full.license">
              <dt>{{ t('c.plug.kv.license') }}</dt>
              <dd>{{ full.license }}</dd>
            </template>
            <template v-if="full.homepage">
              <dt>{{ t('c.plug.kv.homepage') }}</dt>
              <dd>
                <a class="plug-link" :href="full.homepage" target="_blank" rel="noopener noreferrer">{{
                  full.homepage
                }}</a>
              </dd>
            </template>
            <dt>{{ t('c.plug.kv.installed') }}</dt>
            <dd>{{ dateText(full.installedAt) }}</dd>
          </dl>
        </section>

        <section v-if="!full.dev" class="dr-g">
          <div class="set-row">
            <div>
              <b>{{ t('c.plug.remove') }}</b><span>{{ t('c.plug.removeD') }}</span>
            </div>
            <Btn size="sm" variant="danger" :disabled="busy" @click="removeOpen = true">
              {{ t('c.plug.removeBtn') }}
            </Btn>
          </div>
        </section>
        <p v-else class="dr-note">{{ t('c.plug.devNote') }}</p>
      </template>

      <div v-else-if="!loadError" class="dr-g" aria-busy="true">
        <div class="sk sk-line short" />
        <div class="sk sk-line" />
        <div class="sk sk-line" />
      </div>
    </div>

    <template v-if="full?.fields.length" #footer>
      <Btn v-if="full.canTest" class="plug-test" :busy="testing" :disabled="busy" @click="test">
        {{ t('c.plug.test') }}
      </Btn>
      <Btn :disabled="busy" @click="requestClose(false)">{{ t('act.cancel') }}</Btn>
      <Btn variant="solid" :busy="saving" :disabled="busy" @click="save">{{ t('act.save') }}</Btn>
    </template>
  </Drawer>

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
    :title="t('c.plug.removeQ', { name: title })"
    :message="t('c.plug.removeD')"
    :confirm-label="t('c.plug.removeBtn')"
    danger
    :busy="removing"
    @confirm="remove"
  />
</template>

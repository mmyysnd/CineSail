<script setup lang="ts">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  shallowRef,
  type ComponentPublicInstance,
} from 'vue'
import { ApiError, errorText } from '@/api/client'
import { fetchPlugins, orderPlugins, setPluginEnabled, uploadPlugin } from '@/api/console'
import type { PluginInfo } from '@/api/types'
import Banner from '@/components/base/Banner.vue'
import Btn from '@/components/base/Btn.vue'
import Confirm from '@/components/base/Confirm.vue'
import Icon from '@/components/base/Icon.vue'
import Switch from '@/components/base/Switch.vue'
import Tag from '@/components/base/Tag.vue'
import { toast } from '@/components/base/toast'
import ErrorState from '@/components/media/ErrorState.vue'
import { t } from '@/i18n'
import { useSiteStore } from '@/stores/site'
import { nameHue } from '@/utils/format'
import ConsolePage from './ConsolePage.vue'
import PluginDrawer from './PluginDrawer.vue'
import { pluginIcon, pluginNotice, pluginText, pointLabel, statusLabel, statusTone } from './pluginText'

/** 多久刷新一次列表：让状态（出错、被自动停用）跟上实际情况。 */
const POLL_MS = 15_000
/** 插件包的大小上限，与服务器一致。 */
const MAX_BYTES = 20 * 1024 * 1024

const site = useSiteStore()

const items = ref<PluginInfo[]>([])
const loaded = ref(false)
const loading = ref(false)
const entering = ref(true)
const error = shallowRef<unknown>(null)
const controller = new AbortController()
let timer: ReturnType<typeof setInterval> | undefined
let latest = 0

async function refresh() {
  const ticket = ++latest
  const list = await fetchPlugins(controller.signal)
  if (ticket !== latest) return
  // 拖动或保存顺序的途中不改写列表，免得卡片在手底下跳。
  if (!drag.value && !ordering.value) items.value = list.plugins
}

async function load() {
  loading.value = true
  error.value = null
  try {
    await refresh()
    loaded.value = true
    // 入场动画只在第一次出现时播放。
    setTimeout(() => (entering.value = false), 900)
  } catch (reason) {
    if (!controller.signal.aborted) error.value = reason
  } finally {
    loading.value = false
  }
}

async function poll() {
  if (!loaded.value || document.visibilityState !== 'visible') return
  try {
    await refresh()
  } catch {
    // 一次没取到不打扰管理员；登录失效由全局处理带回登录页。
  }
}

/** 插件有变化：重取列表；前台要加载哪些浏览器端插件也跟着变。 */
async function changed() {
  void site.load(true)
  await poll()
}

function onVisible() {
  if (document.visibilityState === 'visible') void poll()
}

onMounted(() => {
  timer = setInterval(() => void poll(), POLL_MS)
  document.addEventListener('visibilitychange', onVisible)
  void load()
})
onBeforeUnmount(() => {
  controller.abort()
  clearInterval(timer)
  document.removeEventListener('visibilitychange', onVisible)
})

// ── 启用与停用

const switching = ref('')

async function toggle(plugin: PluginInfo, enabled: boolean) {
  if (switching.value) return
  if (enabled && plugin.status === 'incompatible') {
    toast(t('c.plug.incompatible'), 'warn')
    return
  }
  switching.value = plugin.id
  try {
    const info = await setPluginEnabled(plugin.id, enabled)
    items.value = items.value.map((item) => (item.id === info.id ? info : item))
    if (info.status === 'needs_setup') {
      // 启用了但还缺必填的配置：直接打开抽屉让管理员填。
      toast(t('c.plug.needsSetup'), 'warn')
      edit(info)
    } else toast(enabled ? t('c.plug.enabled') : t('c.plug.disabled'))
    void site.load(true)
  } catch (reason) {
    toast(errorText(reason), 'warn')
  } finally {
    switching.value = ''
  }
}

// ── 抽屉

const drawerOpen = ref(false)
const editingId = ref('')
const editing = computed(() => items.value.find((item) => item.id === editingId.value))

function edit(plugin: PluginInfo) {
  editingId.value = plugin.id
  drawerOpen.value = true
}

// ── 上传

const picker = ref<HTMLInputElement | null>(null)
const drop = ref<HTMLElement | null>(null)
const uploading = ref('')
const over = ref(false)
const pulse = ref(false)
const problem = ref('')
/** 同标识的插件已经装着：等管理员确认要不要替换。 */
const pending = shallowRef<{ file: File; name: string; current: string; next: string }>()

function choose() {
  // 让上传区进到视野里闪一下，再打开选择文件的窗口。
  drop.value?.scrollIntoView({ behavior: 'smooth', block: 'center' })
  pulse.value = true
  setTimeout(() => (pulse.value = false), 1600)
  picker.value?.click()
}

function picked(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (file) void install(file)
}

function dropped(event: DragEvent) {
  over.value = false
  const file = event.dataTransfer?.files[0]
  if (file) void install(file)
}

function uploadProblem(reason: unknown): string {
  if (reason instanceof ApiError) {
    if (reason.code === 'plugin_invalid') {
      const why = typeof reason.detail.reason === 'string' ? reason.detail.reason : ''
      return why ? t('c.plug.up.invalidWhy', { reason: why }) : t('c.plug.up.invalid')
    }
    if (reason.code === 'too_large') return t('c.plug.up.tooLarge')
    if (reason.code === 'plugin_dev') return t('c.plug.up.dev')
  }
  return errorText(reason)
}

async function install(file: File, replace = false) {
  if (uploading.value) return
  problem.value = ''
  if (file.size > MAX_BYTES) {
    problem.value = t('c.plug.up.tooLarge')
    return
  }
  uploading.value = file.name
  try {
    const info = await uploadPlugin(file, replace)
    pending.value = undefined
    toast(replace ? t('c.plug.up.replaced', { version: info.version }) : t('c.plug.up.done'))
    await changed()
  } catch (reason) {
    if (reason instanceof ApiError && reason.code === 'plugin_exists' && !replace) {
      const id = String(reason.detail.id ?? '')
      const known = items.value.find((item) => item.id === id)
      pending.value = {
        file,
        name: known ? pluginText(known.name) : id,
        current: String(reason.detail.current ?? ''),
        next: String(reason.detail.next ?? ''),
      }
    } else {
      pending.value = undefined
      problem.value = uploadProblem(reason)
    }
  } finally {
    uploading.value = ''
  }
}

const replaceOpen = computed({
  get: () => !!pending.value,
  set: (next) => {
    if (!next && !uploading.value) pending.value = undefined
  },
})

function replace() {
  const wanted = pending.value
  if (wanted) void install(wanted.file, true)
}

// ── 调整顺序（同一种功能有多个插件时，排在前面的先被询问）：拖动卡片上的把手，或者聚焦把手后按方向键

interface Point {
  x: number
  y: number
}
interface Drag {
  id: string
  from: number
  to: number
  start: Point
  /** 开始拖动时每张卡片所在的位置（页面坐标），之后各卡片就在这些位置之间换位。 */
  slots: Point[]
}

const drag = shallowRef<Drag>()
const offsets = ref<Record<string, Point>>({})
const ordering = ref(false)
/** 松手的那一刻：关掉过渡，让卡片先原地换好位置，再把被拖的那张滑进它的位置。 */
const settling = ref(false)
const cards = new Map<string, HTMLElement>()

function setCard(id: string, el: Element | ComponentPublicInstance | null) {
  if (el instanceof HTMLElement) cards.set(id, el)
  else cards.delete(id)
}

function cardStyle(id: string, index: number) {
  const offset = offsets.value[id]
  return {
    '--i': index,
    transform: offset ? `translate(${offset.x}px, ${offset.y}px)` : undefined,
  }
}

function moved<T>(list: readonly T[], from: number, to: number): T[] {
  const next = [...list]
  const [item] = next.splice(from, 1)
  if (item !== undefined) next.splice(to, 0, item)
  return next
}

function gripDown(event: PointerEvent, plugin: PluginInfo) {
  if (event.button !== 0 || items.value.length < 2 || ordering.value || entering.value) return
  const slots: Point[] = []
  for (const item of items.value) {
    const rect = cards.get(item.id)?.getBoundingClientRect()
    if (!rect) return
    slots.push({ x: rect.left + window.scrollX, y: rect.top + window.scrollY })
  }
  const from = items.value.findIndex((item) => item.id === plugin.id)
  drag.value = { id: plugin.id, from, to: from, start: { x: event.pageX, y: event.pageY }, slots }
  ;(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId)
  // 不让这次按下变成选中文字。
  event.preventDefault()
}

function gripMove(event: PointerEvent) {
  const current = drag.value
  const origin = current?.slots[current.from]
  if (!current || !origin) return
  const dx = event.pageX - current.start.x
  const dy = event.pageY - current.start.y
  // 被拖的卡片离哪个位置最近，就排到哪个位置。
  let to = current.from
  let best = Infinity
  current.slots.forEach((slot, index) => {
    const distance = (slot.x - origin.x - dx) ** 2 + (slot.y - origin.y - dy) ** 2
    if (distance < best) {
      best = distance
      to = index
    }
  })
  current.to = to
  const ids = items.value.map((item) => item.id)
  const next: Record<string, Point> = {}
  moved(ids, current.from, to).forEach((id, index) => {
    const was = current.slots[ids.indexOf(id)]
    const will = current.slots[index]
    if (id === current.id) next[id] = { x: dx, y: dy }
    else if (was && will && (was.x !== will.x || was.y !== will.y))
      next[id] = { x: will.x - was.x, y: will.y - was.y }
  })
  offsets.value = next
}

async function gripUp() {
  const current = drag.value
  if (!current) return
  const card = cards.get(current.id)
  const landing = card?.getBoundingClientRect()
  const previous = items.value
  // 换位与清掉位移同时发生，中间不能有过渡，否则卡片会先弹回去再滑过来。
  settling.value = true
  drag.value = undefined
  offsets.value = {}
  if (current.to !== current.from) items.value = moved(previous, current.from, current.to)
  await nextTick()
  const landed = card?.getBoundingClientRect()
  if (card && landing && landed) {
    offsets.value = { [current.id]: { x: landing.left - landed.left, y: landing.top - landed.top } }
    await nextTick()
    // 读一次布局，让上面的位移先生效，再放开过渡把它滑回原位。
    void card.offsetWidth
  }
  settling.value = false
  offsets.value = {}
  if (current.to !== current.from) await saveOrder(previous)
}

function gripCancel() {
  if (!drag.value) return
  drag.value = undefined
  offsets.value = {}
}

async function gripKey(event: KeyboardEvent, index: number) {
  const step =
    event.key === 'ArrowLeft' || event.key === 'ArrowUp'
      ? -1
      : event.key === 'ArrowRight' || event.key === 'ArrowDown'
        ? 1
        : 0
  const to = index + step
  if (!step || to < 0 || to >= items.value.length || ordering.value) return
  event.preventDefault()
  const grip = event.currentTarget as HTMLElement
  const previous = items.value
  items.value = moved(previous, index, to)
  await nextTick()
  grip.focus()
  await saveOrder(previous)
}

async function saveOrder(previous: PluginInfo[]) {
  ordering.value = true
  try {
    const list = await orderPlugins(items.value.map((item) => item.id))
    items.value = list.plugins
    toast(t('c.lib.moved'))
    void site.load(true)
  } catch (reason) {
    items.value = previous
    toast(errorText(reason), 'warn')
  } finally {
    ordering.value = false
  }
}
</script>

<template>
  <ConsolePage :title="t('c.plug.title')" :subtitle="t('c.plug.sub')">
    <template #actions>
      <Btn
        v-if="loaded"
        variant="solid"
        size="sm"
        icon="upload"
        :icon-size="16"
        :disabled="!!uploading"
        @click="choose"
      >
        {{ t('c.plug.upload') }}
      </Btn>
    </template>

    <ErrorState v-if="error && !loaded" :busy="loading" @retry="load" />

    <div v-else-if="loaded" class="board plugs" :class="{ reveal: entering, sorting: !!drag, settling }">
      <div
        v-for="(plugin, index) in items"
        :key="plugin.id"
        :ref="(el) => setCard(plugin.id, el)"
        class="mod s4 plug"
        :class="{ off: !plugin.enabled, dragging: drag?.id === plugin.id }"
        :style="cardStyle(plugin.id, index)"
      >
        <button type="button" class="plug-hit" :aria-labelledby="`plug-${plugin.id}`" @click="edit(plugin)" />
        <div class="plug-h">
          <span class="plug-ic" :class="{ img: plugin.icon }" :style="{ '--h': nameHue(plugin.id) }">
            <img v-if="plugin.icon" :src="plugin.icon" alt="" />
            <Icon v-else :name="pluginIcon(plugin)" :size="24" />
          </span>
          <div>
            <h2 :id="`plug-${plugin.id}`">{{ pluginText(plugin.name) }}</h2>
            <span>{{ plugin.author ? `${plugin.version}　${plugin.author}` : plugin.version }}</span>
          </div>
          <Switch
            :model-value="plugin.enabled"
            :label="t('c.plug.enableA', { name: pluginText(plugin.name) })"
            :disabled="switching === plugin.id"
            @update:model-value="toggle(plugin, $event)"
          />
        </div>
        <p>{{ pluginText(plugin.description) || t('c.plug.noDesc') }}</p>
        <div v-if="pluginNotice(plugin)" class="plug-msg" :class="pluginNotice(plugin)?.tone">
          <Icon name="warn" :size="15" /><span>{{ pluginNotice(plugin)?.text }}</span>
        </div>
        <div class="plug-f">
          <Tag :tone="statusTone(plugin.status)">{{ statusLabel(plugin.status) }}</Tag>
          <Tag v-if="plugin.dev">{{ t('c.plug.dev') }}</Tag>
          <Tag v-for="point in plugin.provides" :key="point">{{ pointLabel(point) }}</Tag>
          <button
            v-if="items.length > 1"
            type="button"
            class="grip"
            :aria-label="t('c.plug.grip', { name: pluginText(plugin.name) })"
            :title="t('c.plug.grip', { name: pluginText(plugin.name) })"
            @pointerdown="gripDown($event, plugin)"
            @pointermove="gripMove"
            @pointerup="gripUp"
            @pointercancel="gripCancel"
            @keydown="gripKey($event, index)"
          >
            <Icon name="grip" :size="18" />
          </button>
        </div>
      </div>

      <Banner v-if="problem" class="s12" tone="bad">{{ problem }}</Banner>

      <label
        ref="drop"
        class="mod s12 drop"
        :class="{ busy: !!uploading, pulse: pulse || over }"
        :style="{ '--i': items.length }"
        @dragenter.prevent="over = true"
        @dragover.prevent="over = true"
        @dragleave="over = false"
        @drop.prevent="dropped"
      >
        <input
          ref="picker"
          type="file"
          class="sr"
          accept=".zip,.csplugin"
          :disabled="!!uploading"
          @change="picked"
        />
        <span class="add-ic"><Icon name="upload" :size="24" /></span>
        <div>
          <b>{{ uploading ? t('c.plug.up.busy', { file: uploading }) : t('c.plug.up.title') }}</b>
          <span>{{ t('c.plug.up.hint') }}</span>
        </div>
        <div class="bar"><i /></div>
      </label>
    </div>

    <div v-else class="board" aria-busy="true">
      <div v-for="n in 3" :key="n" class="mod s4">
        <div class="sk sk-line short" />
        <div class="sk sk-line" />
        <div class="sk sk-line" />
      </div>
    </div>

    <PluginDrawer v-model:open="drawerOpen" :plugin="editing" @changed="changed" />
    <Confirm
      v-model:open="replaceOpen"
      :title="pending ? t('c.plug.up.replaceQ', { name: pending.name }) : ''"
      :message="pending ? t('c.plug.up.replaceD', { current: pending.current, next: pending.next }) : ''"
      :confirm-label="t('c.plug.up.replace')"
      :busy="!!uploading"
      @confirm="replace"
    />
  </ConsolePage>
</template>

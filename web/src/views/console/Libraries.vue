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
import { useRoute, useRouter } from 'vue-router'
import { errorText } from '@/api/client'
import { fetchLibraries, orderLibraries } from '@/api/console'
import type { Library, ScraperPlugin } from '@/api/types'
import Btn from '@/components/base/Btn.vue'
import Icon from '@/components/base/Icon.vue'
import Tag from '@/components/base/Tag.vue'
import { toast } from '@/components/base/toast'
import ErrorState from '@/components/media/ErrorState.vue'
import { t, tn } from '@/i18n'
import { useSiteStore } from '@/stores/site'
import { sized } from '@/utils/image'
import ConsolePage from './ConsolePage.vue'
import LibraryDrawer from './LibraryDrawer.vue'
import { kindIcons, pastLabel, scanBusy, scanPercent, scanText } from './text'

/** 多久刷新一次。有扫描或插件刮削在进行时每次都取；都空闲时每 5 次取一次，只为发现后台自己开始的扫描。 */
const POLL_MS = 3000
const IDLE_EVERY = 5
/** 进场动画放完之后才允许拖动：动画期间卡片的位置由动画决定。 */
const ENTER_MS = 900

const route = useRoute()
const router = useRouter()
const site = useSiteStore()

const items = ref<Library[]>([])
const dailyScanTime = ref('03:00')
/** 分类可以选用的刮削插件，交给抽屉。 */
const scraperPlugins = ref<ScraperPlugin[]>([])
const loaded = ref(false)
const loading = ref(false)
const error = shallowRef<unknown>(null)
const now = ref(Date.now())
const entering = ref(true)
const controller = new AbortController()
let timer: ReturnType<typeof setInterval> | undefined
let enterTimer: ReturnType<typeof setTimeout> | undefined
let ticks = 0
let polling = false

const scanning = computed(() => items.value.some((library) => scanBusy(library)))

async function refresh() {
  const list = await fetchLibraries(controller.signal)
  now.value = Date.now()
  dailyScanTime.value = list.dailyScanTime
  scraperPlugins.value = list.scraperPlugins
  // 正在拖动或正在保存顺序时不替换列表，免得卡片在手底下跳动。
  if (!drag.value && !ordering.value) items.value = list.items
}

async function load() {
  loading.value = true
  error.value = null
  try {
    await refresh()
    loaded.value = true
    enterTimer = setTimeout(() => (entering.value = false), ENTER_MS)
  } catch (reason) {
    if (!controller.signal.aborted) error.value = reason
  } finally {
    loading.value = false
  }
}

async function poll(force = false) {
  if (polling || !loaded.value || document.visibilityState !== 'visible') return
  ticks += 1
  if (!force && !scanning.value && ticks % IDLE_EVERY !== 0) return
  polling = true
  try {
    await refresh()
  } catch {
    // 一次没取到不打扰管理员；登录失效由全局处理带回登录页。
  } finally {
    polling = false
  }
}

function onVisible() {
  if (document.visibilityState === 'visible') void poll(true)
}

onMounted(async () => {
  timer = setInterval(() => void poll(), POLL_MS)
  document.addEventListener('visibilitychange', onVisible)
  await load()
  // 从概览的"新建分类"过来：直接打开新建抽屉。
  if (loaded.value && route.query.new !== undefined) {
    await router.replace({ name: 'console-libraries' })
    create()
  }
})
onBeforeUnmount(() => {
  controller.abort()
  clearInterval(timer)
  clearTimeout(enterTimer)
  document.removeEventListener('visibilitychange', onVisible)
})

// ── 抽屉

const drawerOpen = ref(false)
const editingId = ref<number>()
const editing = computed(() => items.value.find((library) => library.id === editingId.value))

function create() {
  editingId.value = undefined
  drawerOpen.value = true
}

function edit(library: Library) {
  editingId.value = library.id
  drawerOpen.value = true
}

/** 分类有增减或改了名：列表重新取一次，前台的导航也跟着更新。 */
async function changed() {
  await poll(true)
  void site.load(true)
}

function scanText2(library: Library): string {
  if (scanBusy(library)) return scanText(library, now.value)
  return library.lastScanAt
    ? t('c.lib.lastScan', { time: pastLabel(library.lastScanAt, now.value) })
    : t('c.scan.never')
}

// ── 拖动排序

interface Point {
  x: number
  y: number
}
interface Drag {
  id: number
  from: number
  to: number
  start: Point
  /** 开始拖动时每张卡片所在的位置（页面坐标），之后各卡片就在这些位置之间换位。 */
  slots: Point[]
}

const drag = shallowRef<Drag>()
const offsets = ref<Record<number, Point>>({})
const ordering = ref(false)
/** 松手的那一刻：关掉过渡，让卡片先原地换好位置，再把被拖的那张滑进它的位置。 */
const settling = ref(false)
const cards = new Map<number, HTMLElement>()

function setCard(id: number, el: Element | ComponentPublicInstance | null) {
  if (el instanceof HTMLElement) cards.set(id, el)
  else cards.delete(id)
}

function cardStyle(id: number, index: number) {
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

function gripDown(event: PointerEvent, library: Library) {
  if (event.button !== 0 || items.value.length < 2 || ordering.value || entering.value) return
  const slots: Point[] = []
  for (const item of items.value) {
    const rect = cards.get(item.id)?.getBoundingClientRect()
    if (!rect) return
    slots.push({ x: rect.left + window.scrollX, y: rect.top + window.scrollY })
  }
  const from = items.value.findIndex((item) => item.id === library.id)
  drag.value = { id: library.id, from, to: from, start: { x: event.pageX, y: event.pageY }, slots }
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
  const next: Record<number, Point> = {}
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
  const dropped = card?.getBoundingClientRect()
  const previous = items.value
  // 换位与清掉位移同时发生，中间不能有过渡，否则卡片会先弹回去再滑过来。
  settling.value = true
  drag.value = undefined
  offsets.value = {}
  if (current.to !== current.from) items.value = moved(previous, current.from, current.to)
  await nextTick()
  const landed = card?.getBoundingClientRect()
  if (card && dropped && landed) {
    offsets.value = { [current.id]: { x: dropped.left - landed.left, y: dropped.top - landed.top } }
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

async function saveOrder(previous: Library[]) {
  ordering.value = true
  try {
    await orderLibraries(items.value.map((item) => item.id))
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
  <ConsolePage :title="t('c.lib.title')" :subtitle="t('c.lib.sub')">
    <template #actions>
      <Btn v-if="loaded" variant="solid" size="sm" icon="plus" :icon-size="16" @click="create">
        {{ t('c.lib.new') }}
      </Btn>
    </template>

    <ErrorState v-if="error && !loaded" :busy="loading" @retry="load" />

    <div v-else-if="loaded" class="board" :class="{ reveal: entering, sorting: !!drag, settling }">
      <div
        v-for="(library, index) in items"
        :key="library.id"
        :ref="(el) => setCard(library.id, el)"
        class="mod s4 libcard"
        :class="{ dragging: drag?.id === library.id }"
        :style="cardStyle(library.id, index)"
      >
        <button
          type="button"
          class="libcard-hit"
          :aria-labelledby="`lib-${library.id}`"
          @click="edit(library)"
        />
        <div class="fan">
          <template v-if="library.posters.length">
            <img
              v-for="poster in library.posters.slice(0, 3)"
              :key="poster"
              :src="sized(poster, 240)"
              alt=""
              loading="lazy"
              decoding="async"
            />
          </template>
          <Icon v-else :name="kindIcons[library.kind]" :size="30" />
        </div>
        <div
          v-if="scanPercent(library) !== undefined"
          class="bar scanbar"
          :class="{ unknown: scanPercent(library) === null }"
        >
          <i :style="scanPercent(library) === null ? undefined : { width: scanPercent(library) + '%' }" />
        </div>
        <div class="libcard-b">
          <div class="libcard-t">
            <h2 :id="`lib-${library.id}`">{{ library.name }}</h2>
            <Tag :icon="kindIcons[library.kind]">{{ t(`c.lib.kind.${library.kind}`) }}</Tag>
            <button
              v-if="items.length > 1"
              type="button"
              class="grip"
              :aria-label="t('c.lib.grip', { name: library.name })"
              :title="t('c.lib.grip', { name: library.name })"
              @pointerdown="gripDown($event, library)"
              @pointermove="gripMove"
              @pointerup="gripUp"
              @pointercancel="gripCancel"
              @keydown="gripKey($event, index)"
            >
              <Icon name="grip" :size="18" />
            </button>
          </div>
          <p>{{ tn('c.lib.count', library.itemCount) }}　{{ tn('c.lib.folders', library.folders.length) }}</p>
          <p class="dim">{{ scanText2(library) }}</p>
          <p v-if="library.progress?.watchUnavailable">{{ t('c.lib.watchUnavailable') }}</p>
        </div>
      </div>
      <button type="button" class="mod s4 libcard add" :style="{ '--i': items.length }" @click="create">
        <span class="add-ic"><Icon name="plus" :size="26" /></span>
        <b>{{ t('c.lib.new') }}</b>
        <span>{{ t('c.lib.newD') }}</span>
      </button>
    </div>

    <div v-else class="board" aria-busy="true">
      <div v-for="n in 3" :key="n" class="mod s4 libcard">
        <div class="fan sk" />
        <div class="libcard-b">
          <div class="sk sk-line short" />
          <div class="sk sk-line" />
        </div>
      </div>
    </div>

    <LibraryDrawer
      v-model:open="drawerOpen"
      :library="editing"
      :daily-scan-time="dailyScanTime"
      :now="now"
      :scraper-plugins="scraperPlugins"
      @saved="changed"
      @removed="changed"
      @scan="poll(true)"
    />
  </ConsolePage>
</template>

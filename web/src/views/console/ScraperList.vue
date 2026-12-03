<script setup lang="ts">
import { computed, nextTick, ref, shallowRef, watch, type ComponentPublicInstance } from 'vue'
import type { ScraperPlugin } from '@/api/types'
import Icon from '@/components/base/Icon.vue'
import Switch from '@/components/base/Switch.vue'
import Tag from '@/components/base/Tag.vue'
import { t } from '@/i18n'
import { pluginText, pointLabel, statusLabel, statusTone } from './pluginText'
import {
  dropSlots,
  moved,
  nearestSlot,
  rowShifts,
  sameScrapers,
  scraperRows,
  type RowGeometry,
} from './scrapers'

const props = defineProps<{
  /** 可以选用的刮削插件（已启用，提供文件识别、元数据或海报），按「插件」页的顺序。 */
  plugins: ScraperPlugin[]
  disabled?: boolean
}>()
/** 选用的插件，按优先顺序。 */
const selected = defineModel<string[]>({ required: true })

/**
 * 列表里各行的先后。只在拖动或用方向键移动时变化：拨动开关不会让行跳到别处，
 * 免得刚点过的开关底下换成了另一个插件。选用的插件按它们在这里的先后排优先级。
 */
const order = ref(scraperRows(selected.value, props.plugins))
const byId = computed(() => new Map(props.plugins.map((plugin) => [plugin.id, plugin])))
const rows = computed(() => order.value.flatMap((id) => byId.value.get(id) ?? []))
const picked = computed(() => new Set(selected.value))
/** 用方向键移动之后读给读屏用户听的一句。 */
const announcement = ref('')

// 可以选用的插件变了：已有的行保持原来的先后，新出现的排在最后。
watch(
  () => props.plugins.map((plugin) => plugin.id).join('\n'),
  () => {
    const kept = order.value.filter((id) => byId.value.has(id))
    const added = props.plugins.map((plugin) => plugin.id).filter((id) => !kept.includes(id))
    order.value = [...kept, ...added]
  },
)

/** 行的先后或选用情况变了：选用的插件按行的先后重新排好。此刻没法选用的保存项留在最后。 */
function commit(next: string[], chosen: ReadonlySet<string>) {
  order.value = next
  const hidden = selected.value.filter((id) => !next.includes(id))
  const value = [...next.filter((id) => chosen.has(id)), ...hidden]
  if (!sameScrapers(value, selected.value)) selected.value = value
}

function toggle(id: string, on: boolean) {
  const chosen = new Set(selected.value)
  if (on) chosen.add(id)
  else chosen.delete(id)
  commit(order.value, chosen)
}

// ── 拖动排序

interface Drag extends RowGeometry {
  id: string
  from: number
  to: number
  startY: number
  /** 被拖的那一行排到各个位置时顶边所在的位置。 */
  slots: number[]
}

const drag = shallowRef<Drag>()
const offsets = ref<Record<string, number>>({})
/** 松手的那一刻：关掉过渡，让各行先原地换好位置，再把被拖的那一行滑进它的位置。 */
const settling = ref(false)
const rowEls = new Map<string, HTMLElement>()

function setRow(id: string, el: Element | ComponentPublicInstance | null) {
  if (el instanceof HTMLElement) rowEls.set(id, el)
  else rowEls.delete(id)
}

function rowStyle(id: string) {
  const offset = offsets.value[id]
  return offset ? { transform: `translateY(${offset}px)` } : undefined
}

function gripDown(event: PointerEvent, id: string) {
  if (event.button !== 0 || props.disabled || order.value.length < 2) return
  const tops: number[] = []
  const heights: number[] = []
  for (const item of order.value) {
    const rect = rowEls.get(item)?.getBoundingClientRect()
    if (!rect) return
    tops.push(rect.top)
    heights.push(rect.height)
  }
  const from = order.value.indexOf(id)
  if (from < 0) return
  const geometry: RowGeometry = {
    tops,
    heights,
    gap: Math.max(0, (tops[1] ?? 0) - (tops[0] ?? 0) - (heights[0] ?? 0)),
  }
  drag.value = { ...geometry, id, from, to: from, startY: event.clientY, slots: dropSlots(geometry, from) }
  ;(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId)
  // 不让这次按下变成选中文字。
  event.preventDefault()
}

function gripMove(event: PointerEvent) {
  const current = drag.value
  if (!current) return
  const dy = event.clientY - current.startY
  current.to = nearestSlot(current.slots, (current.tops[current.from] ?? 0) + dy)
  const next: Record<string, number> = {}
  rowShifts(current, current.from, current.to).forEach((shift, index) => {
    const id = order.value[index]
    if (id === undefined) return
    if (index === current.from) next[id] = dy
    else if (shift) next[id] = shift
  })
  offsets.value = next
}

async function gripUp() {
  const current = drag.value
  if (!current) return
  const row = rowEls.get(current.id)
  const dropped = row?.getBoundingClientRect()
  // 换位与清掉位移同时发生，中间不能有过渡，否则各行会先弹回去再滑过来。
  settling.value = true
  drag.value = undefined
  offsets.value = {}
  if (current.to !== current.from)
    commit(moved(order.value, current.from, current.to), new Set(selected.value))
  await nextTick()
  const landed = row?.getBoundingClientRect()
  if (row && dropped && landed) {
    offsets.value = { [current.id]: dropped.top - landed.top }
    await nextTick()
    // 读一次布局，让上面的位移先生效，再放开过渡把它滑回原位。
    void row.offsetHeight
  }
  settling.value = false
  offsets.value = {}
}

function gripCancel() {
  if (!drag.value) return
  drag.value = undefined
  offsets.value = {}
}

async function gripKey(event: KeyboardEvent, plugin: ScraperPlugin) {
  const step = event.key === 'ArrowUp' ? -1 : event.key === 'ArrowDown' ? 1 : 0
  const from = order.value.indexOf(plugin.id)
  const to = from + step
  if (!step || props.disabled || from < 0 || to < 0 || to >= order.value.length) return
  event.preventDefault()
  const grip = event.currentTarget as HTMLElement
  commit(moved(order.value, from, to), new Set(selected.value))
  announcement.value = t('c.lib.scraperMoved', {
    name: pluginText(plugin.name),
    n: to + 1,
    total: order.value.length,
  })
  await nextTick()
  grip.focus()
}
</script>

<template>
  <div class="scrapers" :class="{ sorting: !!drag, settling }">
    <div
      v-for="plugin in rows"
      :key="plugin.id"
      :ref="(el) => setRow(plugin.id, el)"
      class="scraper"
      :class="{ off: !picked.has(plugin.id), dragging: drag?.id === plugin.id }"
      :style="rowStyle(plugin.id)"
    >
      <button
        v-if="rows.length > 1"
        type="button"
        class="grip"
        :aria-label="t('c.lib.scraperGrip', { name: pluginText(plugin.name) })"
        :title="t('c.lib.scraperGrip', { name: pluginText(plugin.name) })"
        :disabled="disabled"
        @pointerdown="gripDown($event, plugin.id)"
        @pointermove="gripMove"
        @pointerup="gripUp"
        @pointercancel="gripCancel"
        @keydown="gripKey($event, plugin)"
      >
        <Icon name="grip" :size="18" />
      </button>
      <div class="scraper-b">
        <b>{{ pluginText(plugin.name) }}</b>
        <div class="scraper-tags">
          <Tag v-if="plugin.status !== 'running'" :tone="statusTone(plugin.status)">
            {{ statusLabel(plugin.status) }}
          </Tag>
          <Tag v-for="point in plugin.provides" :key="point">{{ pointLabel(point) }}</Tag>
        </div>
      </div>
      <Switch
        :model-value="picked.has(plugin.id)"
        :label="t('c.lib.scraperUse', { name: pluginText(plugin.name) })"
        :disabled="disabled"
        @update:model-value="toggle(plugin.id, $event)"
      />
    </div>
    <p class="sr" aria-live="polite">{{ announcement }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { RouterLink } from 'vue-router'
import { ApiError, errorText } from '@/api/client'
import { endPlayback, fetchLive, fetchOverview, runTask, scanAll, scanLibrary } from '@/api/console'
import type {
  ConsoleLive,
  ConsoleOverview,
  Library,
  LibraryScanState,
  PlaybackPicture,
  PlaybackSession,
  PlayMode,
  TaskName,
  TaskState,
} from '@/api/types'
import Btn from '@/components/base/Btn.vue'
import Banner from '@/components/base/Banner.vue'
import Confirm from '@/components/base/Confirm.vue'
import Icon from '@/components/base/Icon.vue'
import IconBtn from '@/components/base/IconBtn.vue'
import Tag from '@/components/base/Tag.vue'
import { toast } from '@/components/base/toast'
import Art from '@/components/media/Art.vue'
import ErrorState from '@/components/media/ErrorState.vue'
import { ensureNamespace, t, tn, type MessageKey } from '@/i18n'
import { channelLabel, codecLabel, formatBitrate, hdrLabel } from '@/utils/format'
import { clock } from '@/utils/playback'
import ConsolePage from './ConsolePage.vue'
import {
  activityIcon,
  activityText,
  kindIcons,
  pastLabel,
  scanPercent,
  scanText,
  sizeLabel,
  taskName,
  taskPlan,
  taskResult,
  taskTone,
  uptimeLabel,
} from './text'

/** 实时部分多久刷新一次。只在页面可见时进行：切到别的标签页就停，服务器随后也停止采样。 */
const POLL_MS = 3000

const overview = shallowRef<ConsoleOverview>()
const live = shallowRef<ConsoleLive>()
const error = shallowRef<unknown>(null)
const loading = ref(false)
const now = ref(Date.now())
const controller = new AbortController()
let timer: ReturnType<typeof setInterval> | undefined
let polling = false

async function load() {
  loading.value = true
  error.value = null
  try {
    const [whole, current] = await Promise.all([
      fetchOverview(controller.signal),
      fetchLive(controller.signal),
      ensureNamespace('player'),
    ])
    overview.value = whole
    live.value = current
    now.value = Date.now()
  } catch (reason) {
    if (!controller.signal.aborted) error.value = reason
  } finally {
    loading.value = false
  }
}

async function reloadOverview() {
  try {
    overview.value = await fetchOverview(controller.signal)
  } catch {
    // 留着上一次的内容；下一次状态变化时会再取。
  }
}

/** 有扫描或插件刮削结束、有任务执行完、或者分类有增减：统计、活动与最近入库都可能变了。 */
function settled(before: ConsoleLive, after: ConsoleLive): boolean {
  if (before.scans.length !== after.scans.length) return true
  const scans = new Map(after.scans.map((scan) => [scan.libraryId, scan]))
  if (
    before.scans.some((scan) => {
      const current = scans.get(scan.libraryId)
      return (
        (scan.state !== 'idle' && current?.state !== scan.state) ||
        (!!scan.progress?.scrape && !current?.progress?.scrape)
      )
    })
  )
    return true
  const running = new Map(after.tasks.map((task) => [task.name, task.running]))
  return before.tasks.some((task) => task.running && !running.get(task.name))
}

async function poll() {
  if (polling || !overview.value || document.visibilityState !== 'visible') return
  polling = true
  try {
    const before = live.value
    const current = await fetchLive(controller.signal)
    live.value = current
    now.value = Date.now()
    announce(current.tasks)
    if (
      current.latestActivityId !== (overview.value.activity[0]?.id ?? 0) ||
      (before && settled(before, current))
    )
      await reloadOverview()
  } catch {
    // 一次没取到不打扰管理员；登录失效由全局处理带回登录页。
  } finally {
    polling = false
  }
}

function onVisible() {
  if (document.visibilityState === 'visible') void poll()
}

onMounted(() => {
  void load()
  timer = setInterval(() => void poll(), POLL_MS)
  document.addEventListener('visibilitychange', onVisible)
})
onBeforeUnmount(() => {
  controller.abort()
  clearInterval(timer)
  document.removeEventListener('visibilitychange', onVisible)
})

// ── 页头

const subtitle = computed(() =>
  overview.value
    ? t('c.ov.sub', {
        version: overview.value.version,
        uptime: uptimeLabel(overview.value.startedAt, now.value),
      })
    : undefined,
)

// ── 片库统计

const stats = computed(() => {
  const s = overview.value?.stats
  if (!s) return []
  return [
    { icon: 'film' as const, value: s.movies, label: t('c.stat.movies') },
    { icon: 'tv' as const, value: s.series, label: t('c.stat.series', { n: s.episodes }) },
    { icon: 'video' as const, value: s.videos, label: t('c.stat.videos') },
    { icon: 'users' as const, value: s.users, label: t('c.stat.users', { n: s.online }) },
  ]
})

// ── 正在播放

const sessions = computed(() => live.value?.sessions ?? [])
const modeTones: Record<PlayMode, 'good' | 'info' | 'warn'> = {
  direct: 'good',
  remux: 'info',
  audio: 'info',
  video: 'warn',
}

function viewer(session: PlaybackSession): string {
  return session.user?.displayName ?? t('c.play.guest')
}

function who(session: PlaybackSession): string {
  return [viewer(session), session.client, session.device, session.ip].filter(Boolean).join('　')
}

function picture(video: PlaybackPicture | undefined): string {
  if (!video?.codec) return ''
  let size = video.height ? `${video.height}p` : ''
  if (video.width >= 3800 || video.height >= 2100) size = '4K'
  const range = video.hdr ? hdrLabel(video.hdr) : ''
  return [codecLabel(video.codec), size, range === 'SDR' ? '' : range].filter(Boolean).join(' ')
}

/** 流信息：画面与声音的规格（转码时写成"片源 → 送出"）、进度、远端片源的走法。 */
function streamInfo(session: PlaybackSession): string {
  const parts: string[] = []
  const source = picture(session.source)
  const sent = picture(session.video)
  if (source) parts.push(session.mode === 'video' && sent && sent !== source ? `${source} → ${sent}` : source)
  if (session.audio?.codec) {
    const track = [codecLabel(session.audio.codec), channelLabel(session.audio.channels)]
      .filter(Boolean)
      .join(' ')
    const recoded = session.mode !== 'direct' && session.mode !== 'remux' && session.audio.codec !== 'aac'
    parts.push(recoded ? `${track} → AAC` : track)
  }
  if (session.live) parts.push(t('c.play.live'))
  else if (session.durationMs)
    parts.push(`${clock(session.positionMs / 1000)} / ${clock(session.durationMs / 1000)}`)
  if (session.remote) parts.push(t(session.proxied ? 'c.play.proxied' : 'c.play.sourceDirect'))
  if (session.paused) parts.push(t('c.play.paused'))
  return parts.join('　')
}

function played(session: PlaybackSession): number {
  if (session.live) return 100
  if (!session.durationMs) return 0
  return Math.min(100, Math.max(0, (session.positionMs / session.durationMs) * 100))
}

const stopping = shallowRef<PlaybackSession>()
const stopOpen = ref(false)
const stopBusy = ref(false)

function askStop(session: PlaybackSession) {
  stopping.value = session
  stopOpen.value = true
}

async function stop() {
  const session = stopping.value
  if (!session || stopBusy.value) return
  stopBusy.value = true
  try {
    await endPlayback(session.id)
    toast(t('c.play.stopped'))
  } catch (reason) {
    // 对方刚好自己停了：结果一样，换一句说明。
    toast(reason instanceof ApiError && reason.status === 404 ? t('c.play.gone') : errorText(reason), 'warn')
  } finally {
    stopBusy.value = false
    stopOpen.value = false
    void poll()
  }
}

// ── 服务器

interface Gauge {
  label: string
  value: string
  line: string
  area: string
}

/** 把一串采样画成折线：最新的一点贴在右边，采样不满时左边留空。 */
function spark(values: (number | undefined)[], max: number): { line: string; area: string } {
  const slots = 59
  const offset = slots - (values.length - 1)
  const points: string[] = []
  let first = ''
  values.forEach((value, index) => {
    if (value === undefined) return
    const x = (((offset + index) / slots) * 200).toFixed(1)
    const y = (56 - Math.min(1, max > 0 ? value / max : 0) * 50).toFixed(1)
    if (!first) first = x
    points.push(`${x} ${y}`)
  })
  if (points.length < 2) return { line: '', area: '' }
  const line = 'M' + points.join('L')
  return { line, area: `${line}L200 60L${first} 60Z` }
}

const gauges = computed<Gauge[]>(() => {
  const system = live.value?.system
  const samples = (system?.samples ?? []).slice(-60)
  const last = samples[samples.length - 1]
  const upload = samples.map((sample) => sample.uploadBps)
  // 上行没有固定的上限：按这段时间里的最大值定刻度，起码 1 Mbps，免得一点点流量画成满格。
  const peak = Math.max(1_000_000, ...upload.map((value) => value ?? 0))
  let uploadValue = '—'
  if (last?.uploadBps !== undefined)
    uploadValue = last.uploadBps < 500 ? '0 kbps' : formatBitrate(last.uploadBps)
  return [
    {
      label: t('c.srv.cpu'),
      value: last?.cpu === undefined ? '—' : `${Math.round(last.cpu)}%`,
      ...spark(
        samples.map((sample) => sample.cpu),
        100,
      ),
    },
    {
      label: t('c.srv.memory'),
      value: last?.memoryUsed === undefined ? '—' : sizeLabel(last.memoryUsed),
      ...spark(
        samples.map((sample) => sample.memoryUsed),
        system?.memoryTotal ?? 0,
      ),
    },
    {
      label: t('c.srv.upload'),
      value: uploadValue,
      ...spark(upload, peak),
    },
  ]
})

const cache = computed(() => {
  const stat = live.value?.transcode
  if (!stat) return { text: '—', percent: 0 }
  return {
    text: `${sizeLabel(stat.cacheBytes)} / ${sizeLabel(stat.cacheLimitBytes)}`,
    percent: stat.cacheLimitBytes > 0 ? Math.min(100, (stat.cacheBytes / stat.cacheLimitBytes) * 100) : 0,
  }
})

const jobs = computed(() => {
  const stat = live.value?.transcode
  if (!stat) return { text: '—', percent: 0 }
  if (!stat.available) return { text: t('c.srv.noFfmpeg'), percent: 0 }
  return {
    text: `${stat.video} / ${stat.videoLimit}　${t(`c.srv.hw.${stat.hardware}` as MessageKey)}`,
    percent: stat.videoLimit > 0 ? Math.min(100, (stat.video / stat.videoLimit) * 100) : 0,
  }
})

// ── 媒体扫描

interface ScanRow {
  library: Library
  scan: Pick<LibraryScanState, 'state' | 'progress' | 'lastScanAt'>
  percent: number | null | undefined
}

const scans = computed<ScanRow[]>(() => {
  const current = new Map((live.value?.scans ?? []).map((scan) => [scan.libraryId, scan]))
  return (overview.value?.libraries ?? []).map((library) => {
    const liveScan = current.get(library.id)
    const scan = liveScan
      ? {
          state: liveScan.state,
          progress: liveScan.progress,
          lastScanAt: liveScan.lastScanAt ?? library.lastScanAt,
        }
      : { state: library.scanState, progress: library.progress, lastScanAt: library.lastScanAt }
    return { library, scan, percent: scanPercent(scan) }
  })
})
const anyScanning = computed(() => scans.value.some((row) => row.scan.state !== 'idle'))
const startingAll = ref(false)

async function startScan(row: ScanRow) {
  try {
    await scanLibrary(row.library.id)
    toast(t('c.scan.started', { name: row.library.name }))
  } catch (reason) {
    toast(errorText(reason), 'warn')
  }
  void poll()
}

async function startScanAll() {
  if (startingAll.value) return
  startingAll.value = true
  try {
    await scanAll()
    toast(t('c.ov.scanAllStarted'))
  } catch (reason) {
    toast(errorText(reason), 'warn')
  } finally {
    startingAll.value = false
  }
  void poll()
}

// ── 自动维护

const tasks = computed<TaskState[]>(() => live.value?.tasks ?? overview.value?.tasks ?? [])
/** 管理员在这一页亲手启动的任务：执行完时告诉他结果。 */
const started = new Set<TaskName>()

function announce(states: TaskState[]) {
  for (const task of states) {
    if (task.running || !started.has(task.name)) continue
    started.delete(task.name)
    const name = taskName(task.name)
    if (task.lastStatus === 'failed') toast(t('c.task.failed', { name }), 'warn')
    else toast(t('c.task.finished', { name }))
  }
}

async function run(task: TaskState) {
  const name = taskName(task.name)
  try {
    await runTask(task.name)
    started.add(task.name)
    toast(t('c.task.started', { name }))
  } catch (reason) {
    toast(
      reason instanceof ApiError && reason.code === 'conflict'
        ? t('c.task.busy', { name })
        : errorText(reason),
      'warn',
    )
  }
  void poll()
}
</script>

<template>
  <ConsolePage :title="t('c.ov.title')" :subtitle="subtitle">
    <template #actions>
      <Btn
        v-if="overview?.libraries.length"
        variant="solid"
        size="sm"
        icon="refresh"
        :icon-size="16"
        :busy="startingAll || anyScanning"
        @click="startScanAll"
      >
        {{ t('c.ov.scanAll') }}
      </Btn>
    </template>

    <ErrorState v-if="error && !overview" :busy="loading" @retry="load" />

    <div v-else-if="overview" class="board reveal">
      <Banner v-if="live?.dataDiskLow" tone="bad" icon="database">{{ t('c.ov.dataDiskLow') }}</Banner>
      <Banner v-if="live?.cacheDiskLow" tone="warn" icon="database">{{ t('c.ov.cacheDiskLow') }}</Banner>
      <Banner v-if="live && !live.transcode.available" tone="warn">{{ t('c.ov.ffmpegMissing') }}</Banner>
      <section class="mod bare" :style="{ '--i': 0 }">
        <div class="stats">
          <div v-for="stat in stats" :key="stat.icon" class="stat">
            <span class="stat-ic"><Icon :name="stat.icon" :size="20" /></span>
            <b>{{ stat.value }}</b>
            <span>{{ stat.label }}</span>
          </div>
        </div>
      </section>

      <section class="mod s7" :style="{ '--i': 1 }">
        <div class="mod-h">
          <h2>{{ t('c.play.title') }}</h2>
          <span v-if="sessions.length" class="live">{{ tn('c.play.count', sessions.length) }}</span>
        </div>
        <div v-if="sessions.length" class="sess">
          <div v-for="session in sessions" :key="session.id" class="ses">
            <Art :src="session.poster" :title="session.title" :max="160" sizes="52px" bare />
            <div class="ses-m">
              <div class="ses-t">
                <b
                  >{{ session.title }}<i v-if="session.subtitle">{{ session.subtitle }}</i></b
                >
                <Tag :tone="modeTones[session.mode]">{{ t(`c.mode.${session.mode}`) }}</Tag>
              </div>
              <div class="ses-s">{{ who(session) }}</div>
              <div class="bar"><i :style="{ width: played(session) + '%' }" /></div>
              <div class="ses-s dim">{{ streamInfo(session) }}</div>
            </div>
            <IconBtn
              icon="x"
              :icon-size="18"
              :label="t('c.play.stopA', { user: viewer(session) })"
              @click="askStop(session)"
            />
          </div>
        </div>
        <p v-else class="mod-empty">{{ t('c.play.empty') }}</p>
      </section>

      <section class="mod s5" :style="{ '--i': 2 }">
        <div class="mod-h">
          <h2>{{ t('c.srv.title') }}</h2>
        </div>
        <div class="gauges">
          <div v-for="gauge in gauges" :key="gauge.label" class="gauge">
            <div class="gauge-h">
              <span>{{ gauge.label }}</span><b>{{ gauge.value }}</b>
            </div>
            <svg class="spark" viewBox="0 0 200 60" preserveAspectRatio="none" aria-hidden="true">
              <path v-if="gauge.area" class="spark-a" :d="gauge.area" />
              <path v-if="gauge.line" class="spark-l" :d="gauge.line" />
            </svg>
          </div>
        </div>
        <div class="meter-row">
          <div>
            <span>{{ t('c.srv.cache') }}</span><b>{{ cache.text }}</b>
          </div>
          <div class="bar"><i :style="{ width: cache.percent + '%' }" /></div>
        </div>
        <div class="meter-row">
          <div>
            <span>{{ t('c.srv.jobs') }}</span><b>{{ jobs.text }}</b>
          </div>
          <div class="bar"><i :style="{ width: jobs.percent + '%' }" /></div>
        </div>
      </section>

      <section class="mod s4" :style="{ '--i': 3 }">
        <div class="mod-h">
          <h2>{{ t('c.scan.title') }}</h2>
        </div>
        <div v-if="scans.length" class="list">
          <div v-for="row in scans" :key="row.library.id" class="li">
            <span class="li-ic"><Icon :name="kindIcons[row.library.kind]" :size="18" /></span>
            <div>
              <b>{{ row.library.name }}</b><span>{{ scanText(row.scan, now) }}</span>
            </div>
            <em>{{ row.library.itemCount }}</em>
            <IconBtn
              icon="refresh"
              :icon-size="16"
              :class="{
                busy: row.scan.state === 'scanning' || row.scan.progress?.scrape?.state === 'running',
              }"
              :label="t('c.scan.run', { name: row.library.name })"
              :disabled="row.scan.state !== 'idle'"
              @click="startScan(row)"
            />
            <div
              v-if="row.percent !== undefined"
              class="bar scanbar"
              :class="{ unknown: row.percent === null }"
            >
              <i :style="row.percent === null ? undefined : { width: row.percent + '%' }" />
            </div>
          </div>
        </div>
        <template v-else>
          <p class="mod-empty">{{ t('c.scan.empty') }}</p>
          <Btn size="sm" icon="plus" :icon-size="16" :to="{ name: 'console-libraries', query: { new: '1' } }">
            {{ t('c.scan.add') }}
          </Btn>
        </template>
      </section>

      <section class="mod s4" :style="{ '--i': 4 }">
        <div class="mod-h">
          <h2>{{ t('c.task.title') }}</h2>
        </div>
        <div class="list">
          <div v-for="task in tasks" :key="task.name" class="li">
            <span class="dot" :class="taskTone(task)" />
            <div>
              <b>{{ taskName(task.name) }}</b>
              <span>{{ taskPlan(task, now) }}</span>
              <span>{{ taskResult(task, now) }}</span>
            </div>
            <IconBtn
              :icon="task.running ? 'refresh' : 'play'"
              :icon-size="16"
              :class="{ busy: task.running }"
              :label="t('c.task.runA', { name: taskName(task.name) })"
              :disabled="task.running"
              @click="run(task)"
            />
          </div>
        </div>
      </section>

      <section class="mod s4" :style="{ '--i': 5 }">
        <div class="mod-h">
          <h2>{{ t('c.act.title') }}</h2>
          <RouterLink class="mod-link" to="/console/activity">{{ t('c.act.viewAll') }}</RouterLink>
        </div>
        <div v-if="overview.activity.length" class="list">
          <div v-for="entry in overview.activity" :key="entry.id" class="li wrap">
            <span class="li-ic" :class="{ warn: entry.level === 'warn', bad: entry.level === 'error' }">
              <Icon :name="activityIcon(entry)" :size="16" />
            </span>
            <div>
              <b>{{ activityText(entry) }}</b><span>{{ pastLabel(entry.at, now) }}</span>
            </div>
          </div>
        </div>
        <p v-else class="mod-empty">{{ t('c.act.empty') }}</p>
      </section>

      <section class="mod" :style="{ '--i': 6 }">
        <div class="mod-h">
          <h2>{{ t('c.recent.title') }}</h2>
        </div>
        <div v-if="overview.recent.length" class="strip">
          <RouterLink v-for="item in overview.recent" :key="item.id" class="strip-i" :to="`/item/${item.id}`">
            <Art :src="item.poster" :title="item.title" :max="320" sizes="132px" />
            <b>{{ item.title }}</b><span>{{ item.libraryName }}</span>
          </RouterLink>
        </div>
        <p v-else class="mod-empty">{{ t('c.recent.empty') }}</p>
      </section>
    </div>

    <div v-else class="board" aria-busy="true">
      <div class="mod bare">
        <div class="stats">
          <div v-for="n in 4" :key="n" class="stat">
            <div class="sk sk-line short" />
            <div class="sk sk-line" />
          </div>
        </div>
      </div>
      <div class="mod s7">
        <div class="sk sk-line short" />
        <div class="sk sk-line" />
        <div class="sk sk-line" />
      </div>
      <div class="mod s5">
        <div class="sk sk-line short" />
        <div class="sk sk-line" />
        <div class="sk sk-line" />
      </div>
    </div>

    <Confirm
      v-model:open="stopOpen"
      :title="t('c.play.stopT')"
      :message="stopping ? t('c.play.stopD', { user: viewer(stopping), title: stopping.title }) : undefined"
      :confirm-label="t('c.play.stop')"
      danger
      :busy="stopBusy"
      @confirm="stop"
    />
  </ConsolePage>
</template>

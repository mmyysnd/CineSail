<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '@/api/client'
import {
  beaconProgress,
  localSourceStatus,
  reportProgress,
  startPlayback,
  stopPlayback,
  streamStatus,
  switchPlayback,
} from '@/api/playback'
import type { PlaybackChoice, PlaybackInfo, PlaybackProgress, PlaybackSubtitle } from '@/api/types'
import Icon from '@/components/base/Icon.vue'
import IconBtn from '@/components/base/IconBtn.vue'
import { toast } from '@/components/base/toast'
import CsPlayer from '@/components/player/CsPlayer.vue'
import { watchForSource } from '@/components/player/sourceRecovery'
import type { PlayerSource, StreamFailure } from '@/components/player/stream'
import { useCapabilities } from '@/composables/useCapabilities'
import { useOnline } from '@/composables/useOnline'
import { t, type MessageKey } from '@/i18n'
import { loadPlugins } from '@/plugins-host'
import { useHomeStore } from '@/stores/home'
import { usePrefsStore } from '@/stores/prefs'
import { useSiteStore } from '@/stores/site'
import { formatDuration } from '@/utils/format'
import { sized } from '@/utils/image'
import { canFallback, clock, localStream, modeLabels, pictureTag, playErrorKey } from '@/utils/playback'
import { parseSubtitleQuery } from '@/utils/subtitles'
import '@/styles/player.css'
import EpisodePanel from './EpisodePanel.vue'
import ErrorLayer from './ErrorLayer.vue'
import SubtitleSearch from './SubtitleSearch.vue'

/** 片尾接下一集前的倒计时（秒）。 */
const NEXT_SECONDS = 10
/** 续播提示显示多久（毫秒）。 */
const RESUME_TIP_MS = 6000

const route = useRoute()
const router = useRouter()
const prefs = usePrefsStore().player
const online = useOnline()
const home = useHomeStore()

const fullscreenRoot = ref<HTMLElement | null>(null)
const player = ref<InstanceType<typeof CsPlayer> | null>(null)
const info = shallowRef<PlaybackInfo | null>(null)
/** 最近一次成功的播放信息：换集、出错时加载层与失败层仍然有标题和背景可用。 */
const last = shallowRef<PlaybackInfo | null>(null)
const loading = ref(true)
const errorCode = ref('')
const retrying = ref(false)
const subtitle = ref('off')
/** 当前打开的业务面板：选集，或者在线搜索字幕。 */
const panel = ref<'' | 'episodes' | 'subtitles'>('')
const resumedAt = ref(0)
const resumeOut = ref(false)
const countdown = ref(0)

let request: AbortController | undefined
let fallbacks = 0
let beat: number | undefined
let ticks = 0
let tipTimer: number | undefined
let countTimer: number | undefined
let ended = false
let sequence = 0
let switching = false
let checkingFailure = false
let changingSource = false
let showResume = false
let savedChoice: PlaybackChoice = {}
let stopSourceCheck: (() => void) | undefined
let resumePaused = false

const itemId = computed(() => {
  const id = Number(route.params.id)
  return Number.isSafeInteger(id) && id > 0 ? id : 0
})

function queryNumber(name: string): number | undefined {
  const raw = route.query[name]
  const text = Array.isArray(raw) ? raw[0] : raw
  return typeof text === 'string' && /^\d+$/.test(text) ? Number(text) : undefined
}

const displayInfo = computed(() => info.value ?? last.value)
const shownItem = computed(() => displayInfo.value?.item)
const title = computed(() => shownItem.value?.title ?? '')
const subtitleLine = computed(() => {
  const current = displayInfo.value
  if (!current) return ''
  if (current.item.subtitle) return current.item.subtitle
  const parts = [current.item.year, current.durationMs ? formatDuration(current.durationMs) : undefined]
  return parts.filter(Boolean).join('　')
})
const backdrop = computed(() => shownItem.value?.art.backdrop ?? shownItem.value?.art.thumb)
const detailPath = computed(() => {
  const item = shownItem.value
  if (item) return `/item/${item.seriesId ?? item.id}`
  return errorCode.value === 'not_found' || !itemId.value ? undefined : `/item/${itemId.value}`
})
const tag = computed(() => pictureTag(info.value?.video))

/** 交给播放器的流。会话结束后仍留着上一份：播放器不拆掉，换集、重试时全屏不退出。 */
const source = shallowRef<PlayerSource | null>(null)

function accept(result: PlaybackInfo, paused: boolean, resume: boolean) {
  const previous = info.value
  info.value = result
  last.value = result
  subtitle.value = result.subtitles.selected
  savedChoice = {
    versionId: result.versionId,
    audioIndex: result.audio.index >= 0 ? result.audio.index : undefined,
    subtitle: subtitle.value,
    quality: result.quality,
  }
  const sameStream =
    previous?.sessionId === result.sessionId &&
    previous.versionId === result.versionId &&
    previous.stream.url === result.stream.url &&
    previous.mode === result.mode
  if (!sameStream) {
    const art = result.item.art.backdrop ?? result.item.art.thumb
    changingSource = true
    showResume = resume && !result.live && result.startMs > 0
    source.value = {
      key: `${result.sessionId}:${++sequence}`,
      url: result.stream.url,
      type: result.stream.type,
      live: result.live,
      startSeconds: result.startMs / 1000,
      paused,
      poster: art ? sized(art, 1920) : undefined,
    }
  }
  if (result.subtitles.dropped) void nextTick(() => player.value?.notice(t('pl.subtitleDropped')))
}

function rememberSubtitle(current: PlaybackInfo, value: string) {
  const selected = current.subtitles.tracks.find((track) => track.ref === value)
  if (value === 'off' || selected?.language) prefs.subtitleLang = selected?.language ?? 'off'
}

// ── 建立播放会话
interface StartOptions {
  startMs?: number
  paused?: boolean
  restore?: boolean
  /** 画面已经在播：重建会话时不再盖上加载层。 */
  quiet?: boolean
}

async function start(options: StartOptions = {}): Promise<boolean> {
  request?.abort()
  const current = new AbortController()
  request = current
  switching = false
  checkingFailure = false
  clearTimers()
  if (!options.quiet) loading.value = true
  errorCode.value = ''
  ended = false
  if (!itemId.value) {
    forgetOther()
    fail('not_found')
    return false
  }
  const requestedSubtitle =
    options.restore && savedChoice.subtitle ? undefined : parseSubtitleQuery(route.query.sub)
  const startQuery = queryNumber('t')
  try {
    const result = await startPlayback(
      {
        itemId: itemId.value,
        versionId: queryNumber('v'),
        subtitle: requestedSubtitle,
        ...(options.restore ? savedChoice : {}),
        startMs: options.startMs ?? (startQuery === undefined ? undefined : startQuery * 1000),
        prefs: { audioLang: prefs.audioLang, subtitleLang: prefs.subtitleLang, quality: prefs.quality },
        caps: await useCapabilities(),
      },
      current.signal,
    )
    if (current.signal.aborted) {
      stopPlayback(result.sessionId, result.startMs)
      return false
    }
    if (requestedSubtitle && !result.subtitles.dropped) {
      rememberSubtitle(result, result.subtitles.selected)
    }
    accept(result, Boolean(options.paused), !options.restore)
    return true
  } catch (error) {
    if (current.signal.aborted) return false
    // 登录已经失效时，全局处理会带去登录页，这里不再叠一层失败提示。
    if (error instanceof ApiError && error.code === 'unauthorized') return false
    forgetOther()
    fail(error instanceof ApiError ? error.code : 'internal')
    return false
  }
}

/** 要播的已经不是上一次那个条目：失败层不再沿用上一个条目的标题、背景和"返回详情"。 */
function forgetOther() {
  if (last.value && last.value.item.id !== itemId.value) last.value = null
}

function fail(code: string) {
  if (info.value?.item.id === itemId.value) {
    resumePaused = (changingSource ? source.value?.paused : player.value?.paused()) ?? false
    resumeAt = positionMs()
  }
  clearTimers()
  player.value?.exitFullscreen()
  endSession()
  player.value?.pause()
  source.value = null
  panel.value = ''
  loading.value = false
  errorCode.value = code
}

function clearTimers() {
  window.clearInterval(beat)
  window.clearTimeout(tipTimer)
  window.clearInterval(countTimer)
  beat = tipTimer = countTimer = undefined
  countdown.value = 0
  resumedAt.value = 0
}

/** 结束当前会话并保存位置。 */
function endSession() {
  const current = info.value
  if (!current) return
  const position = positionMs()
  info.value = null
  stopPlayback(current.sessionId, position)
  // "继续观看"变了：下次进首页重新取。
  home.drop()
}

function positionMs(): number {
  if (info.value?.live) return 0
  if (changingSource) return info.value?.startMs ?? 0
  return Math.max(0, Math.round((player.value?.position() ?? 0) * 1000))
}

// ── 进度
function report(extra: Partial<PlaybackProgress> = {}) {
  const current = info.value
  if (!current || changingSource || switching) return
  const body: PlaybackProgress = {
    positionMs: positionMs(),
    paused: player.value?.paused() ?? true,
    durationMs: current.live ? 0 : Math.round((player.value?.duration() ?? 0) * 1000),
    subtitle: subtitle.value,
    ...extra,
  }
  reportProgress(current.sessionId, body).catch((error: unknown) => {
    if (!(error instanceof ApiError) || info.value !== current || errorCode.value) return
    // 管理员在后台结束了这次播放：停下来并说明原因，不悄悄重建。
    if (error.code === 'session_terminated' || error.code === 'source_missing') return fail(error.code)
    // 会话已经不在了（服务器重启过，或者暂停得太久）：在原位置悄悄重建一个。
    if (error.code === 'not_found') {
      info.value = null
      void start({ startMs: body.positionMs, paused: body.paused, quiet: true, restore: true })
    }
  })
}

function reveal(key: string) {
  // 换集请求期间旧视频仍在，迟到的上一帧不能揭掉新一集的加载层。
  if (info.value && source.value?.key === key) loading.value = false
}

function onReady() {
  const current = info.value
  if (!current) return
  changingSource = false
  if (showResume) {
    showResume = false
    resumedAt.value = current.startMs / 1000
    resumeOut.value = false
    tipTimer = window.setTimeout(() => (resumeOut.value = true), RESUME_TIP_MS)
  }
  window.clearInterval(beat)
  ticks = 0
  const every = Math.max(5, current.heartbeatSec) * 1000
  // 播放时每次都报；暂停时每三次报一次，只为让会话活着。
  beat = window.setInterval(() => {
    ticks++
    if (!player.value?.paused() || ticks % 3 === 0) report()
  }, every)
}

function restart() {
  player.value?.seek(0)
  resumeOut.value = true
}

function onPlay() {
  ended = false
  cancelNext()
}

function onEnded() {
  if (ended) return
  ended = true
  report({ ended: true, paused: true })
  if (!info.value?.item.next) return
  countdown.value = NEXT_SECONDS
  countTimer = window.setInterval(() => {
    countdown.value--
    if (countdown.value <= 0) playNext()
  }, 1000)
}

function cancelNext() {
  window.clearInterval(countTimer)
  countTimer = undefined
  countdown.value = 0
}

function playNext() {
  const next = info.value?.item.next
  cancelNext()
  if (next) void router.replace(`/play/${next.itemId}`)
}

function switchNoticeKey(choice: PlaybackChoice): MessageKey {
  if (choice.quality) return 'pl.transcoding'
  if (choice.versionId) return 'pl.switchVersion'
  if (choice.subtitle) return 'pl.switchSubtitle'
  return 'pl.switchAudio'
}

async function choose(choice: PlaybackChoice) {
  const current = info.value
  if (!current || switching) return
  if (
    choice.subtitle &&
    !current.subtitles.burned &&
    (choice.subtitle === 'off' ||
      current.subtitles.tracks.some((track) => track.ref === choice.subtitle && track.url))
  ) {
    subtitle.value = choice.subtitle
    savedChoice.subtitle = choice.subtitle
    rememberSubtitle(current, choice.subtitle)
    report()
    return
  }
  switching = true
  const operation = request
  const paused = changingSource ? !!source.value?.paused : (player.value?.paused() ?? false)
  const position = positionMs()
  if (!choice.failedMode) player.value?.notice(t(switchNoticeKey(choice)))
  try {
    const result = await switchPlayback(
      current.sessionId,
      {
        ...(choice.versionId
          ? { prefs: { audioLang: prefs.audioLang, subtitleLang: prefs.subtitleLang } }
          : { subtitle: subtitle.value }),
        ...choice,
        positionMs: position,
        caps: await useCapabilities(),
      },
      operation?.signal,
    )
    if (info.value !== current || operation?.signal.aborted) return
    if (choice.audioIndex !== undefined) {
      const language = result.audio.tracks.find((track) => track.index === result.audio.index)?.language
      if (language) prefs.audioLang = language
    }
    if (choice.quality) prefs.quality = result.quality
    if (choice.subtitle && !result.subtitles.dropped) rememberSubtitle(result, result.subtitles.selected)
    accept(result, paused, false)
  } catch (error) {
    if (info.value !== current || operation?.signal.aborted) return
    const code = error instanceof ApiError ? error.code : 'internal'
    if (choice.failedMode || code === 'not_found' || code === 'session_terminated') fail(code)
    else player.value?.notice(t(playErrorKey(code)))
  } finally {
    if (operation === request) switching = false
  }
}

function onVolume(volume: number, muted: boolean) {
  prefs.volume = volume
  prefs.muted = muted
}

// ── 播放出错
async function onFailure(failure: StreamFailure) {
  const current = info.value
  if (!current || errorCode.value || checkingFailure || switching) return
  checkingFailure = true
  try {
    const isLocal = localStream(current.stream.url, location.origin)
    let code = failure.code
    if (!code && isLocal && online.value)
      code = (
        await streamStatus(current.sessionId).catch(
          // 被管理员结束的会话查不到状态，原因就在这次失败里。
          (error: unknown): { error?: string } =>
            error instanceof ApiError && error.code === 'session_terminated' ? { error: error.code } : {},
        )
      ).error
    if (info.value !== current) return
    if (code || !online.value) return fail(code ?? 'network')
    const recoverRemote = current.remote && current.mode === 'direct'
    if (failure.kind === 'network' && !recoverRemote) return fail('network')
    if (!canFallback(current.mode, fallbacks)) return fail('media_error')
    fallbacks++
    await choose({ failedMode: current.mode })
  } finally {
    checkingFailure = false
  }
}

/** 断网时停在哪里；网络回来后从这里接着放。 */
let resumeAt: number | undefined

async function retry(automatic = false) {
  if (retrying.value) return
  retrying.value = true
  fallbacks = 0
  const at = resumeAt
  const ok = await start({ startMs: at, restore: true, paused: automatic && resumePaused })
  retrying.value = false
  if (ok) resumeAt = undefined
  else if (errorCode.value && !automatic) toast(t('pl.stillFail'), 'warn')
}

function syncSourceCheck() {
  stopSourceCheck?.()
  stopSourceCheck = undefined
  if (errorCode.value !== 'source_missing' || !online.value || document.visibilityState !== 'visible') return
  const id = itemId.value
  const version = savedChoice.versionId ?? queryNumber('v')
  stopSourceCheck = watchForSource(
    async (signal) => (await localSourceStatus(id, version, signal)).ready,
    () => void retry(true),
    (error) => {
      if (
        !(error instanceof ApiError) ||
        (error.status !== 404 && error.status !== 401 && error.status !== 403)
      )
        return false
      fail(error.code)
      return true
    },
  )
}

watch([errorCode, online, itemId], syncSourceCheck, { flush: 'sync' })

watch(online, (now) => {
  if (now && errorCode.value === 'network' && !retrying.value) void retry(true)
})

// ── 离开
function back() {
  // 从站内别的页面进来的，回到那一页；直接打开播放地址的，去详情页。
  if (window.history.state?.back) router.back()
  else void router.replace(detailPath.value ?? '/')
}

function togglePanel(name: 'episodes' | 'subtitles') {
  panel.value = panel.value === name ? '' : name
}

/** 在线搜到的字幕下载好了：加进字幕列表并选中它。 */
function onSubtitleAdded(track: PlaybackSubtitle) {
  const current = info.value
  if (!current) return
  info.value = {
    ...current,
    subtitles: {
      ...current.subtitles,
      tracks: [...current.subtitles.tracks.filter((entry) => entry.ref !== track.ref), track],
    },
  }
  void choose({ subtitle: track.ref })
}

function onEscape() {
  if (panel.value) panel.value = ''
  else back()
}

function onHidden() {
  syncSourceCheck()
  const current = info.value
  if (document.visibilityState !== 'hidden' || !current || changingSource || switching) return
  beaconProgress(current.sessionId, {
    positionMs: positionMs(),
    paused: player.value?.paused() ?? true,
    subtitle: subtitle.value,
  })
}

function onPageHide() {
  stopSourceCheck?.()
  endSession()
}

// 换了一集（下一集、选集）：同一个播放器接着用，全屏不退出。
watch(
  () => route.params.id,
  () => {
    if (route.name !== 'play') return
    panel.value = ''
    fallbacks = 0
    resumeAt = undefined
    resumePaused = false
    endSession()
    player.value?.pause()
    savedChoice = {}
    void start()
  },
)

onMounted(() => {
  document.addEventListener('visibilitychange', onHidden)
  window.addEventListener('pagehide', onPageHide)
  // 插件的浏览器端代码只在播放器里加载；加载不到不影响播放。
  loadPlugins(useSiteStore().plugins)
  void start()
})
onBeforeUnmount(() => {
  stopSourceCheck?.()
  document.removeEventListener('visibilitychange', onHidden)
  window.removeEventListener('pagehide', onPageHide)
  request?.abort()
  clearTimers()
  endSession()
})
</script>

<template>
  <div ref="fullscreenRoot" class="pl" data-theme="dark">
    <CsPlayer
      v-if="source && displayInfo && !errorCode"
      ref="player"
      v-model:seek-step="prefs.seekStep"
      :fullscreen-root="fullscreenRoot"
      :panel-open="!!panel"
      :source="source"
      :info="displayInfo"
      :subtitle="subtitle"
      :has-next="Boolean(info?.item.next)"
      :has-episodes="Boolean(info?.item.seriesId)"
      :volume="prefs.volume"
      :muted="prefs.muted"
      :rate="prefs.rate"
      @ready="onReady"
      @reveal="reveal"
      @failure="onFailure"
      @play="onPlay"
      @pause="report()"
      @seeked="report()"
      @ended="onEnded"
      @choice="choose"
      @volume="onVolume"
      @rate="prefs.rate = $event"
      @next="playNext"
      @episodes="togglePanel('episodes')"
      @subtitle-search="togglePanel('subtitles')"
      @escape="onEscape"
      @close-panel="panel = ''"
    >
      <template #top>
        <IconBtn icon="back" :icon-size="22" :label="t('act.back')" glassy @click="back" />
        <div class="pl-title">
          <b>{{ title }}</b>
          <span>{{ displayInfo.live ? t('pl.live') : subtitleLine }}</span>
        </div>
        <span class="pl-mode">
          <Icon name="bolt" :size="13" />{{ t(modeLabels[displayInfo.mode]) }}<i v-if="tag">{{ tag }}</i>
        </span>
      </template>
      <template #overlay="{ showTip }">
        <div v-if="countdown > 0 && showTip" class="pl-resume glass" role="status">
          <span
            >{{ t('pl.upNextIn', { n: countdown }) }}<em>{{ info?.item.next?.title }}</em></span
          >
          <button type="button" @click="playNext">{{ t('pl.playNow') }}</button>
          <button type="button" @click="cancelNext">{{ t('act.cancel') }}</button>
        </div>
        <div v-else-if="resumedAt > 0 && showTip" class="pl-resume glass" :class="{ out: resumeOut }">
          <span>{{ t('pl.resumed', { t: clock(resumedAt) }) }}</span>
          <button type="button" :tabindex="resumeOut ? -1 : undefined" @click="restart">
            {{ t('pl.restart') }}
          </button>
        </div>
        <EpisodePanel
          v-if="info?.item.seriesId"
          :key="info.item.seriesId"
          :open="panel === 'episodes'"
          :series-id="info.item.seriesId"
          :episode-id="info.item.id"
          :season="info.item.season ?? 1"
          @close="panel = ''"
        />
        <SubtitleSearch
          v-if="info?.subtitleSearch"
          :key="info.sessionId"
          :open="panel === 'subtitles'"
          :session-id="info.sessionId"
          @close="panel = ''"
          @added="onSubtitleAdded"
        />
      </template>
    </CsPlayer>

    <div class="pl-load" :class="{ hide: !loading }" :aria-hidden="!loading">
      <img v-if="backdrop" alt="" :src="sized(backdrop, 480)" />
      <div class="pl-load-in" role="status">
        <div class="spin" />
        <b>{{ title }}</b>
        <span>{{ subtitleLine || t('state.loading') }}</span>
      </div>
    </div>

    <ErrorLayer
      v-if="errorCode"
      :code="errorCode"
      :backdrop="backdrop"
      :detail="detailPath"
      :busy="retrying"
      @retry="retry"
      @back="back"
    />
  </div>
</template>

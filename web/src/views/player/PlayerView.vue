<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '@/api/client'
import { beaconProgress, reportProgress, startPlayback, stopPlayback } from '@/api/playback'
import type { PlaybackInfo, PlaybackProgress, PlayMode } from '@/api/types'
import Icon from '@/components/base/Icon.vue'
import IconBtn from '@/components/base/IconBtn.vue'
import { toast } from '@/components/base/toast'
import CsPlayer, { type PlayerSource, type PlayerSubtitle } from '@/components/player/CsPlayer.vue'
import { useCapabilities } from '@/composables/useCapabilities'
import { useOnline } from '@/composables/useOnline'
import { t } from '@/i18n'
import { useHomeStore } from '@/stores/home'
import { usePrefsStore } from '@/stores/prefs'
import { formatDuration, subtitleLabel } from '@/utils/format'
import { sized } from '@/utils/image'
import { clock, pictureTag } from '@/utils/playback'
import '@/styles/player.css'
import EpisodePanel from './EpisodePanel.vue'
import ErrorLayer from './ErrorLayer.vue'

/** 浏览器报告解码或格式错误时，最多自动换一种方式重试几次。 */
const MAX_FALLBACKS = 2
/** 片尾接下一集前的倒计时（秒）。 */
const NEXT_SECONDS = 10
/** 续播提示显示多久（毫秒）。 */
const RESUME_TIP_MS = 6000

const route = useRoute()
const router = useRouter()
const prefs = usePrefsStore().player
const online = useOnline()
const home = useHomeStore()

const player = ref<InstanceType<typeof CsPlayer> | null>(null)
const info = shallowRef<PlaybackInfo | null>(null)
/** 最近一次成功的播放信息：换集、出错时加载层与失败层仍然有标题和背景可用。 */
const last = shallowRef<PlaybackInfo | null>(null)
const loading = ref(true)
const errorCode = ref('')
const retrying = ref(false)
const subtitle = ref('off')
const panel = ref(false)
const resumedAt = ref(0)
const resumeOut = ref(false)
const countdown = ref(0)

let request: AbortController | undefined
let fallbacks = 0
let beat: number | undefined
let ticks = 0
let tipTimer: number | undefined
let loadTimer: number | undefined
let countTimer: number | undefined
let ended = false

const itemId = computed(() => {
  const id = Number(route.params.id)
  return Number.isSafeInteger(id) && id > 0 ? id : 0
})

function queryNumber(name: string): number | undefined {
  const raw = route.query[name]
  const text = Array.isArray(raw) ? raw[0] : raw
  return typeof text === 'string' && /^\d+$/.test(text) ? Number(text) : undefined
}

const shownItem = computed(() => (info.value ?? last.value)?.item)
const title = computed(() => shownItem.value?.title ?? '')
const subtitleLine = computed(() => {
  const current = info.value ?? last.value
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
const subtitles = computed<PlayerSubtitle[]>(() =>
  (info.value?.subtitles.tracks ?? [])
    .filter((track) => track.url)
    .map((track) => ({ ref: track.ref, label: subtitleLabel(track), url: track.url! })),
)

// ── 建立播放会话
interface StartOptions {
  startMs?: number
  failedMode?: PlayMode
  /** 画面已经在播：重建会话时不再盖上加载层。 */
  quiet?: boolean
}

async function start(options: StartOptions = {}): Promise<boolean> {
  request?.abort()
  const current = new AbortController()
  request = current
  clearTimers()
  if (!options.quiet) loading.value = true
  errorCode.value = ''
  ended = false
  if (!itemId.value) {
    forgetOther()
    fail('not_found')
    return false
  }
  try {
    const result = await startPlayback(
      {
        itemId: itemId.value,
        versionId: queryNumber('v'),
        startMs: options.startMs ?? (queryNumber('t') === undefined ? undefined : queryNumber('t')! * 1000),
        failedMode: options.failedMode,
        prefs: { audioLang: prefs.audioLang, subtitleLang: prefs.subtitleLang },
        caps: useCapabilities(),
      },
      current.signal,
    )
    if (current.signal.aborted) {
      stopPlayback(result.sessionId, result.startMs)
      return false
    }
    subtitle.value = result.subtitles.selected
    info.value = result
    last.value = result
    const art = result.item.art.backdrop ?? result.item.art.thumb
    source.value = {
      key: result.sessionId,
      url: result.stream.url,
      startSeconds: result.startMs / 1000,
      poster: art ? sized(art, 1920) : undefined,
    }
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
  clearTimers()
  endSession()
  player.value?.exitFullscreen()
  player.value?.pause()
  panel.value = false
  loading.value = false
  errorCode.value = code
}

function clearTimers() {
  window.clearInterval(beat)
  window.clearTimeout(tipTimer)
  window.clearTimeout(loadTimer)
  window.clearInterval(countTimer)
  beat = tipTimer = loadTimer = countTimer = undefined
  countdown.value = 0
  resumedAt.value = 0
}

/** 结束当前会话并保存位置。 */
function endSession() {
  const current = info.value
  if (!current) return
  info.value = null
  stopPlayback(current.sessionId, positionMs())
  // "继续观看"变了：下次进首页重新取。
  home.drop()
}

function positionMs(): number {
  return Math.max(0, Math.round((player.value?.position() ?? 0) * 1000))
}

// ── 进度
function report(extra: Partial<PlaybackProgress> = {}) {
  const current = info.value
  if (!current || current.live) return
  const body: PlaybackProgress = {
    positionMs: positionMs(),
    paused: player.value?.paused() ?? true,
    durationMs: Math.round((player.value?.duration() ?? 0) * 1000),
    subtitle: subtitle.value,
    ...extra,
  }
  reportProgress(current.sessionId, body).catch((error: unknown) => {
    // 会话已经不在了（服务器重启过，或者暂停得太久）：在原位置悄悄重建一个。
    if (
      error instanceof ApiError &&
      error.code === 'not_found' &&
      info.value === current &&
      !errorCode.value
    ) {
      info.value = null
      void start({ startMs: body.positionMs, quiet: true })
    }
  })
}

function onReady() {
  const current = info.value
  if (!current) return
  // 画面出来后再让加载层淡出，免得先闪一下黑。
  loadTimer = window.setTimeout(() => (loading.value = false), 500)
  if (current.startMs > 0 && !resumedAt.value) {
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

function onSubtitle(ref: string) {
  subtitle.value = ref
  const track = info.value?.subtitles.tracks.find((s) => s.ref === ref)
  prefs.subtitleLang = track ? (track.language ?? prefs.subtitleLang) : 'off'
  report()
}

function onVolume(volume: number, muted: boolean) {
  prefs.volume = volume
  prefs.muted = muted
}

// ── 播放出错
async function onFailure(code: number) {
  const current = info.value
  if (!current || errorCode.value) return
  const at = positionMs() || current.startMs
  // 网络断了：不是片源的问题，等网络回来接着放。
  if (!online.value || code === 2) {
    fail('network')
    resumeAt = at
    return
  }
  if (fallbacks >= MAX_FALLBACKS) {
    fail('media_error')
    return
  }
  // 浏览器放不了：告诉服务器这种方式失败了，让它换一种；换不了时它会给出准确的原因。
  fallbacks++
  info.value = null
  stopPlayback(current.sessionId, at)
  loading.value = true
  await start({ startMs: at, failedMode: current.mode })
}

/** 断网时停在哪里；网络回来后从这里接着放。 */
let resumeAt: number | undefined

async function retry() {
  retrying.value = true
  fallbacks = 0
  const at = resumeAt
  const ok = await start({ startMs: at })
  retrying.value = false
  if (ok) resumeAt = undefined
  else if (errorCode.value) toast(t('pl.stillFail'), 'warn')
}

watch(online, (now) => {
  if (now && errorCode.value === 'network' && !retrying.value) void retry()
})

// ── 离开
function back() {
  // 从站内别的页面进来的，回到那一页；直接打开播放地址的，去详情页。
  if (window.history.state?.back) router.back()
  else void router.replace(detailPath.value ?? '/')
}

function onEscape() {
  if (panel.value) panel.value = false
  else back()
}

function onHidden() {
  const current = info.value
  if (document.visibilityState !== 'hidden' || !current || current.live) return
  beaconProgress(current.sessionId, {
    positionMs: positionMs(),
    paused: player.value?.paused() ?? true,
    subtitle: subtitle.value,
  })
}

function onPageHide() {
  endSession()
}

// 换了一集（下一集、选集）：同一个播放器接着用，全屏不退出。
watch(
  () => route.params.id,
  () => {
    if (route.name !== 'play') return
    panel.value = false
    fallbacks = 0
    resumeAt = undefined
    endSession()
    void start()
  },
)

onMounted(() => {
  document.addEventListener('visibilitychange', onHidden)
  window.addEventListener('pagehide', onPageHide)
  void start()
})
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', onHidden)
  window.removeEventListener('pagehide', onPageHide)
  request?.abort()
  clearTimers()
  endSession()
})
</script>

<template>
  <div class="pl" data-theme="dark">
    <CsPlayer
      v-if="source"
      ref="player"
      :source="source"
      :subtitles="subtitles"
      :subtitle="subtitle"
      :has-next="Boolean(info?.item.next)"
      :has-episodes="Boolean(info?.item.seriesId)"
      :volume="prefs.volume"
      :muted="prefs.muted"
      :rate="prefs.rate"
      @ready="onReady"
      @failure="onFailure"
      @play="onPlay"
      @pause="report()"
      @seeked="report()"
      @ended="onEnded"
      @subtitle="onSubtitle"
      @volume="onVolume"
      @rate="prefs.rate = $event"
      @next="playNext"
      @episodes="panel = !panel"
      @escape="onEscape"
    >
      <template #top>
        <div class="pl-top">
          <IconBtn icon="back" :icon-size="22" :label="t('act.back')" glassy @click="back" />
          <div class="pl-title">
            <b>{{ title }}</b>
            <span>{{ subtitleLine }}</span>
          </div>
          <span class="pl-mode">
            <Icon name="bolt" :size="13" />{{ t('pl.direct') }}<i v-if="tag">{{ tag }}</i>
          </span>
        </div>
      </template>
      <template #overlay>
        <div v-if="countdown > 0" class="pl-resume glass" role="status">
          <span
            >{{ t('pl.upNextIn', { n: countdown }) }}<em>{{ info?.item.next?.title }}</em></span
          >
          <button type="button" @click="playNext">{{ t('pl.playNow') }}</button>
          <button type="button" @click="cancelNext">{{ t('act.cancel') }}</button>
        </div>
        <div v-else-if="resumedAt > 0" class="pl-resume glass" :class="{ out: resumeOut }">
          <span>{{ t('pl.resumed', { t: clock(resumedAt) }) }}</span>
          <button type="button" :tabindex="resumeOut ? -1 : undefined" @click="restart">
            {{ t('pl.restart') }}
          </button>
        </div>
        <EpisodePanel
          v-if="info?.item.seriesId"
          :open="panel"
          :series-id="info.item.seriesId"
          :episode-id="info.item.id"
          :season="info.item.season ?? 1"
          @close="panel = false"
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

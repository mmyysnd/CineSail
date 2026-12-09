<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '@/api/client'
import { fetchEpisodes, fetchItem, fetchRelated } from '@/api/library'
import type { Episode, ItemCard, ItemDetail } from '@/api/types'
import Btn from '@/components/base/Btn.vue'
import IconBtn from '@/components/base/IconBtn.vue'
import Art from '@/components/media/Art.vue'
import CastStrip from '@/components/media/CastStrip.vue'
import EpisodeList from '@/components/media/EpisodeList.vue'
import ErrorState from '@/components/media/ErrorState.vue'
import FavButton from '@/components/media/FavButton.vue'
import ItemMeta from '@/components/media/ItemMeta.vue'
import MediaInfo from '@/components/media/MediaInfo.vue'
import Poster from '@/components/media/Poster.vue'
import Scroller from '@/components/media/Scroller.vue'
import WideCard from '@/components/media/WideCard.vue'
import { useItemActions } from '@/composables/useItemActions'
import { useOnline } from '@/composables/useOnline'
import { t } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useShellStore } from '@/stores/shell'
import { useSiteStore } from '@/stores/site'
import { progressPercent } from '@/utils/format'
import { SIZES } from '@/utils/image'
import { defaultVersion } from '@/utils/subtitles'
import NotFound from './NotFound.vue'

const route = useRoute()
const router = useRouter()
const site = useSiteStore()
const auth = useAuthStore()
const shell = useShellStore()
const online = useOnline()
const { togglePlayed } = useItemActions()

// 换一个条目时整个页面重新创建，所以编号在这里取一次就够了。
const ownPath = route.path
const id = Number(route.params.id)
const valid = Number.isSafeInteger(id) && id > 0

/** 条目详情。用深层响应，收藏和已看改了以后按钮立刻跟着变。 */
const item = ref<ItemDetail | null>(null)
/** 条目不存在，或当前访问者看不到它：两种情况显示同一个"不存在"。 */
const missing = ref(!valid)
const failure = shallowRef<unknown>(null)
const loading = ref(false)
const related = shallowRef<ItemCard[]>([])
let request: AbortController | undefined

async function load() {
  request?.abort()
  const current = new AbortController()
  request = current
  loading.value = true
  failure.value = null
  // 相似内容与详情同时取；取不到就不显示这一行，不影响页面。
  fetchRelated(id, current.signal)
    .then((list) => {
      if (!current.signal.aborted) related.value = list
    })
    .catch(() => undefined)
  try {
    const data = await fetchItem(id, current.signal)
    if (current.signal.aborted) return
    // 季和分集没有自己的页面：去所属的剧集，停在对应的那一季（那一集）上。
    if ((data.type === 'season' || data.type === 'episode') && data.series) {
      await router.replace({
        path: `/item/${data.series.id}`,
        query: { season: String(data.series.season) },
        hash: data.type === 'episode' ? `#ep-${data.id}` : '',
      })
      return
    }
    item.value = data
  } catch (error) {
    if (current.signal.aborted) return
    if (error instanceof ApiError && error.code === 'not_found') missing.value = true
    else failure.value = error
  } finally {
    if (request === current) loading.value = false
  }
}

const libraryName = computed(() => site.libraries.find((l) => l.id === item.value?.libraryId)?.name ?? '')

// ── 顶部的图
/** 背景图。没有时退而用缩略图或海报，虚化后当作氛围底。 */
const backdrop = computed(() => item.value?.art.backdrop)
const ambient = computed(() =>
  backdrop.value ? undefined : (item.value?.art.thumb ?? item.value?.art.poster),
)
const background = computed(() => backdrop.value ?? ambient.value)
/** 海报的位置放什么：有海报放海报；没有海报的普通视频放 16:9 的缩略图。 */
const cover = computed<{ src?: string; shape: 'poster' | 'wide' }>(() => {
  const art = item.value?.art
  if (art?.poster) return { src: art.poster, shape: 'poster' }
  if (art?.thumb || item.value?.type === 'video') return { src: art?.thumb, shape: 'wide' }
  return { shape: 'poster' }
})

watch(
  item,
  (now) => {
    // 顶部有图时导航栏在滚动前保持透明；导航里标出条目所在的分类。
    shell.overImage = Boolean(now && background.value)
    shell.activeLibrary = now?.libraryId ?? null
  },
  { immediate: true },
)

// ── 简介：超过四行时收起，可以展开
const overview = ref<HTMLElement | null>(null)
const expanded = ref(false)
const long = ref(false)
let overviewWatcher: ResizeObserver | undefined

function measureOverview() {
  const el = overview.value
  // 展开以后量不出来有没有被截断，保持原来的判断。
  if (el && !expanded.value) long.value = el.scrollHeight > el.clientHeight + 1
}

watch(overview, (el) => {
  overviewWatcher?.disconnect()
  if (!el) return
  measureOverview()
  if (typeof ResizeObserver === 'function') {
    overviewWatcher = new ResizeObserver(measureOverview)
    overviewWatcher.observe(el)
  }
})

// ── 剧集：季与分集
const seasons = computed(() => item.value?.seasons ?? [])
const season = ref<number>()
/** 取过的季留着，来回切换不重复请求。 */
const episodesBySeason = reactive(new Map<number, Episode[]>())
const episodes = computed(() => (season.value === undefined ? undefined : episodesBySeason.get(season.value)))
const episodesFailed = ref(false)
const episodesBusy = ref(false)
let episodeRequest: AbortController | undefined

function first(value: unknown): string {
  const one: unknown = Array.isArray(value) ? value[0] : value
  return typeof one === 'string' ? one : ''
}

// 地址里写了哪一季就显示哪一季；没写或写得不对，显示第一季（没有正片季时显示特别篇）。
watch(
  [seasons, () => route.query.season],
  ([list, wanted]) => {
    if (route.path !== ownPath || !list.length) return
    // 只认纯数字：没写的时候是空的，直接转成数字会变成 0，正好撞上特别篇的季号。
    const written = first(wanted)
    const asked = /^\d+$/.test(written) ? Number(written) : -1
    season.value = list.some((s) => s.number === asked)
      ? asked
      : (list.find((s) => s.number > 0) ?? list[0])?.number
  },
  { immediate: true },
)

async function loadEpisodes(number: number) {
  episodeRequest?.abort()
  episodeRequest = undefined
  episodesFailed.value = false
  episodesBusy.value = false
  if (episodesBySeason.has(number)) return
  const current = new AbortController()
  episodeRequest = current
  episodesBusy.value = true
  try {
    const list = await fetchEpisodes(id, number, current.signal)
    if (!current.signal.aborted) episodesBySeason.set(number, list)
  } catch {
    if (!current.signal.aborted) episodesFailed.value = true
  } finally {
    if (episodeRequest === current) episodesBusy.value = false
  }
}

watch(season, (number) => {
  if (number !== undefined) void loadEpisodes(number)
})

function pickSeason(number: number) {
  season.value = number
  void router.replace({ query: { ...route.query, season: String(number) } })
}

// 从某一集的链接进来时，分集出来以后滚到那一集。
let jumped = false
watch(episodes, async (list) => {
  if (!list || jumped || !route.hash.startsWith('#ep-')) return
  jumped = true
  await nextTick()
  document.getElementById(route.hash.slice(1))?.scrollIntoView({ block: 'center', behavior: 'instant' })
})

// ── 电影、普通视频：选中的版本与字幕
const version = ref<number>()
const subtitle = ref<string>()

const activeVersion = computed(() => {
  const versions = item.value?.versions
  if (!versions?.length) return undefined
  return versions.find((v) => v.id === version.value) ?? defaultVersion(versions, item.value?.lastVersionId)
})

// ── 播放按钮：有进度时接着放，剧集写明接着放哪一集。
const resume = computed(() => item.value?.resume)
const resuming = computed(() => Boolean(resume.value && resume.value.positionMs > 0))
const playTo = computed(() => {
  const target = resume.value
  if (!target) return undefined
  const query: Record<string, string> = {}
  if (version.value) query.v = String(version.value)
  if (subtitle.value) {
    query.sub = subtitle.value
    // 选了具体字幕轨时一并带上当前版本编号，确保字幕 ref 与版本始终对应。
    if (subtitle.value !== 'off' && !query.v && activeVersion.value) {
      query.v = String(activeVersion.value.id)
    }
  }
  return { path: `/play/${target.itemId}`, query: Object.keys(query).length ? query : undefined }
})
const playLabel = computed(() => {
  if (!resuming.value) return t('act.play')
  const code = /^S(\d+) E(\d+)$/.exec(resume.value?.label ?? '')
  return code ? t('act.resumeEp', { s: code[1]!, e: code[2]! }) : t('act.resume')
})
const minutesLeft = computed(() => {
  const target = resume.value
  if (!target || !resuming.value || target.durationMs <= target.positionMs) return 0
  return Math.max(1, Math.round((target.durationMs - target.positionMs) / 60000))
})

// ── 已看
async function onPlayed() {
  const target = item.value
  if (!target) return
  const now = await togglePlayed(target)
  if (now === null) return
  if (target.user) target.user.positionMs = 0
  if (target.resume) target.resume.positionMs = 0
  if (target.type !== 'series') return
  // 把剧集标成已看或未看，作用于它的全部分集。
  for (const list of episodesBySeason.values()) {
    for (const episode of list) {
      if (!episode.user) continue
      episode.user.played = now
      episode.user.positionMs = 0
    }
  }
}

// 网络恢复后，把没加载出来的部分重新取一次。
watch(online, (now) => {
  if (!now) return
  if (failure.value) void load()
  else if (episodesFailed.value && season.value !== undefined) void loadEpisodes(season.value)
})

onMounted(() => {
  if (valid) void load()
})
onBeforeUnmount(() => {
  request?.abort()
  episodeRequest?.abort()
  overviewWatcher?.disconnect()
  shell.overImage = false
  shell.activeLibrary = null
})
</script>

<template>
  <NotFound v-if="missing" />

  <div v-else-if="failure" class="page">
    <ErrorState :busy="loading" @retry="load" />
  </div>

  <!-- 加载中：与最终布局同形的骨架——海报、标题、几行文字、按钮。 -->
  <div v-else-if="!item" class="detail">
    <p class="sr" role="status">{{ t('state.loading') }}</p>
    <div class="d-main" aria-hidden="true">
      <div class="d-poster"><div class="sk poster dw-poster" /></div>
      <div class="d-info">
        <div class="sk dw-kind" />
        <div class="sk dw-title" />
        <div class="sk dw-line" />
        <div class="sk dw-line short" />
        <div v-if="auth.user" class="sk dw-btn" />
      </div>
    </div>
  </div>

  <article v-else class="detail">
    <div class="d-bg" :class="{ soft: Boolean(ambient) }">
      <Art :src="background" title="" shape="fill" :max="ambient ? 480 : 1920" sizes="100vw" eager bare />
    </div>
    <div class="d-scrim" />
    <div class="d-main on-img">
      <div class="d-poster" :class="{ wide: cover.shape === 'wide' }">
        <Art
          :src="cover.src"
          :title="item.title"
          :sub="item.year"
          :shape="cover.shape"
          :max="780"
          :sizes="cover.shape === 'wide' ? SIZES.detailWide : SIZES.detailPoster"
          eager
        />
      </div>
      <div class="d-info">
        <div class="hero-kind">{{ libraryName }}</div>
        <h1>{{ item.title }}</h1>
        <div v-if="item.originalTitle && item.originalTitle !== item.title" class="d-orig">
          {{ item.originalTitle }}
        </div>
        <ItemMeta :item="item" />
        <div v-if="item.overview" class="d-ov">
          <p ref="overview" :class="{ clamp: !expanded }">{{ item.overview }}</p>
          <button
            v-if="long"
            type="button"
            class="d-more"
            :aria-expanded="expanded"
            @click="expanded = !expanded"
          >
            {{ t(expanded ? 'detail.less' : 'detail.more') }}
          </button>
        </div>
        <div v-if="playTo || auth.user" class="hero-act">
          <Btn v-if="playTo" variant="solid" size="lg" icon="play" :icon-size="20" :to="playTo">
            {{ playLabel }}
          </Btn>
          <FavButton :item="item" />
          <IconBtn
            v-if="item.user"
            icon="check"
            :label="t(item.user.played ? 'act.markUnseen' : 'act.markSeen')"
            :class="{ marked: item.user.played }"
            glassy
            large
            @click="onPlayed"
          />
        </div>
        <div v-if="resume && minutesLeft > 0" class="d-prog">
          <div class="prog"><i :style="{ width: `${progressPercent(resume)}%` }" /></div>
          <span>{{ t('resume.left', { n: minutesLeft }) }}</span>
        </div>
      </div>
    </div>

    <div class="d-body">
      <EpisodeList
        v-if="item.type === 'series' && season !== undefined"
        :seasons="seasons"
        :season="season"
        :episodes="episodes"
        :failed="episodesFailed"
        :busy="episodesBusy"
        @pick="pickSeason"
        @retry="loadEpisodes(season)"
      />
      <MediaInfo
        v-else-if="item.versions?.length"
        v-model:selected="version"
        v-model:subtitle="subtitle"
        :versions="item.versions"
        :path="item.path"
        :last-version-id="item.lastVersionId"
        :last-subtitle="item.lastSubtitle"
      />
      <CastStrip v-if="item.cast.length" :people="item.cast" />
      <Scroller v-if="related.length" :title="t('detail.related')" :wide="item.type === 'video'">
        <template v-for="other in related" :key="other.id">
          <WideCard v-if="item.type === 'video'" :item="other" :to="`/item/${other.id}`" />
          <Poster v-else :item="other" :to="`/item/${other.id}`" />
        </template>
      </Scroller>
    </div>
  </article>
</template>

<style>
/* 背景图、遮罩、主体区叠在同一格里：主体区有多高，背景就铺多高。 */
.detail {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
}
.d-bg,
.d-scrim,
.d-main {
  grid-area: 1 / 1;
}
.d-bg {
  position: relative;
  overflow: hidden;
  background: var(--stage);
}
.d-bg .ph {
  position: absolute;
  inset: 0;
  background: var(--stage);
}
/* 没有背景图、拿缩略图或海报垫底时，虚化成一片氛围色。 */
.d-bg.soft .ph img {
  filter: blur(28px);
  transform: scale(1.2) !important;
}
/* 遮罩比背景多盖出去两像素，原因同首页大图：缩放不是整数倍时底边不露出一条图片细线。
   多出的部分是页面背景色，压在同色的页面上看不出来。 */
.d-scrim {
  --fade-a: 22%;
  --fade-b: 60%;
  z-index: 1;
  margin-bottom: -2px;
  pointer-events: none;
}
.d-main {
  z-index: 2;
  min-width: 0;
  display: flex;
  align-items: flex-end;
  gap: clamp(24px, 3.4vw, 52px);
  min-height: min(84vh, 800px);
  padding: calc(var(--nav-h) + 60px) var(--gutter) var(--d-base);
}
.d-poster {
  width: clamp(180px, 19vw, 280px);
  flex: none;
}
.d-poster.wide {
  width: clamp(260px, 30vw, 440px);
}
.d-poster .ph {
  box-shadow: var(--shadow-poster);
  border-radius: var(--r-l);
}
.d-info {
  flex: 1;
  min-width: 0;
  max-width: 760px;
}
.d-info h1 {
  font-size: clamp(34px, 4.8vw, 68px);
  line-height: 1.08;
  font-weight: 700;
  letter-spacing: 0.02em;
  text-wrap: balance;
}
:lang(en) .d-info h1 {
  letter-spacing: -0.025em;
}
.d-orig {
  margin-top: 8px;
  font-size: var(--fs-17);
  color: var(--text-3);
  font-weight: 500;
}
.d-ov {
  margin-top: 18px;
  font-size: var(--fs-17);
  line-height: 1.65;
  color: var(--text-2);
  max-width: 40em;
}
.d-ov p {
  white-space: pre-line;
}
.d-ov p.clamp {
  display: -webkit-box;
  -webkit-line-clamp: 4;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.d-more {
  margin-top: 6px;
  font-size: var(--fs-15);
  font-weight: 600;
  color: var(--text);
  transition: color var(--t-fast);
}
.d-more:hover {
  color: var(--accent);
}
.d-prog {
  display: flex;
  align-items: center;
  gap: 14px;
  margin-top: 18px;
  font-size: var(--fs-13);
  color: var(--text-2);
  max-width: 360px;
}
.d-prog .prog {
  position: static;
  flex: 1;
  background: var(--d-prog-track);
}
.d-prog .prog i {
  background: var(--d-prog);
}
.d-body {
  position: relative;
  z-index: 2;
  margin-top: calc(-1 * var(--d-lap));
  padding-bottom: 110px;
}
.d-body > .sec:first-child,
.d-body > .row:first-child {
  margin-top: 0;
}
/* 骨架 */
.dw-poster {
  border-radius: var(--r-l);
}
.dw-kind {
  width: 64px;
  height: 14px;
  margin-bottom: 14px;
  border-radius: 6px;
}
.dw-title {
  width: min(460px, 80%);
  height: clamp(38px, 4.8vw, 68px);
  border-radius: var(--r-s);
}
.dw-line {
  width: min(560px, 100%);
  height: 14px;
  margin-top: 24px;
  border-radius: 6px;
}
.dw-line.short {
  width: min(360px, 70%);
  margin-top: 12px;
}
.dw-btn {
  width: 52px;
  height: 52px;
  margin-top: 28px;
  border-radius: 50%;
}
@media (max-width: 820px) {
  .d-main {
    flex-direction: column;
    align-items: center;
    text-align: center;
    min-height: 0;
    padding-top: calc(var(--nav-h) + 30px);
    padding-bottom: var(--d-base);
  }
  .d-poster {
    width: 46vw;
    max-width: 220px;
  }
  .d-poster.wide {
    width: 78vw;
    max-width: 360px;
  }
  /* 窄屏上海报小了，圆角跟着收小，与列表里的海报一致。 */
  .d-poster .ph,
  .dw-poster {
    border-radius: var(--r-s);
  }
  .d-info {
    max-width: none;
    width: 100%;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    justify-items: center;
  }
  /* 手机上背景图一律虚化，只作氛围，主体是海报。 */
  .d-bg .ph img {
    filter: blur(18px);
    transform: scale(1.2) !important;
  }
  .d-ov {
    font-size: var(--fs-15);
    text-align: left;
  }
  .d-info .hero-act {
    width: 100%;
  }
  .d-prog {
    width: 100%;
  }
  .d-info .hero-act .btn.solid {
    flex: 1;
  }
  .d-body {
    padding-bottom: 80px;
  }
  .dw-btn {
    width: 48px;
    height: 48px;
    margin-top: 22px;
  }
}
</style>

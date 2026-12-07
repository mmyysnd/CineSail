// 模拟接口：只在开发时存在，不进入正式构建。
// ?mock=1 打开后，浏览用到的接口由这里按真实接口的形状作答，
// 首页、分类页、详情页、搜索和"我的"不需要后端和片库也能看到各种形态。没有在这里列出的接口照常发给服务端。
import type {
  Episode,
  HeroItem,
  Home,
  HomeRow,
  ItemCard,
  ItemDetail,
  LibraryInfo,
  LibrarySort,
  PlaybackInfo,
  PlaybackProgress,
  PlaybackStart,
  Resume,
  Page,
  Person,
  SearchCounts,
  SearchItem,
  SearchMark,
  SearchPerson,
  SearchResult,
  Season,
  Suggest,
  UserState,
  Version,
  Wall,
} from '@/api/types'
import { lang, type LangId } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { defaultSubtitle, defaultVersion, selectableSubtitles } from '@/utils/subtitles'
import { mockClip, mockSubtitle } from './mockPlayback'
import { mockArt, mockCatalog, mockEpisodeId, mockEpisodeTitle, mockLibraries, mockRows } from './mock'

/** 每个请求等这么久再回答，好看清加载中的样子。 */
const DELAY_MS = 260

type Text = Record<LangId, string>
const say = (text: Text) => text[lang.value]

function at<T>(list: readonly T[], index: number): T {
  return list[index % list.length] as T
}

// ── 个人状态：收藏、已看、进度、上次轨道选择。只留在内存里，刷新页面后复原。
const states = new Map<number, UserState>()
const lastChoices = new Map<number, { versionId?: number; subtitle?: string }>()

function stateOf(id: number): UserState {
  let state = states.get(id)
  if (!state) {
    state = { favorite: false, played: false, positionMs: 0, durationMs: 0 }
    states.set(id, state)
  }
  return state
}

const signedIn = () => useAuthStore().user !== null

/** 登录后才带个人状态，与真实接口一致。 */
function personal<T extends { id: number; user?: UserState }>(item: T): T {
  const copy = { ...item }
  if (signedIn()) copy.user = { ...stateOf(item.id) }
  else delete copy.user
  return copy
}

const catalog = () => mockCatalog(lang.value)
const find = (id: number) => catalog().find((item) => item.id === id)

// ── 剧集的季与分集
const SPECIALS_OF = 202
const UNTITLED = 204

function seasonNumbers(series: ItemCard): number[] {
  const regular = Array.from({ length: series.seasonCount ?? 1 }, (_, i) => i + 1)
  // 正片季在前，特别篇排最后。
  return series.id === SPECIALS_OF ? [...regular, 0] : regular
}

function episodeCount(seriesId: number, season: number): number {
  return season === 0 ? 2 : 6 + ((seriesId + season) % 5)
}

const episodeNotes: Text[] = [
  {
    'zh-CN': '她在旧相机里发现了一卷没有冲洗的胶片。',
    en: 'She finds an undeveloped roll in the old camera.',
  },
  {
    'zh-CN': '镇上停电的那一晚，所有人都去了码头。',
    en: 'The night the power goes out, everyone ends up at the pier.',
  },
  {
    'zh-CN': '一封寄错地址的信，让两家人重新坐到了一张桌子前。',
    en: 'A letter sent to the wrong address brings two families back to the same table.',
  },
]

function episodeOf(series: ItemCard, season: number, number: number): Episode {
  const hue = (series.id * 37 + season * 53 + number * 19) % 360
  return {
    id: mockEpisodeId(series.id, season, number),
    season,
    episode: number,
    title: series.id === UNTITLED ? '' : mockEpisodeTitle(season, number, lang.value),
    overview: number % 4 === 0 ? undefined : say(at(episodeNotes, number + season)),
    runtimeMs: (42 + ((number * 7 + season) % 16)) * 60_000,
    // 留一集没有缩略图，看缺图时的样子。
    art: number === 3 ? {} : { thumb: mockArt(hue, 'wide') },
  }
}

function episodesOf(series: ItemCard, season: number): Episode[] {
  return Array.from({ length: episodeCount(series.id, season) }, (_, i) => episodeOf(series, season, i + 1))
}

/** 由分集编号认出它属于哪部剧的哪一季哪一集。 */
function locateEpisode(id: number): { series: ItemCard; episode: Episode } | undefined {
  const series = find(Math.floor(id / 1000))
  if (series?.type !== 'series') return undefined
  const season = Math.floor((id % 1000) / 100)
  const number = id % 100
  if (!seasonNumbers(series).includes(season) || number < 1 || number > episodeCount(series.id, season)) {
    return undefined
  }
  return { series, episode: episodeOf(series, season, number) }
}

// ── 详情
const overviews: Text[] = [
  {
    'zh-CN':
      '一座靠海的小城，一桩被搁置了二十年的旧事。她带着父亲留下的一卷胶片回到故乡，想弄清楚照片里那个陌生人是谁。\n\n随着冲洗出来的画面一张张浮现，镇上的人开始回避她的问题，而潮水每天都会把一些东西带回岸边。有人劝她到此为止，有人半夜敲开她的门，递来一把生了锈的钥匙。等到最后一张照片显影，她才明白父亲当年为什么没有把这卷胶片冲出来。',
    en: 'A small town by the sea, and a story left untouched for twenty years. She comes home with a roll of film her father left behind, hoping to learn who the stranger in the photographs is.\n\nAs the pictures surface one by one, the townspeople begin to dodge her questions, and every day the tide brings something back to shore. Some tell her to stop here; someone knocks on her door at midnight and hands her a rusted key. Only when the last frame develops does she understand why her father never had the roll processed.',
  },
  {
    'zh-CN': '退休的列车调度员在站台上捡到一只没有主人的行李箱，决定沿着箱子里的车票，把它送回去。',
    en: 'A retired train dispatcher finds an unclaimed suitcase on the platform and decides to follow the tickets inside it, all the way back to its owner.',
  },
  {
    'zh-CN': '三个季节，四个家庭，一条即将被水库淹没的山谷。镜头安静地记录下他们搬走之前的最后一年。',
    en: 'Three seasons, four families, and a valley about to be flooded by a reservoir. The camera quietly follows their last year before they leave.',
  },
]

const overviewOf = (id: number) => say(at(overviews, id))

const people: { name: Text; role: Text }[] = [
  { name: { 'zh-CN': '林知夏', en: 'Lin Zhixia' }, role: { 'zh-CN': '沈青', en: 'Shen Qing' } },
  { name: { 'zh-CN': '周屿', en: 'Zhou Yu' }, role: { 'zh-CN': '陈默', en: 'Chen Mo' } },
  { name: { 'zh-CN': '许安然', en: 'Xu Anran' }, role: { 'zh-CN': '阿宁', en: 'A-Ning' } },
  { name: { 'zh-CN': '顾北辰', en: 'Gu Beichen' }, role: { 'zh-CN': '老顾', en: 'Old Gu' } },
  { name: { 'zh-CN': '宋晚', en: 'Song Wan' }, role: { 'zh-CN': '邮差', en: 'The Postman' } },
  { name: { 'zh-CN': '陆迟', en: 'Lu Chi' }, role: { 'zh-CN': '调度员', en: 'The Dispatcher' } },
  { name: { 'zh-CN': '唐果', en: 'Tang Guo' }, role: { 'zh-CN': '小满', en: 'Xiaoman' } },
  { name: { 'zh-CN': '韩叙', en: 'Han Xu' }, role: { 'zh-CN': '医生', en: 'The Doctor' } },
  { name: { 'zh-CN': '江一苇', en: 'Jiang Yiwei' }, role: { 'zh-CN': '船长', en: 'The Captain' } },
]

function castOf(item: ItemCard): Person[] {
  if (item.type === 'video') return []
  const count = 5 + (item.id % 5)
  return Array.from({ length: count }, (_, i) => {
    const person = at(people, item.id + i)
    const id = ((item.id + i) % people.length) + 1
    return {
      id,
      name: say(person.name),
      role: say(person.role),
      // 一部分人有头像，其余显示名字的第一个字。
      image: id % 3 === 0 ? mockArt(id * 40) : undefined,
    }
  })
}

const GB = 1024 ** 3

function versionsOf(item: ItemCard): Version[] {
  const base = { durationMs: item.runtimeMs, remote: false, probed: true }
  const uhd: Version = {
    ...base,
    id: item.id * 10 + 1,
    label: '4K',
    isDefault: true,
    container: 'mkv',
    sizeBytes: Math.round((38 + (item.id % 24)) * GB),
    bitrate: (46 + (item.id % 20)) * 1_000_000,
    video: {
      codec: 'hevc',
      width: 3840,
      height: 2160,
      hdr: item.badges.includes('dv') ? 'dv' : 'hdr10',
      bitDepth: 10,
      fps: 23.976,
    },
    audio: [
      { index: 1, codec: 'truehd', channels: 8, language: 'en', isDefault: true, atmos: true },
      { index: 2, codec: 'ac3', channels: 6, language: 'en', isDefault: false },
      { index: 3, codec: 'aac', channels: 2, language: 'zh', isDefault: false },
    ],
    subtitles: [
      {
        ref: 'e:4',
        language: 'zh',
        format: 'ass',
        text: true,
        isDefault: true,
        forced: false,
        external: false,
      },
      {
        ref: 'e:5',
        language: 'en',
        format: 'subrip',
        text: true,
        isDefault: false,
        forced: false,
        external: false,
      },
      {
        ref: 'e:6',
        language: 'en',
        format: 'hdmv_pgs_subtitle',
        text: false,
        isDefault: false,
        forced: true,
        external: false,
      },
      {
        ref: 'x:1',
        language: 'zh-Hant',
        format: 'srt',
        text: true,
        isDefault: false,
        forced: false,
        external: true,
      },
    ],
  }
  const hd: Version = {
    ...base,
    id: item.id * 10 + 2,
    label: '1080p',
    isDefault: true,
    container: item.type === 'video' ? 'mp4' : 'mkv',
    sizeBytes: Math.round((item.type === 'video' ? 0.6 : 6 + (item.id % 7)) * GB),
    bitrate: (item.type === 'video' ? 6 : 8 + (item.id % 6)) * 1_000_000,
    video: { codec: 'h264', width: 1920, height: 1080, hdr: '', bitDepth: 8, fps: 24 },
    audio: item.badges.includes('5.1')
      ? [
          { index: 1, codec: 'eac3', channels: 6, language: 'zh', isDefault: true },
          { index: 2, codec: 'aac', channels: 2, language: 'en', isDefault: false },
        ]
      : [
          {
            index: 1,
            codec: 'aac',
            channels: 2,
            language: item.type === 'video' ? undefined : 'zh',
            isDefault: true,
          },
        ],
    subtitles:
      item.type === 'video'
        ? []
        : [
            {
              ref: 'x:1',
              language: 'zh',
              format: 'srt',
              text: true,
              isDefault: false,
              forced: false,
              external: true,
            },
          ],
  }
  // 几种特别的情况各留一个：多个版本、远端片源、还没读到媒体信息。
  if (item.id === 101) return [uhd, { ...hd, isDefault: false }]
  if (item.id === 102) {
    return [
      {
        id: item.id * 10 + 1,
        label: '',
        isDefault: true,
        remote: true,
        probed: false,
        audio: [],
        subtitles: [],
      },
    ]
  }
  if (item.id === 103) {
    return [
      {
        id: item.id * 10 + 1,
        label: '',
        isDefault: true,
        remote: false,
        probed: false,
        container: 'mkv',
        sizeBytes: Math.round(7.4 * GB),
        audio: [],
        subtitles: [],
      },
    ]
  }
  return [item.badges.includes('4k') ? uhd : hd]
}

function detailOf(item: ItemCard): ItemDetail {
  const other: LangId = lang.value === 'en' ? 'zh-CN' : 'en'
  const libraryName = mockLibraries(lang.value).find((l) => l.id === item.libraryId)?.name ?? ''
  const detail: ItemDetail = {
    ...item,
    genres: item.genres ?? [],
    // 一半的条目有另一种语言的原名。
    originalTitle: item.id % 2 === 1 ? mockCatalog(other).find((x) => x.id === item.id)?.title : undefined,
    overview: item.type === 'video' && item.id % 2 === 0 ? undefined : overviewOf(item.id),
    cast: castOf(item),
    directors: item.type === 'video' ? [] : [{ id: 100, name: say({ 'zh-CN': '何川', en: 'He Chuan' }) }],
  }
  if (item.type === 'series') {
    detail.seasons = seasonNumbers(item).map((number): Season => ({
      number,
      title: `Season ${number}`,
      episodeCount: episodeCount(item.id, number),
      art: { poster: item.art.poster },
    }))
  } else {
    detail.versions = versionsOf(item)
    const saved = signedIn() ? lastChoices.get(item.id) : undefined
    if (saved?.versionId && detail.versions.some((v) => v.id === saved.versionId)) {
      detail.lastVersionId = saved.versionId
    }
    if (saved?.subtitle) detail.lastSubtitle = saved.subtitle
    // 文件位置只给管理员。
    if (useAuthStore().user?.role === 'admin') {
      const folder = item.year ? `${item.title} (${item.year})` : item.title
      detail.path = `/media/${libraryName}/${folder}/${folder}.mkv`
    }
  }
  detail.resume = resumeOf(item)
  return personal(detail)
}

function episodeDetail(found: { series: ItemCard; episode: Episode }): ItemDetail {
  const { series, episode } = found
  const state = signedIn() ? stateOf(episode.id) : undefined
  return personal({
    resume: {
      itemId: episode.id,
      positionMs: state && !state.played ? state.positionMs : 0,
      durationMs: state?.durationMs || (episode.runtimeMs ?? 0),
    },
    id: episode.id,
    type: 'episode',
    libraryId: series.libraryId,
    title: episode.title,
    runtimeMs: episode.runtimeMs,
    badges: series.badges,
    art: episode.art,
    series: {
      id: series.id,
      title: series.title,
      season: episode.season,
      episode: episode.episode,
      episodeTitle: episode.title || undefined,
    },
    overview: episode.overview,
    genres: [],
    cast: [],
    directors: [],
    versions: versionsOf({ ...series, id: episode.id, type: 'episode', runtimeMs: episode.runtimeMs }),
  })
}

// ── 首页
function home(): Home {
  const all = catalog()
  const byId = (id: number) => all.find((item) => item.id === id)
  const present = (item: ItemCard | undefined): item is ItemCard => item !== undefined

  const hero: HeroItem[] = [101, 201, 105, 302, 202]
    .map(byId)
    .filter(present)
    .map((item) => ({ ...personal(item), overview: overviewOf(item.id), resume: resumeOf(item) }))

  const rows: HomeRow[] = mockRows(lang.value).map((row) => ({
    ...row,
    items: row.items.slice(0, 16).map(personal),
  }))
  // "继续观看"只留还在看的；没登录时没有这一行。
  const resume = rows.find((row) => row.kind === 'resume')
  if (resume) {
    resume.items = resume.items.filter((item) => item.user && item.user.positionMs > 0 && !item.user.played)
  }
  rows.push({
    key: 'top',
    kind: 'top',
    style: 'ranked',
    items: all
      .filter((item) => item.type !== 'video' && item.rating !== undefined)
      .sort((a, b) => (b.rating ?? 0) - (a.rating ?? 0))
      .slice(0, 10)
      .map(personal),
  })
  return { hero, rows }
}

// ── 分类页
function libraryInfo(id: number): LibraryInfo | undefined {
  const library = mockLibraries(lang.value).find((l) => l.id === id)
  if (!library) return undefined
  const items = catalog().filter((item) => item.libraryId === id)
  const counts = new Map<string, number>()
  for (const item of items)
    for (const genre of item.genres ?? []) counts.set(genre, (counts.get(genre) ?? 0) + 1)
  return {
    ...library,
    total: items.length,
    genres: [...counts]
      .map(([name, count]) => ({ name, count }))
      .sort((a, b) => b.count - a.count || a.name.localeCompare(b.name, lang.value)),
    hasUhd: items.some((item) => item.badges.includes('4k')),
  }
}

const SORTS: readonly LibrarySort[] = ['added', 'year', 'rating', 'name']

function libraryItems(id: number, query: URLSearchParams): Page<ItemCard> {
  const genre = query.get('genre') ?? ''
  const uhd = query.get('uhd') === '1'
  const asked = query.get('sort') as LibrarySort
  const sort = SORTS.includes(asked) ? asked : 'added'
  const offset = Math.max(0, Number(query.get('offset')) || 0)
  const limit = Math.min(100, Math.max(1, Number(query.get('limit')) || 60))

  const list = catalog().filter(
    (item) =>
      item.libraryId === id &&
      (!genre || item.genres?.includes(genre)) &&
      (!uhd || item.badges.includes('4k')),
  )
  const byName = (a: ItemCard, b: ItemCard) => a.title.localeCompare(b.title, lang.value)
  if (sort === 'name') list.sort(byName)
  else if (sort === 'year') list.sort((a, b) => (b.year ?? 0) - (a.year ?? 0) || byName(a, b))
  else if (sort === 'rating') list.sort((a, b) => (b.rating ?? 0) - (a.rating ?? 0) || byName(a, b))
  return { items: list.slice(offset, offset + limit).map(personal), total: list.length }
}

function related(item: ItemCard): ItemCard[] {
  const genres = new Set(item.genres ?? [])
  return catalog()
    .filter((other) => other.id !== item.id && other.libraryId === item.libraryId)
    .filter((other) => other.genres?.some((genre) => genres.has(genre)))
    .slice(0, 12)
    .map(personal)
}

// ── 搜索：只按字面匹配标题与演员（开头 90、包含 70、按顺序出现 40；演员命中减半）。
// 真实接口还认拼音、拼音首字母、原名和错别字，并且按词来算"开头"；那些规则由服务端的测试覆盖，这里不重做。
function foldText(text: string): string[] {
  const plain = text.normalize('NFKD').toLowerCase()
  return Array.from(plain).filter((char) => !/[\p{M}\p{Z}\p{P}\p{S}\p{C}]/u.test(char))
}

function scoreOf(text: string, query: string[]): number {
  const folded = foldText(text)
  const joined = folded.join('')
  const q = query.join('')
  if (!q || !joined) return 0
  if (joined.startsWith(q)) return 90
  if (joined.includes(q)) return 70
  let matched = 0
  for (const char of folded) if (char === query[matched]) matched++
  return matched >= query.length ? 40 : 0
}

/** 命中的位置：先找连续的一段，没有就按顺序逐字找；只做最简单的不分大小写比较。 */
function marksOf(text: string, query: string): SearchMark[] {
  const q = query.trim().toLowerCase()
  const lower = text.toLowerCase()
  if (!q || lower.length !== text.length) return []
  const at = lower.indexOf(q)
  if (at >= 0) return [[at, at + q.length]]
  const marks: SearchMark[] = []
  let next = 0
  for (let i = 0; i < lower.length && next < q.length; i++) {
    if (lower[i] !== q[next]) continue
    const last = marks[marks.length - 1]
    if (last && last[1] === i) last[1] = i + 1
    else marks.push([i, i + 1])
    next++
  }
  return next === q.length ? marks : []
}

function searchAll(text: string): { items: SearchItem[]; people: SearchPerson[] } {
  const query = foldText(text)
  if (!query.length) return { items: [], people: [] }
  const hits: { item: ItemCard; score: number; via?: string }[] = []
  const found = new Map<number, { person: SearchPerson; score: number }>()
  for (const item of catalog()) {
    const title = scoreOf(item.title, query)
    let best = 0
    let via: string | undefined
    for (const person of castOf(item)) {
      const score = scoreOf(person.name, query)
      if (!score) continue
      const seen = found.get(person.id)
      if (seen) seen.person.count++
      else {
        found.set(person.id, {
          person: {
            id: person.id,
            name: person.name,
            count: 1,
            image: person.image,
            marks: marksOf(person.name, text),
          },
          score,
        })
      }
      if (score > best) {
        best = score
        via = person.name
      }
    }
    const score = Math.max(title, best / 2)
    if (score > 0) hits.push({ item, score, via: best / 2 > title ? via : undefined })
  }
  const byName = (a: string, b: string) => a.localeCompare(b, lang.value)
  hits.sort(
    (a, b) =>
      b.score - a.score ||
      (b.item.rating ?? 0) - (a.item.rating ?? 0) ||
      (b.item.year ?? 0) - (a.item.year ?? 0) ||
      byName(a.item.title, b.item.title),
  )
  const people = [...found.values()]
    .sort(
      (a, b) => b.score - a.score || b.person.count - a.person.count || byName(a.person.name, b.person.name),
    )
    .map((entry) => entry.person)
  return {
    items: hits.map((hit) => ({
      ...personal(hit.item),
      marks: marksOf(hit.item.title, text),
      ...(hit.via ? { via: { person: hit.via } } : {}),
    })),
    people,
  }
}

function suggest(text: string): Suggest {
  const all = searchAll(text)
  return { items: all.items.slice(0, 5), people: all.people.slice(0, 3), total: all.items.length }
}

function searchPage(query: URLSearchParams): SearchResult {
  const all = searchAll(query.get('q') ?? '')
  const type = query.get('type') ?? 'all'
  const sort = query.get('sort') ?? 'relevance'
  const offset = Math.max(0, Number(query.get('offset')) || 0)
  const limit = Math.min(100, Math.max(1, Number(query.get('limit')) || 60))
  const count = (kind: string) => all.items.filter((item) => item.type === kind).length
  const counts: SearchCounts = {
    all: all.items.length,
    movie: count('movie'),
    series: count('series'),
    video: count('video'),
    person: all.people.length,
  }
  if (type === 'person') {
    return { counts, people: all.people.slice(offset, offset + limit), items: [], total: all.people.length }
  }
  const list = type === 'all' ? all.items : all.items.filter((item) => item.type === type)
  // 换一种排序时，相同的仍按相关程度（排序是稳定的）。
  if (sort === 'year') list.sort((a, b) => (b.year ?? 0) - (a.year ?? 0))
  else if (sort === 'rating') list.sort((a, b) => (b.rating ?? 0) - (a.rating ?? 0))
  else if (sort === 'name') list.sort((a, b) => a.title.localeCompare(b.title, lang.value))
  return {
    counts,
    people: type === 'all' && offset === 0 ? all.people.slice(0, 20) : [],
    items: list.slice(offset, offset + limit),
    total: list.length,
  }
}

/** "大家在搜"：被点得多的在前，不够 8 个时用最近加入的电影与剧集补足。 */
const hitCounts = new Map<number, number>()
function trendingTitles(): string[] {
  const all = catalog()
  const hot = [...hitCounts]
    .sort((a, b) => b[1] - a[1])
    .flatMap(([id]) => all.find((item) => item.id === id)?.title ?? [])
  const recent = all.filter((item) => item.type !== 'video').map((item) => item.title)
  return [...new Set([...hot, ...recent])].slice(0, 8)
}

// ── "我的"：收藏与观看历史
/** 收藏的先后：数字越大越晚收藏。 */
const favoritedAt = new Map<number, number>()
let favoriteClock = 0

function setFavorite(id: number, favorite: boolean): void {
  stateOf(id).favorite = favorite
  if (favorite) favoritedAt.set(id, ++favoriteClock)
  else favoritedAt.delete(id)
}

/** 由编号取一张卡片：电影、剧集、普通视频，或某一集。 */
function cardOf(id: number): ItemCard | undefined {
  const item = find(id)
  if (item) return item
  const found = locateEpisode(id)
  if (!found) return undefined
  const { series, episode } = found
  return {
    ...series,
    id,
    type: 'episode',
    title: episode.title,
    runtimeMs: episode.runtimeMs,
    art: episode.art,
    series: {
      id: series.id,
      title: series.title,
      season: episode.season,
      episode: episode.episode,
      episodeTitle: episode.title || undefined,
    },
  }
}

function personalPage(ids: number[], query: URLSearchParams): Page<ItemCard> {
  const offset = Math.max(0, Number(query.get('offset')) || 0)
  const limit = Math.min(100, Math.max(1, Number(query.get('limit')) || 60))
  const cards = ids.flatMap((id) => cardOf(id) ?? [])
  return { items: cards.slice(offset, offset + limit).map(personal), total: cards.length }
}

function favoriteIds(): number[] {
  return [...favoritedAt].sort((a, b) => b[1] - a[1]).map(([id]) => id)
}

function historyIds(): number[] {
  return [...states]
    .filter(([, state]) => state.lastPlayedAt)
    .sort((a, b) => (b[1].lastPlayedAt ?? 0) - (a[1].lastPlayedAt ?? 0))
    .map(([id]) => id)
}

function forgetPlayback(state: UserState): void {
  state.positionMs = 0
  delete state.lastPlayedAt
}

// ── 把请求接过来
function json(data: unknown, status = 200): Response {
  return new Response(JSON.stringify(data), { status, headers: { 'Content-Type': 'application/json' } })
}
function failure(status: number, code: string): Response {
  return json({ error: { code, message: code } }, status)
}
const notFound = () => failure(404, 'not_found')
const done = () => new Response(null, { status: 204 })

/** 收藏、已看能作用到的条目：电影、剧集、普通视频，或某一集。 */
function known(id: number): ItemCard | undefined {
  return find(id) ?? (locateEpisode(id) ? ({ id, type: 'episode' } as ItemCard) : undefined)
}

function setPlayed(item: ItemCard, played: boolean): void {
  const ids = [item.id]
  if (item.type === 'series') {
    for (const season of seasonNumbers(item)) {
      for (let n = 1; n <= episodeCount(item.id, season); n++) ids.push(mockEpisodeId(item.id, season, n))
    }
  }
  for (const id of ids) Object.assign(stateOf(id), { played, positionMs: 0 })
}

type Handler = (id: number, url: URL, init: RequestInit) => Response | Promise<Response>

// ── 播放
/** "播放"按钮指向哪里：电影与视频是自己；剧集是正在看的那一集，没有就是第一集。 */
function resumeOf(item: ItemCard): Resume | undefined {
  let target = item.id
  let label: string | undefined
  let runtime = item.runtimeMs ?? 0
  if (item.type === 'series') {
    const season = seasonNumbers(item)[0]
    if (season === undefined) return undefined
    let episode = episodeOf(item, season, 1)
    if (signedIn()) {
      for (const [id, state] of states) {
        const found = state.positionMs > 0 && !state.played ? locateEpisode(id) : undefined
        if (found?.series.id === item.id) episode = found.episode
      }
    }
    target = episode.id
    label = `S${episode.season} E${episode.episode}`
    runtime = episode.runtimeMs ?? 0
  }
  const state = signedIn() ? stateOf(target) : undefined
  const positionMs = state && !state.played ? state.positionMs : 0
  return { itemId: target, positionMs, durationMs: state?.durationMs || runtime, label }
}

/** 这几个条目用来看播放失败时的各种说明。 */
const PLAY_FAILS: Record<number, [status: number, code: string]> = {
  103: [403, 'transcode_required'],
  104: [503, 'ffmpeg_missing'],
  402: [502, 'source_unreachable'],
}
const sessions = new Map<string, number>()

async function startMock(init: RequestInit): Promise<Response> {
  const body = JSON.parse(typeof init.body === 'string' ? init.body : '{}') as Partial<PlaybackStart>
  const id = typeof body.itemId === 'number' ? body.itemId : 0
  const episode = locateEpisode(id)
  const item = episode ? undefined : find(id)
  if (!episode && (!item || item.type === 'series')) return notFound()
  const fail = PLAY_FAILS[id]
  if (fail) return failure(fail[0], fail[1])
  let url: string
  try {
    url = await mockClip()
  } catch {
    return failure(422, 'unsupported')
  }
  const sessionId = Array.from({ length: 32 }, () => Math.floor(Math.random() * 16).toString(16)).join('')
  sessions.set(sessionId, id)
  let next: PlaybackInfo['item']['next']
  if (episode) {
    const { series, episode: ep } = episode
    const following = locateEpisode(mockEpisodeId(series.id, ep.season, ep.episode + 1))
    if (following) {
      next = {
        itemId: following.episode.id,
        title: following.episode.title || `E${following.episode.episode}`,
      }
    }
  }
  const versions = episode
    ? versionsOf({
        ...episode.series,
        id,
        type: 'episode',
        runtimeMs: episode.episode.runtimeMs,
      })
    : versionsOf(item!)
  const saved = signedIn() ? lastChoices.get(id) : undefined
  const pickedVersion =
    (body.versionId ? versions.find((v) => v.id === body.versionId) : undefined) ??
    defaultVersion(versions, saved?.versionId)
  const subTracks = pickedVersion
    ? selectableSubtitles(pickedVersion).map((track) => ({
        ...track,
        url: track.text ? mockSubtitle() : undefined,
      }))
    : []
  let selectedSub = 'off'
  if (body.subtitle === 'off' || (body.subtitle && subTracks.some((track) => track.ref === body.subtitle))) {
    selectedSub = body.subtitle
  } else if (pickedVersion) {
    selectedSub = defaultSubtitle(
      pickedVersion,
      saved?.versionId,
      saved?.subtitle,
      body.prefs?.subtitleLang ?? '',
    )
  }
  if (signedIn() && (body.versionId || body.subtitle)) {
    lastChoices.set(id, { versionId: pickedVersion?.id, subtitle: selectedSub })
  }
  const info: PlaybackInfo = {
    sessionId,
    versionId: pickedVersion?.id ?? body.versionId ?? id,
    quality: body.quality || 'auto',
    mode: 'direct',
    remote: false,
    proxied: false,
    live: false,
    stream: { type: 'file', url },
    startMs: body.startMs ?? 0,
    item: episode
      ? {
          id,
          type: 'episode',
          title: episode.series.title,
          subtitle: [`S${episode.episode.season} E${episode.episode.episode}`, episode.episode.title]
            .filter(Boolean)
            .join('　'),
          art: { ...episode.episode.art, backdrop: episode.series.art.backdrop },
          seriesId: episode.series.id,
          season: episode.episode.season,
          next,
          externalIds: {},
        }
      : { id, type: item!.type, title: item!.title, year: item!.year, art: item!.art, externalIds: {} },
    video: { codec: 'vp9', width: 1920, height: 1080, hdr: 'sdr' },
    audio: { index: 0, tracks: [] },
    subtitles: {
      selected: selectedSub,
      burned: false,
      tracks: subTracks,
    },
    subtitleSearch: false,
    versions: versions.map((v) => ({ id: v.id, label: v.label })),
    qualities: [],
    heartbeatSec: 10,
  }
  if (signedIn()) stateOf(id).lastPlayedAt = Math.floor(Date.now() / 1000)
  return json(info)
}

function progressMock(sid: string, init: RequestInit): Response {
  const id = sessions.get(sid)
  if (id === undefined) return notFound()
  const body = JSON.parse(typeof init.body === 'string' ? init.body : '{}') as Partial<PlaybackProgress>
  if (signedIn() && typeof body.subtitle === 'string' && body.subtitle) {
    lastChoices.set(id, { ...lastChoices.get(id), subtitle: body.subtitle })
  }
  if (signedIn() && typeof body.positionMs === 'number') {
    const state = stateOf(id)
    state.positionMs = body.ended ? 0 : body.positionMs
    if (body.ended) state.played = true
    if (body.durationMs) state.durationMs = body.durationMs
    state.lastPlayedAt = Math.floor(Date.now() / 1000)
  }
  return done()
}

/** access：guest 不登录也能用，user 必须登录；不写时读取随意、其余操作要登录。 */
const routes: [method: string, pattern: RegExp, run: Handler, access?: 'guest' | 'user'][] = [
  ['POST', /^\/api\/playback\/start$/, (_id, _url, init) => startMock(init), 'guest'],
  [
    'POST',
    /^\/api\/playback\/[0-9a-f]{32}\/progress$/,
    (_id, url, init) => progressMock(url.pathname.split('/')[3] ?? '', init),
    'guest',
  ],
  [
    'POST',
    /^\/api\/playback\/[0-9a-f]{32}\/stop$/,
    (_id, url, init) => {
      const sid = url.pathname.split('/')[3] ?? ''
      const answer = progressMock(sid, init)
      sessions.delete(sid)
      return answer
    },
    'guest',
  ],
  ['GET', /^\/api\/home$/, () => json(home())],
  // 登录页海报墙：与真实接口一样只给图片地址，取最近加入、带海报的电影与剧集，最多 24 张。
  [
    'GET',
    /^\/api\/wall$/,
    () => {
      const posters = mockCatalog(lang.value).flatMap((item) =>
        item.type !== 'video' && item.art.poster?.startsWith('data:') ? [item.art.poster] : [],
      )
      return json({ posters: posters.slice(0, 24) } satisfies Wall)
    },
  ],
  [
    'GET',
    /^\/api\/libraries\/(\d+)$/,
    (id) => {
      const info = libraryInfo(id)
      return info ? json(info) : notFound()
    },
  ],
  [
    'GET',
    /^\/api\/libraries\/(\d+)\/items$/,
    (id, url) => (libraryInfo(id) ? json(libraryItems(id, url.searchParams)) : notFound()),
  ],
  [
    'GET',
    /^\/api\/items\/(\d+)$/,
    (id) => {
      const item = find(id)
      if (item) return json(detailOf(item))
      const episode = locateEpisode(id)
      return episode ? json(episodeDetail(episode)) : notFound()
    },
  ],
  [
    'GET',
    /^\/api\/items\/(\d+)\/episodes$/,
    (id, url) => {
      const series = find(id)
      if (series?.type !== 'series') return notFound()
      const numbers = seasonNumbers(series)
      // 没说哪一季时给第一季。
      const asked = url.searchParams.get('season')
      const season = asked === null ? (numbers[0] ?? 1) : Number(asked)
      if (!numbers.includes(season)) return notFound()
      return json({ items: episodesOf(series, season).map(personal) })
    },
  ],
  [
    'GET',
    /^\/api\/items\/(\d+)\/related$/,
    (id) => {
      const item = find(id)
      return item ? json({ items: related(item) }) : notFound()
    },
  ],
  [
    'PUT',
    /^\/api\/me\/favorites\/(\d+)$/,
    (id) => {
      if (!known(id)) return notFound()
      setFavorite(id, true)
      return done()
    },
  ],
  ['GET', /^\/api\/search\/suggest$/, (_id, url) => json(suggest(url.searchParams.get('q') ?? ''))],
  ['GET', /^\/api\/search$/, (_id, url) => json(searchPage(url.searchParams))],
  ['GET', /^\/api\/search\/trending$/, () => json({ items: trendingTitles() })],
  [
    'POST',
    /^\/api\/search\/hit$/,
    (_id, _url, init) => {
      const body = JSON.parse(typeof init.body === 'string' ? init.body : '{}') as { itemId?: unknown }
      if (typeof body.itemId !== 'number' || !find(body.itemId)) return notFound()
      hitCounts.set(body.itemId, (hitCounts.get(body.itemId) ?? 0) + 1)
      return done()
    },
    'guest',
  ],
  [
    'GET',
    /^\/api\/me\/favorites$/,
    (_id, url) => json(personalPage(favoriteIds(), url.searchParams)),
    'user',
  ],
  ['GET', /^\/api\/me\/history$/, (_id, url) => json(personalPage(historyIds(), url.searchParams)), 'user'],
  [
    'DELETE',
    /^\/api\/me\/history\/(\d+)$/,
    (id) => {
      if (!known(id)) return notFound()
      forgetPlayback(stateOf(id))
      return done()
    },
  ],
  [
    'DELETE',
    /^\/api\/me\/history$/,
    () => {
      for (const state of states.values()) forgetPlayback(state)
      return done()
    },
  ],
  [
    'DELETE',
    /^\/api\/me\/favorites\/(\d+)$/,
    (id) => {
      if (!known(id)) return notFound()
      setFavorite(id, false)
      return done()
    },
  ],
  [
    'PUT',
    /^\/api\/me\/played\/(\d+)$/,
    (id, _url, init) => {
      const item = known(id)
      if (!item) return notFound()
      const body = JSON.parse(typeof init.body === 'string' ? init.body : '{}') as { played?: unknown }
      if (typeof body.played !== 'boolean') return failure(400, 'bad_request')
      setPlayed(item, body.played)
      return done()
    },
  ],
]

function wait(ms: number, signal?: AbortSignal | null): Promise<void> {
  return new Promise((resolve, reject) => {
    const aborted = () => reject(new DOMException('The operation was aborted.', 'AbortError'))
    if (signal?.aborted) return aborted()
    const timer = setTimeout(resolve, ms)
    signal?.addEventListener('abort', () => {
      clearTimeout(timer)
      aborted()
    })
  })
}

/** 接管 fetch：认得的接口由模拟数据回答，其余照常发出去。 */
export function installMockApi(): void {
  // 起始状态：首页"继续观看"里的那几个正在看，另有几个收藏；第二季的前四集看完了。
  // 观看时间错开在今天、昨天、几天前和更早，"观看历史"里能看到按天分组的各种标题。
  const now = Math.floor(Date.now() / 1000)
  const DAY = 86_400
  const watchedAgo = [600, 2 * 3600, DAY + 3600, 3 * DAY, 12 * DAY, 400 * DAY]
  let nth = 0
  for (const row of mockRows(lang.value)) {
    if (row.kind !== 'resume') continue
    for (const item of row.items) {
      if (item.user) states.set(item.id, { ...item.user, lastPlayedAt: now - at(watchedAgo, nth++) })
    }
  }
  for (const id of [105, 201, 302, 402, 104]) setFavorite(id, true)
  for (let n = 1; n <= 4; n++) {
    Object.assign(stateOf(mockEpisodeId(201, 2, n)), {
      played: true,
      durationMs: 46 * 60_000,
      lastPlayedAt: now - (3 * DAY + (5 - n) * 3600),
    })
  }

  const send = window.fetch.bind(window)
  window.fetch = async (input: RequestInfo | URL, init: RequestInit = {}) => {
    const address = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    const url = new URL(address, location.origin)
    const method = (init.method ?? (input instanceof Request ? input.method : 'GET')).toUpperCase()
    if (url.origin === location.origin) {
      for (const [verb, pattern, run, access] of routes) {
        const match = verb === method ? pattern.exec(url.pathname) : null
        if (!match) continue
        await wait(DELAY_MS, init.signal)
        // 个人操作需要登录，与真实接口一致。
        const personalOnly = access === 'user' || (access !== 'guest' && verb !== 'GET')
        if (personalOnly && !signedIn()) return failure(401, 'unauthorized')
        return run(Number(match[1]), url, init)
      }
    }
    return send(input, init)
  }
}

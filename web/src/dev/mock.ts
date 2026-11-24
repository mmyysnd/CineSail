// 模拟数据层：只在开发时存在，不进入正式构建。
// 在地址后加 ?mock=1 打开（本次浏览器会话内保持），?mock=0 关闭。
// 打开后，站点信息、登录用户和首页内容由这里填充，用来在没有后端数据时查看外壳与卡片的真实形态。
import { watch } from 'vue'
import type { HomeRow, ItemCard, Kind, LibraryRef, SessionUser } from '@/api/types'
import { lang, type LangId } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useSiteStore } from '@/stores/site'

const KEY = 'cs_mock'

/** 读取地址里的开关并记住；返回模拟数据当前是否打开。 */
export function mockRequested(): boolean {
  const flag = new URLSearchParams(location.search).get('mock')
  try {
    if (flag === '1') sessionStorage.setItem(KEY, '1')
    else if (flag === '0') sessionStorage.removeItem(KEY)
    return sessionStorage.getItem(KEY) === '1'
  } catch {
    return flag === '1'
  }
}

type Text = Record<LangId, string>
const pick = (text: Text, id: LangId) => text[id]

/** 运行时生成一张渐变图当作海报或剧照，省得在仓库里放图片文件。 */
export function mockArt(hue: number, shape: 'poster' | 'wide' = 'poster'): string {
  const [w, h] = shape === 'poster' ? [400, 600] : [640, 360]
  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">` +
    `<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">` +
    `<stop offset="0" stop-color="hsl(${hue} 52% 44%)"/>` +
    `<stop offset="1" stop-color="hsl(${(hue + 46) % 360} 58% 13%)"/></linearGradient></defs>` +
    `<rect width="${w}" height="${h}" fill="url(#g)"/>` +
    `<circle cx="${w * 0.74}" cy="${h * 0.28}" r="${w * 0.34}" fill="hsl(${(hue + 20) % 360} 80% 72%)" opacity=".22"/>` +
    `<circle cx="${w * 0.18}" cy="${h * 0.86}" r="${w * 0.46}" fill="hsl(${(hue + 300) % 360} 60% 20%)" opacity=".5"/>` +
    `</svg>`
  return `data:image/svg+xml,${encodeURIComponent(svg)}`
}

const libraryDefs: { id: number; kind: Kind; name: Text }[] = [
  { id: 1, kind: 'movie', name: { 'zh-CN': '电影', en: 'Movies' } },
  { id: 2, kind: 'series', name: { 'zh-CN': '剧集', en: 'Series' } },
  { id: 3, kind: 'movie', name: { 'zh-CN': '纪录片', en: 'Documentaries' } },
  { id: 4, kind: 'video', name: { 'zh-CN': '家庭录像', en: 'Home Videos' } },
]

interface Def {
  id: number
  lib: number
  type: 'movie' | 'series' | 'video'
  title: Text
  year: number
  hue: number
  rating?: number
  minutes?: number
  seasons?: number
  /** none：没有图；broken：图片地址打不开。用来查看缺图时的兜底样子。 */
  art?: 'none' | 'broken'
}

const defs: Def[] = [
  {
    id: 101,
    lib: 1,
    type: 'movie',
    title: { 'zh-CN': '长夜将明', en: 'Before the Long Dawn' },
    year: 2024,
    hue: 212,
    rating: 8.6,
    minutes: 128,
  },
  {
    id: 102,
    lib: 1,
    type: 'movie',
    title: { 'zh-CN': '海上来信', en: 'Letters from the Sea' },
    year: 2023,
    hue: 188,
    rating: 7.9,
    minutes: 112,
  },
  {
    id: 103,
    lib: 1,
    type: 'movie',
    title: { 'zh-CN': '第七号站台', en: 'Platform Seven' },
    year: 2022,
    hue: 28,
    rating: 8.1,
    minutes: 104,
  },
  {
    id: 104,
    lib: 1,
    type: 'movie',
    title: { 'zh-CN': '雾中灯塔', en: 'The Lighthouse in the Fog' },
    year: 2021,
    hue: 262,
    rating: 7.4,
    minutes: 96,
    art: 'none',
  },
  {
    id: 105,
    lib: 1,
    type: 'movie',
    title: { 'zh-CN': '群山回响', en: 'Echo of the Mountains' },
    year: 2024,
    hue: 142,
    rating: 8.3,
    minutes: 137,
  },
  {
    id: 106,
    lib: 1,
    type: 'movie',
    title: { 'zh-CN': '银河渡口', en: 'Galaxy Ferry' },
    year: 2020,
    hue: 236,
    rating: 7.7,
    minutes: 119,
    art: 'broken',
  },
  {
    id: 107,
    lib: 1,
    type: 'movie',
    title: { 'zh-CN': '夏日终曲', en: 'Last Song of Summer' },
    year: 2019,
    hue: 44,
    rating: 8.0,
    minutes: 101,
  },
  {
    id: 108,
    lib: 1,
    type: 'movie',
    title: { 'zh-CN': '无声的证人', en: 'The Silent Witness' },
    year: 2023,
    hue: 352,
    rating: 7.2,
    minutes: 109,
  },
  {
    id: 201,
    lib: 2,
    type: 'series',
    title: { 'zh-CN': '北纬三十度', en: 'Thirty Degrees North' },
    year: 2024,
    hue: 168,
    rating: 8.8,
    seasons: 2,
  },
  {
    id: 202,
    lib: 2,
    type: 'series',
    title: { 'zh-CN': '潮汐', en: 'Tides' },
    year: 2022,
    hue: 204,
    rating: 8.2,
    seasons: 3,
  },
  {
    id: 203,
    lib: 2,
    type: 'series',
    title: { 'zh-CN': '旧城往事', en: 'Old Town Stories' },
    year: 2021,
    hue: 18,
    rating: 7.8,
    seasons: 1,
  },
  {
    id: 204,
    lib: 2,
    type: 'series',
    title: { 'zh-CN': '风的形状', en: 'The Shape of Wind' },
    year: 2023,
    hue: 286,
    rating: 8.4,
    seasons: 1,
  },
  {
    id: 205,
    lib: 2,
    type: 'series',
    title: { 'zh-CN': '午夜电台', en: 'Midnight Radio' },
    year: 2020,
    hue: 320,
    rating: 7.6,
    seasons: 4,
  },
  {
    id: 301,
    lib: 3,
    type: 'movie',
    title: { 'zh-CN': '候鸟的航线', en: 'Routes of the Migrants' },
    year: 2022,
    hue: 96,
    rating: 8.9,
    minutes: 88,
  },
  {
    id: 302,
    lib: 3,
    type: 'movie',
    title: { 'zh-CN': '深海之下', en: 'Beneath the Deep' },
    year: 2023,
    hue: 222,
    rating: 8.5,
    minutes: 94,
  },
  {
    id: 303,
    lib: 3,
    type: 'movie',
    title: { 'zh-CN': '最后的冰川', en: 'The Last Glacier' },
    year: 2021,
    hue: 196,
    rating: 8.1,
    minutes: 79,
  },
  {
    id: 401,
    lib: 4,
    type: 'video',
    title: { 'zh-CN': '2023 春节', en: 'Spring Festival 2023' },
    year: 2023,
    hue: 8,
    minutes: 24,
  },
  {
    id: 402,
    lib: 4,
    type: 'video',
    title: { 'zh-CN': '海边的周末', en: 'A Weekend by the Sea' },
    year: 2024,
    hue: 182,
    minutes: 12,
  },
]

function artOf(def: Def) {
  if (def.art === 'none') return {}
  // 一个不存在的地址：开发服务器返回的不是图片，浏览器会触发加载失败。
  if (def.art === 'broken') return { poster: '/dev/missing-art.jpg', backdrop: '/dev/missing-art.jpg' }
  return { poster: mockArt(def.hue), backdrop: mockArt(def.hue, 'wide') }
}

function toCard(def: Def, id: LangId): ItemCard {
  return {
    id: def.id,
    type: def.type,
    libraryId: def.lib,
    title: pick(def.title, id),
    year: def.year,
    rating: def.rating,
    runtimeMs: def.minutes ? def.minutes * 60_000 : undefined,
    seasonCount: def.seasons,
    badges: [],
    art: artOf(def),
  }
}

export function mockLibraries(id: LangId): LibraryRef[] {
  return libraryDefs.map((l) => ({ id: l.id, kind: l.kind, name: pick(l.name, id) }))
}

export function mockItems(id: LangId): ItemCard[] {
  return defs.map((d) => toCard(d, id))
}

/** 首页的各行：继续观看、最近添加，再加每个分类一行。 */
export function mockRows(id: LangId): HomeRow[] {
  const items = mockItems(id)
  const byId = (n: number) => items.find((x) => x.id === n)
  const libraries = mockLibraries(id)

  const watching: [number, number][] = [
    [101, 0.42],
    [301, 0.71],
    [103, 0.12],
    [106, 0.55],
  ]
  const resume: ItemCard[] = []
  for (const [n, at] of watching) {
    const item = byId(n)
    if (!item?.runtimeMs) continue
    resume.push({
      ...item,
      user: {
        favorite: false,
        played: false,
        positionMs: Math.round(item.runtimeMs * at),
        durationMs: item.runtimeMs,
      },
    })
  }
  const episode = byId(201)
  if (episode) {
    resume.splice(1, 0, {
      ...episode,
      id: 2010,
      type: 'episode',
      runtimeMs: 46 * 60_000,
      series: {
        id: 201,
        title: episode.title,
        season: 2,
        episode: 5,
        episodeTitle: pick({ 'zh-CN': '归途', en: 'The Way Back' }, id),
      },
      user: { favorite: false, played: false, positionMs: 19 * 60_000, durationMs: 46 * 60_000 },
    })
  }

  const recent = [105, 201, 302, 108, 204, 104, 402, 102, 106]
    .map(byId)
    .filter((x): x is ItemCard => x !== undefined)

  return [
    { key: 'resume', kind: 'resume', style: 'wide', items: resume },
    { key: 'recent', kind: 'recent', style: 'poster', items: recent },
    ...libraries.map((library): HomeRow => ({
      key: `library-${library.id}`,
      kind: 'library',
      style: library.kind === 'video' ? 'wide' : 'poster',
      library,
      items: items.filter((x) => x.libraryId === library.id),
    })),
  ]
}

export function mockUser(id: LangId, role: SessionUser['role'] = 'user'): SessionUser {
  return {
    id: 1,
    username: 'linxia',
    displayName: pick({ 'zh-CN': '林夏', en: 'Lin Xia' }, id),
    role,
    mustChangePassword: false,
  }
}

/** 用模拟数据填充站点信息、登录用户与首页，并随语言切换更新。 */
export function installMock(): void {
  const site = useSiteStore()
  const auth = useAuthStore()
  site.features.search = true
  site.features.account = true
  site.features.library = true
  site.features.personal = true
  site.ready = true
  site.setupDone = true
  site.canBrowse = true
  auth.user = mockUser(lang.value)
  watch(
    lang,
    (id) => {
      site.libraries = mockLibraries(id)
      site.homeRows = mockRows(id)
      if (auth.user) auth.user = mockUser(id, auth.user.role)
    },
    { immediate: true },
  )
}

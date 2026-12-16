import { ref, shallowReactive } from 'vue'
import { languageTag } from '@/utils/language'
import { readPref, writePref } from '@/utils/storage'
import type common from './locales/zh-CN/common'
import type front from './locales/zh-CN/front'
import type player from './locales/zh-CN/player'
import type consoleMessages from './locales/zh-CN/console'

/**
 * 语言注册表。新增语言 = 在 locales/ 下新增一个同名目录 + 在这里加一行，语言菜单自动出现新语言。
 * name 用该语言自己的写法，hint 用英文，两者都不翻译。
 */
export const languages = [
  { id: 'zh-CN', name: '简体中文', hint: 'Chinese (Simplified)' },
  { id: 'zh-TW', name: '繁體中文', hint: 'Chinese (Traditional)' },
  { id: 'en', name: 'English', hint: 'English' },
] as const

export const languageOptions = languages.map(({ id, name }) => ({ value: id, label: name }))

export type LangId = (typeof languages)[number]['id']
export type Namespace = 'common' | 'front' | 'player' | 'console'
export type MessageKey =
  keyof typeof common | keyof typeof front | keyof typeof player | keyof typeof consoleMessages
/** 有复数形式的文案：键写作 `xxx.other`（及 `xxx.one` 等），调用时只写 `xxx`。 */
export type PluralKey = {
  [K in MessageKey]: K extends `${infer P}.other` ? P : never
}[MessageKey]
export type Params = Record<string, string | number>

type Dict = Record<string, string>

/** 基准语言：其他语言取不到的键回退到它。 */
export const baseLang: LangId = 'zh-CN'
const STORE_KEY = 'cs_lang'

// 每种语言每个命名空间一个文件，按需加载。
const loaders = import.meta.glob<{ default: Dict }>('./locales/*/*.ts')
const dicts = shallowReactive<Record<string, Dict>>({})
const loaded = new Set<string>()
const wanted = new Set<Namespace>(['common', 'front'])

/** 当前语言。切换后所有界面即时更新。 */
export const lang = ref<LangId>(baseLang)
let siteLang: LangId = baseLang

async function load(id: LangId, ns: Namespace): Promise<void> {
  const tag = `${id}/${ns}`
  if (loaded.has(tag)) return
  const loader = loaders[`./locales/${id}/${ns}.ts`]
  if (!loader) return
  const mod = await loader()
  loaded.add(tag)
  dicts[id] = { ...dicts[id], ...mod.default }
}

function loadAll(id: LangId): Promise<void[]> {
  return Promise.all([...wanted].map((ns) => load(id, ns)))
}

/** 把一个语言标签（如浏览器给出的 en-US）对应到已注册的语言；对不上返回 null。 */
export function matchLanguage(tag: string | null | undefined): LangId | null {
  if (!tag) return null
  const { normalized, primary, script } = languageTag(tag)
  const exact = languages.find((l) => l.id.toLowerCase() === normalized)
  if (exact) return exact.id
  if (primary === 'zh') return script === 'hant' ? 'zh-TW' : 'zh-CN'
  return languages.find((l) => l.id.toLowerCase().split('-')[0] === primary)?.id ?? null
}

/** 语言选择顺序：本地保存的选择 → 浏览器语言能匹配的已注册语言 → 站点默认语言。 */
export function pickLanguage(saved: string | null, browser: readonly string[], fallback: LangId): LangId {
  const own = languages.find((l) => l.id === saved)
  if (own) return own.id
  for (const tag of browser) {
    const hit = matchLanguage(tag)
    if (hit) return hit
  }
  return fallback
}

function browserLanguages(): readonly string[] {
  if (typeof navigator === 'undefined') return []
  return navigator.languages?.length ? navigator.languages : [navigator.language]
}

/** 切换语言。remember 为 false 时不写入本地（用于按默认值生效的情况）。 */
export async function setLang(id: LangId, remember = true): Promise<void> {
  await loadAll(id)
  lang.value = id
  if (remember) writePref(STORE_KEY, id)
  if (typeof document !== 'undefined') document.documentElement.lang = id
}

/** 启动时调用一次：定下语言并加载文案，完成后再挂载界面，避免先闪一下键名。 */
export async function initI18n(): Promise<void> {
  const id = pickLanguage(readPref(STORE_KEY), browserLanguages(), siteLang)
  await setLang(id, false)
  if (id !== baseLang) void loadAll(baseLang)
}

/** 站点默认语言（来自服务端）。访问者没有自己的选择、浏览器语言也对不上时才生效。 */
export async function applySiteLanguage(tag: string): Promise<void> {
  siteLang = matchLanguage(tag) ?? baseLang
  const id = pickLanguage(readPref(STORE_KEY), browserLanguages(), siteLang)
  if (id !== lang.value) await setLang(id, false)
}

/** 进入需要额外文案的页面（播放器、管理后台）前调用。 */
export async function ensureNamespace(ns: Namespace): Promise<void> {
  wanted.add(ns)
  await load(lang.value, ns)
  if (lang.value !== baseLang) void load(baseLang, ns)
}

function fill(text: string, params?: Params): string {
  if (!params) return text
  return text.replace(/\{(\w+)\}/g, (whole, name: string) => (name in params ? String(params[name]) : whole))
}

/** 不限定键的取文案：先当前语言，再基准语言，最后原样返回键名。 */
export function translate(key: string, params?: Params): string {
  return fill(dicts[lang.value]?.[key] ?? dicts[baseLang]?.[key] ?? key, params)
}

/** 取文案。键必须是语言包里存在的键。 */
export function t(key: MessageKey, params?: Params): string {
  return translate(key, params)
}

const rules = new Map<string, Intl.PluralRules>()

/** 取带数量的文案：按当前语言的复数规则选用 `key.one` 等形式，没有时用 `key.other`。数量以 {n} 插入。 */
export function tn(key: PluralKey, n: number, params?: Params): string {
  let rule = rules.get(lang.value)
  if (!rule) {
    rule = new Intl.PluralRules(lang.value)
    rules.set(lang.value, rule)
  }
  const exact = `${key}.${rule.select(n)}`
  const hit = dicts[lang.value]?.[exact] !== undefined ? exact : `${key}.other`
  return translate(hit, { n, ...params })
}

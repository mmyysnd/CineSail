import { shallowReactive, watch, type Ref } from 'vue'
import type { Bootstrap, PlaybackInfo, PluginContext as ServerContext } from '@/api/types'
import { lang } from '@/i18n'
import { theme } from '@/theme'

/**
 * 浏览器端的插件宿主（docs/plugin-spec.md 第 9 节）。
 *
 * 只在播放器里使用：访问者第一次打开播放器时，按启动数据里的清单加载各插件的入口模块并调用 activate；
 * 之后每开始播放一个视频，为它建一个 PlayerHandle 交给各插件。
 * 插件的任何失败（加载不到、activate 抛错、回调抛错）都只影响它自己，播放器照常工作。
 */

/** 浏览器端接口的版本，与服务端的插件接口版本一致。 */
export const API_VERSION = 1
/** 接口版本 1 发布之后新增的能力名（plugin-spec 3.2）；目前没有。 */
const features = new Set<string>()

type BrowserPlugin = Bootstrap['plugins'][number]
type Cleanup = () => void
type CreateHandler = (player: PlayerHandle) => void | Cleanup

export interface Disposable {
  dispose(): void
}

export interface PlayerHandle {
  readonly info: {
    itemId: number
    type: 'movie' | 'episode' | 'video'
    title: string
    seriesTitle?: string
    seasonNumber?: number
    episodeNumber?: number
    durationMs?: number
    mode: PlaybackInfo['mode']
    live: boolean
    externalIds: Record<string, string>
  }
  readonly video: HTMLVideoElement
  currentTime: number
  readonly duration: number
  readonly paused: boolean
  play(): void
  pause(): void
  addControl(options: {
    name: string
    position: 'left' | 'right'
    label: string
    icon?: string
    text?: string
    onClick(): void
  }): Disposable
  addSetting(options: {
    name: string
    label: string
    type: 'switch' | 'select'
    value: boolean | string
    options?: { value: string; label: string }[]
    onChange(value: boolean | string): void
  }): Disposable
  addLayer(options: { name: string; element: HTMLElement; interactive?: boolean }): Disposable
  notice(text: string): void
  on(event: PlayerEvent, handler: (value?: unknown) => void): Disposable
}

type PlayerEvent =
  | 'play'
  | 'pause'
  | 'seeking'
  | 'seeked'
  | 'timeupdate'
  | 'ended'
  | 'ratechange'
  | 'fullscreen'
  | 'controls'
  | 'destroy'

interface Loaded {
  plugin: BrowserPlugin
  creators: CreateHandler[]
  /** 停止监听语言与外观变化。 */
  stop: Cleanup
}

export type PluginControl = Parameters<PlayerHandle['addControl']>[0]
export type PluginSetting = Parameters<PlayerHandle['addSetting']>[0]
type PluginLayer = Parameters<PlayerHandle['addLayer']>[0]

/** 每个播放器独立持有。插件传来的 DOM 与回调保留原始身份。 */
export function createExtensions() {
  return {
    controls: shallowReactive(new Map<string, PluginControl>()),
    settings: shallowReactive(new Map<string, PluginSetting>()),
    layers: shallowReactive(new Map<string, PluginLayer>()),
  }
}
export type Extensions = ReturnType<typeof createExtensions>

export interface PlayerTarget {
  video: HTMLVideoElement
  extensions: Extensions
  fullscreen: Readonly<Ref<boolean>>
  controls: Readonly<Ref<boolean>>
  info: () => PlaybackInfo
  notice: (text: string) => void
}

/** 插件自己的问题只记在控制台里，方便它的作者排查；不打扰观看者。 */
function report(id: string, what: string, reason: unknown) {
  console.warn(`[plugin ${id}] ${what}`, reason)
}

/** 把插件的回调包一层：它抛出的错误不会传到播放器里。 */
function guarded<A extends unknown[]>(id: string, what: string, fn: (...args: A) => unknown) {
  return (...args: A): unknown => {
    try {
      const result = fn(...args)
      if (result instanceof Promise) result.catch((reason: unknown) => report(id, what, reason))
      return result
    } catch (reason) {
      report(id, what, reason)
      return undefined
    }
  }
}

function fill(text: string, params?: Record<string, string | number>): string {
  if (!params) return text
  return text.replace(/\{(\w+)\}/g, (whole, key: string) => (key in params ? String(params[key]) : whole))
}

async function fetchContext(id: string): Promise<ServerContext> {
  const response = await fetch(`/api/plugins/${encodeURIComponent(id)}/context`, {
    credentials: 'same-origin',
    headers: { 'X-Requested-With': 'CineSail' },
  })
  if (!response.ok) throw new Error(`context request failed (${response.status})`)
  return (await response.json()) as ServerContext
}

/** 调用插件自己的服务端方法。插件抛出的错误原样交还给它的浏览器端代码。 */
async function rpc(id: string, method: string, params: unknown): Promise<unknown> {
  const response = await fetch(`/api/plugins/${encodeURIComponent(id)}/rpc/${encodeURIComponent(method)}`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'X-Requested-With': 'CineSail', 'Content-Type': 'application/json' },
    body: JSON.stringify({ params: params ?? null }),
  })
  const body = (await response.json().catch(() => null)) as {
    result?: unknown
    error?: { code?: string; message?: string }
  } | null
  if (!response.ok) {
    const failure = new Error(body?.error?.message || `rpc failed (${response.status})`)
    failure.name = body?.error?.code ?? 'internal'
    throw failure
  }
  return body?.result
}

/** 保存在访问者浏览器本地的小数据，按插件隔离。浏览器不让保存时（隐私模式、空间已满）静默放弃。 */
function localStore(id: string) {
  const prefix = `cs_plugin:${id}:`
  return {
    get(key: string): unknown {
      try {
        const raw = localStorage.getItem(prefix + key)
        return raw === null ? undefined : (JSON.parse(raw) as unknown)
      } catch {
        return undefined
      }
    },
    set(key: string, value: unknown): void {
      try {
        localStorage.setItem(prefix + key, JSON.stringify(value))
      } catch {
        // 存不下就算了。
      }
    },
    remove(key: string): void {
      try {
        localStorage.removeItem(prefix + key)
      } catch {
        // 同上。
      }
    },
  }
}

export type BrowserContext = ReturnType<typeof createContext>['ctx']
type EntryModule = { activate?: (ctx: BrowserContext) => unknown }
/** 取入口模块的办法；测试里换成假的。 */
export type Importer = (entry: string) => Promise<EntryModule>
const importEntry: Importer = (entry) => import(/* @vite-ignore */ entry) as Promise<EntryModule>

function createContext(plugin: BrowserPlugin, context: ServerContext) {
  const creators: CreateHandler[] = []
  const listeners = {
    localechange: new Set<(value: string) => void>(),
    themechange: new Set<(value: string) => void>(),
  }
  const stop = watch([lang, theme], ([nextLang, nextTheme], [oldLang, oldTheme]) => {
    if (nextLang !== oldLang) for (const handler of listeners.localechange) handler(nextLang)
    if (nextTheme !== oldTheme) for (const handler of listeners.themechange) handler(nextTheme)
  })
  const ctx = {
    apiVersion: API_VERSION,
    plugin: { id: plugin.id, version: plugin.version },
    has: (feature: string) => features.has(feature),
    config: Object.freeze({ ...context.config }),
    get locale() {
      return lang.value
    },
    get theme() {
      return theme.value
    },
    t(key: string, params?: Record<string, string | number>): string {
      const locales = context.locales ?? {}
      const id = lang.value
      const text = locales[id]?.[key] ?? locales[id.split('-')[0] ?? '']?.[key] ?? locales.en?.[key]
      return text === undefined ? key : fill(text, params)
    },
    rpc: (method: string, params?: unknown) => rpc(plugin.id, method, params),
    storage: localStore(plugin.id),
    on(event: 'localechange' | 'themechange', handler: (value: string) => void): Cleanup {
      const set = listeners[event]
      if (!set || typeof handler !== 'function') return () => undefined
      const safe = guarded(plugin.id, event, handler) as (value: string) => void
      set.add(safe)
      return () => set.delete(safe)
    },
    player: {
      onCreate(handler: CreateHandler) {
        if (typeof handler === 'function') creators.push(handler)
      },
    },
  }
  return { ctx, creators, stop }
}

async function activate(plugin: BrowserPlugin, module: EntryModule, context: ServerContext): Promise<Loaded> {
  if (typeof module.activate !== 'function') throw new Error('the entry module does not export activate')
  const { ctx, creators, stop } = createContext(plugin, context)
  try {
    await module.activate(ctx)
  } catch (reason) {
    stop()
    throw reason
  }
  return { plugin, creators, stop }
}

/** 按入口地址记着已经加载过的插件：地址里带版本，升级后是一个新地址。失败的记成 undefined。 */
const loaded = new Map<string, Promise<Loaded | undefined>>()
/** 现在应该生效的插件，按后台排好的顺序。 */
let wanted: BrowserPlugin[] = []

/**
 * 加载启动数据里列出的插件。可以重复调用：已经加载过的不会再加载；
 * 清单里已经没有的插件（被停用、卸载）之后不再接到新的播放器。
 */
export function loadPlugins(
  list: readonly BrowserPlugin[] | undefined,
  importer: Importer = importEntry,
): void {
  wanted = [...(list ?? [])]
  let previous: Promise<Loaded | undefined> | undefined
  for (const plugin of wanted) {
    const cached = loaded.get(plugin.entry)
    if (cached) {
      previous = cached
      continue
    }
    // 并行取入口和配置，按管理员的排序激活。加载失败的项也要等前一项，避免后面的按钮插队。
    const failed = (reason: unknown) => {
      report(plugin.id, 'could not be loaded', reason)
      return undefined
    }
    const prepare = async () => Promise.all([importer(plugin.entry), fetchContext(plugin.id)])
    previous = Promise.all([previous, prepare().catch(failed)]).then(([, files]) =>
      files ? activate(plugin, ...files).catch(failed) : undefined,
    )
    loaded.set(plugin.entry, previous)
  }
}

function buildHandle(
  id: string,
  target: PlayerTarget,
  cleanups: Cleanup[],
  active: () => boolean,
): PlayerHandle {
  const { video, extensions } = target
  const once = (dispose: Cleanup): Disposable => {
    let done = false
    const run = () => {
      if (done) return
      done = true
      try {
        dispose()
      } catch {
        // 播放器已经销毁时移除会失败，不要紧。
      }
    }
    if (active()) cleanups.push(run)
    else run()
    return { dispose: run }
  }
  const destroyers = new Set<() => unknown>()
  cleanups.push(() => {
    for (const handler of destroyers) handler()
    destroyers.clear()
  })
  function register<T extends { name: string }>(items: Map<string, T>, item: T) {
    // 名字只在同一个插件内去重。旧句柄不能删除后来注册的同名控件。
    const key = `csp-${id}:${item.name}`
    if (active()) items.set(key, item)
    return once(() => {
      if (items.get(key) === item) items.delete(key)
    })
  }
  return {
    get info() {
      const info = target.info()
      const episode = info.item.type === 'episode'
      return {
        itemId: info.item.id,
        type: info.item.type as 'movie' | 'episode' | 'video',
        title: episode ? (info.item.episodeTitle ?? '') : info.item.title,
        seriesTitle: episode ? info.item.title : undefined,
        seasonNumber: episode ? info.item.season : undefined,
        episodeNumber: episode ? info.item.episode : undefined,
        durationMs: info.durationMs,
        mode: info.mode,
        live: info.live,
        externalIds: { ...info.item.externalIds },
      }
    },
    video,
    get currentTime() {
      return video.currentTime
    },
    set currentTime(seconds: number) {
      if (active() && Number.isFinite(seconds)) video.currentTime = Math.max(0, seconds)
    },
    get duration() {
      return Number.isFinite(video.duration) ? video.duration : 0
    },
    get paused() {
      return video.paused
    },
    play() {
      if (active()) void video.play().catch(() => undefined)
    },
    pause() {
      if (active()) video.pause()
    },
    addControl(options) {
      return register(extensions.controls, {
        ...options,
        onClick: guarded(id, `control ${options.name}`, () => options.onClick()),
      })
    },
    addSetting(options) {
      const change = guarded(id, `setting ${options.name}`, (value: boolean | string) =>
        options.onChange(value),
      )
      const setting = shallowReactive({
        ...options,
        onChange(value: boolean | string) {
          setting.value = value
          change(value)
        },
      })
      return register(extensions.settings, setting)
    },
    addLayer(options) {
      return register(extensions.layers, { ...options })
    },
    notice(text) {
      if (active()) target.notice(String(text))
    },
    on(event, handler) {
      const safe = guarded(id, `event ${event}`, handler)
      if (event === 'destroy') {
        if (active()) destroyers.add(safe)
        return { dispose: () => void destroyers.delete(safe) }
      }
      if (event === 'fullscreen' || event === 'controls') {
        return once(watch(target[event], (value) => safe(value), { flush: 'sync' }))
      }
      const listener = () => safe(undefined)
      video.addEventListener(event, listener)
      return once(() => video.removeEventListener(event, listener))
    },
  }
}

/**
 * 每次播放独立挂载。ready 在本次清单的创建回调处理完毕后完成，不阻塞起播。
 * 换集或离开可立即 detach，无需等还在下载的插件。
 */
export function attachPlayer(target: PlayerTarget) {
  const cleanups: Cleanup[] = []
  let detached = false
  async function mount() {
    for (const plugin of wanted) {
      const entry = await loaded.get(plugin.entry)
      if (detached) return
      if (!entry) continue
      const handle = buildHandle(plugin.id, target, cleanups, () => !detached)
      for (const create of entry.creators) {
        const cleanup = guarded(plugin.id, 'onCreate', create)(handle)
        if (typeof cleanup === 'function') cleanups.push(guarded(plugin.id, 'cleanup', cleanup as Cleanup))
      }
    }
  }
  function detach() {
    if (detached) return
    detached = true
    // 逆序清理：先执行插件返回的清理，再释放界面和事件，最后通知 destroy。
    for (const cleanup of cleanups.splice(0).reverse()) cleanup()
  }
  return { ready: mount(), detach }
}

/** 测试用：忘掉已经加载的插件。 */
export function resetPlugins(): void {
  for (const entry of loaded.values()) void entry.then((plugin) => plugin?.stop())
  loaded.clear()
  wanted = []
}

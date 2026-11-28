import type Artplayer from 'artplayer'
import { watch } from 'vue'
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
  readonly art: unknown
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

/** 播放器交给宿主的东西：底层实例、当前播放的资料、显示短提示的办法。 */
export interface PlayerTarget {
  art: Artplayer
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

type EntryModule = { activate?: (ctx: unknown) => unknown }
/** 取入口模块的办法；测试里换成假的。 */
export type Importer = (entry: string) => Promise<EntryModule>
const importEntry: Importer = (entry) => import(/* @vite-ignore */ entry) as Promise<EntryModule>

async function activate(plugin: BrowserPlugin, importer: Importer): Promise<Loaded> {
  const [module, context] = await Promise.all([importer(plugin.entry), fetchContext(plugin.id)])
  if (typeof module.activate !== 'function') throw new Error('the entry module does not export activate')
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
  for (const plugin of wanted) {
    if (loaded.has(plugin.entry)) continue
    loaded.set(
      plugin.entry,
      activate(plugin, importer).catch((reason: unknown) => {
        report(plugin.id, 'could not be loaded', reason)
        return undefined
      }),
    )
  }
}

function safeName(id: string, name: string): string {
  return `csp-${id}-${String(name)}`.replace(/[^\w-]/g, '_')
}

function escapeHTML(text: string): string {
  return text.replace(/[&<>"']/g, (char) => `&#${char.charCodeAt(0)};`)
}

function buildHandle(id: string, target: PlayerTarget, cleanups: Cleanup[]): PlayerHandle {
  const { art } = target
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
    cleanups.push(run)
    return { dispose: run }
  }
  const destroyers = new Set<() => unknown>()
  cleanups.push(() => {
    for (const handler of destroyers) handler()
    destroyers.clear()
  })
  const events: Partial<Record<PlayerEvent, string>> = {
    play: 'video:play',
    pause: 'video:pause',
    seeking: 'video:seeking',
    seeked: 'video:seeked',
    timeupdate: 'video:timeupdate',
    ended: 'video:ended',
    ratechange: 'video:ratechange',
    fullscreen: 'fullscreen',
    controls: 'control',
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
    get video() {
      return art.video
    },
    get currentTime() {
      return art.currentTime
    },
    set currentTime(seconds: number) {
      if (Number.isFinite(seconds)) art.currentTime = Math.max(0, seconds)
    },
    get duration() {
      return Number.isFinite(art.duration) ? art.duration : 0
    },
    get paused() {
      return art.video.paused
    },
    play() {
      void art.play().catch(() => undefined)
    },
    pause() {
      art.pause()
    },
    addControl(options) {
      const name = safeName(id, options.name)
      if (art.controls[name]) art.controls.remove(name)
      const label = String(options.label ?? '')
      const element = art.controls.add({
        name,
        position: options.position === 'left' ? 'left' : 'right',
        // 排在网站自己的按钮之后。
        index: 30,
        html: options.icon
          ? String(options.icon)
          : `<span class="pl-ptext">${escapeHTML(String(options.text ?? label))}</span>`,
        tooltip: label,
        click: guarded(id, `control ${options.name}`, () => options.onClick()),
      })
      // 先登记回收，再做其余的事：后面即使出错，按钮也会随播放器一起移除。
      const disposable = once(() => art.controls.remove(name))
      const node = element as HTMLElement | undefined
      if (node && typeof node.setAttribute === 'function') {
        node.setAttribute('role', 'button')
        node.setAttribute('aria-label', label)
      }
      return disposable
    },
    addSetting(options) {
      const name = safeName(id, options.name)
      if (art.setting.find(name)) art.setting.remove(name)
      const change = guarded(id, `setting ${options.name}`, (value: boolean | string) =>
        options.onChange(value),
      )
      const label = escapeHTML(String(options.label ?? ''))
      if (options.type === 'switch') {
        art.setting.add({
          name,
          html: label,
          switch: options.value === true,
          onSwitch(item) {
            const next = !item.switch
            change(next)
            return next
          },
        })
      } else {
        const choices = options.options ?? []
        const current = choices.find((choice) => choice.value === options.value)
        art.setting.add({
          name,
          html: label,
          tooltip: escapeHTML(current?.label ?? ''),
          selector: choices.map((choice) => ({
            html: escapeHTML(choice.label),
            value: choice.value,
            default: choice.value === options.value,
          })),
          onSelect(item) {
            change(String(item.value))
            return item.html as string
          },
        })
      }
      return once(() => art.setting.remove(name))
    },
    addLayer(options) {
      const name = safeName(id, options.name)
      if (art.layers[name]) art.layers.remove(name)
      // 浮层铺满画面但不拦截点击；需要交互的浮层只让它自己的内容接收点击。
      options.element.style.pointerEvents = options.interactive ? 'auto' : 'none'
      art.layers.add({
        name,
        html: options.element,
        style: { position: 'absolute', inset: '0', pointerEvents: 'none' },
      })
      return once(() => art.layers.remove(name))
    },
    notice(text) {
      target.notice(String(text))
    },
    on(event, handler) {
      const safe = guarded(id, `event ${event}`, handler)
      if (event === 'destroy') {
        destroyers.add(safe)
        return { dispose: () => void destroyers.delete(safe) }
      }
      const native = events[event]
      if (!native) return { dispose: () => undefined }
      const listener = (value?: unknown) =>
        safe(event === 'fullscreen' || event === 'controls' ? value : undefined)
      art.on(native as 'fullscreen', listener as (state: boolean) => void)
      return once(() => art.off(native as 'fullscreen', listener as (state: boolean) => void))
    },
    get art() {
      return art
    },
  }
}

/**
 * 开始播放一个视频：把播放器交给各插件。返回的函数在这个视频结束播放（换下一个或离开）时调用，
 * 它执行各插件的清理函数，并移除它们加的全部按钮、设置项与浮层。
 */
export function attachPlayer(target: PlayerTarget): Cleanup {
  const cleanups: Cleanup[] = []
  let detached = false
  for (const plugin of wanted) {
    void loaded.get(plugin.entry)?.then((entry) => {
      if (!entry || detached) return
      const handle = buildHandle(plugin.id, target, cleanups)
      for (const create of entry.creators) {
        const cleanup = guarded(plugin.id, 'onCreate', create)(handle)
        if (typeof cleanup === 'function') cleanups.push(guarded(plugin.id, 'cleanup', cleanup as Cleanup))
      }
    })
  }
  return () => {
    if (detached) return
    detached = true
    // 先执行插件自己的清理与 destroy 事件，再移除界面元素：后登记的先执行。
    for (const cleanup of cleanups.splice(0).reverse()) cleanup()
  }
}

/** 测试用：忘掉已经加载的插件。 */
export function resetPlugins(): void {
  for (const entry of loaded.values()) void entry.then((plugin) => plugin?.stop())
  loaded.clear()
  wanted = []
}

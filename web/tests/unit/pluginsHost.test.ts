import type Artplayer from 'artplayer'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { PlaybackInfo } from '@/api/types'
import { attachPlayer, loadPlugins, resetPlugins, type PlayerHandle } from '@/plugins-host'

/** 插件拿到的 ctx：测试里只按名字取用。 */
// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Ctx = Record<string, any>

/** 只带着宿主用得到的那几样东西的假播放器。 */
function fakeArt() {
  const controls: Record<string, unknown> = {}
  const settings = new Map<string, unknown>()
  const listeners = new Map<string, Set<(value?: unknown) => void>>()
  const art = {
    video: { paused: true },
    currentTime: 12,
    duration: 100,
    controls: Object.assign(controls, {
      add(option: { name: string }) {
        controls[option.name] = option
        return undefined
      },
      remove(name: string) {
        delete controls[name]
      },
    }),
    setting: {
      find: (name: string) => settings.get(name),
      add: (option: { name: string }) => settings.set(option.name, option),
      remove: (name: string) => settings.delete(name),
    },
    layers: { add: vi.fn(), remove: vi.fn() },
    on(event: string, handler: (value?: unknown) => void) {
      if (!listeners.has(event)) listeners.set(event, new Set())
      listeners.get(event)!.add(handler)
    },
    off(event: string, handler: (value?: unknown) => void) {
      listeners.get(event)?.delete(handler)
    },
    play: () => Promise.resolve(),
    pause: vi.fn(),
  }
  const count = (event: string) => listeners.get(event)?.size ?? 0
  return { art, controls, settings, count }
}

const info = {
  item: {
    id: 7,
    type: 'episode',
    title: 'Series',
    episodeTitle: 'Pilot',
    season: 1,
    episode: 2,
    externalIds: { tmdb: '9' },
  },
  mode: 'direct',
  live: false,
  durationMs: 100_000,
} as unknown as PlaybackInfo

const plugin = (id: string) => ({
  id,
  version: '1.0.0',
  entry: `/plugins/${id}/web/index.js?v=1.0.0`,
  scopes: ['player'],
})

async function settle() {
  for (let i = 0; i < 3; i++) await new Promise((resolve) => setTimeout(resolve, 0))
}

describe('浏览器端插件宿主', () => {
  let warn: ReturnType<typeof vi.spyOn>
  beforeEach(() => {
    resetPlugins()
    warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined)
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url.endsWith('/context'))
          return new Response(
            JSON.stringify({
              config: { seconds: 85 },
              locales: { en: { skip: 'Skip {n}s' }, 'zh-CN': { skip: '跳过 {n} 秒' } },
            }),
          )
        if (url.endsWith('/rpc/boom'))
          return new Response(JSON.stringify({ error: { code: 'plugin_error', message: 'nope' } }), {
            status: 502,
          })
        return new Response(JSON.stringify({ result: { ok: true } }))
      }),
    )
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    warn.mockRestore()
  })

  it('把播放器交给插件，并在结束时收回它加的东西', async () => {
    let handle: PlayerHandle | undefined
    let ctx: Ctx = {}
    const cleaned = vi.fn()
    const destroyed = vi.fn()
    const clicked = vi.fn()
    loadPlugins([plugin('demo.skip')], async () => ({
      activate(context: unknown) {
        ctx = context as Ctx
        ctx.player.onCreate((player: PlayerHandle) => {
          handle = player
          player.addControl({
            name: 'skip',
            position: 'right',
            label: ctx.t('skip', { n: 85 }),
            onClick: clicked,
          })
          player.addSetting({
            name: 'auto',
            label: 'Auto',
            type: 'switch',
            value: false,
            onChange: () => undefined,
          })
          player.on('timeupdate', () => undefined)
          player.on('destroy', destroyed)
          return cleaned
        })
      },
    }))
    const { art, controls, settings, count } = fakeArt()
    const notice = vi.fn()
    const detach = attachPlayer({ art: art as unknown as Artplayer, info: () => info, notice })
    await settle()

    expect(ctx.apiVersion).toBe(1)
    expect(ctx.plugin).toEqual({ id: 'demo.skip', version: '1.0.0' })
    expect(ctx.config).toEqual({ seconds: 85 })
    expect(ctx.has('anything')).toBe(false)
    expect(ctx.t('missing')).toBe('missing')
    expect(await ctx.rpc('hello', { a: 1 })).toEqual({ ok: true })
    await expect(ctx.rpc('boom')).rejects.toThrow('nope')

    expect(handle?.info).toMatchObject({
      itemId: 7,
      type: 'episode',
      title: 'Pilot',
      seriesTitle: 'Series',
      seasonNumber: 1,
      episodeNumber: 2,
      externalIds: { tmdb: '9' },
    })
    expect(handle?.currentTime).toBe(12)
    handle!.currentTime = 40
    expect(art.currentTime).toBe(40)
    handle!.notice('hi')
    expect(notice).toHaveBeenCalledWith('hi')

    const control = controls['csp-demo_skip-skip'] as { tooltip: string; click: () => void }
    expect(control.tooltip).toMatch(/85/)
    control.click()
    expect(clicked).toHaveBeenCalled()
    expect(settings.has('csp-demo_skip-auto')).toBe(true)
    expect(count('video:timeupdate')).toBe(1)

    detach()
    expect(cleaned).toHaveBeenCalledTimes(1)
    expect(destroyed).toHaveBeenCalledTimes(1)
    expect(controls['csp-demo_skip-skip']).toBeUndefined()
    expect(settings.size).toBe(0)
    expect(count('video:timeupdate')).toBe(0)
  })

  it('一个插件失败不影响别的插件和播放器', async () => {
    const good = vi.fn()
    loadPlugins(
      [plugin('bad.load'), plugin('bad.activate'), plugin('bad.create'), plugin('good.one')],
      async (entry) => {
        if (entry.includes('bad.load')) throw new Error('404')
        if (entry.includes('bad.activate'))
          return {
            activate() {
              throw new Error('activate failed')
            },
          }
        if (entry.includes('bad.create'))
          return {
            activate(ctx: unknown) {
              ;(ctx as Ctx).player.onCreate((player: PlayerHandle) => {
                player.addControl({
                  name: 'x',
                  position: 'left',
                  label: 'X',
                  onClick() {
                    throw new Error('click failed')
                  },
                })
                throw new Error('create failed')
              })
            },
          }
        return { activate: (ctx: unknown) => (ctx as Ctx).player.onCreate(good) }
      },
    )
    const { art, controls } = fakeArt()
    const detach = attachPlayer({
      art: art as unknown as Artplayer,
      info: () => info,
      notice: () => undefined,
    })
    await settle()
    expect(good).toHaveBeenCalledTimes(1)
    // 插件回调里抛出的错误被接住，不会传到播放器里。
    expect(() => (controls['csp-bad_create-x'] as { click: () => void }).click()).not.toThrow()
    expect(warn).toHaveBeenCalled()
    expect(() => detach()).not.toThrow()
    expect(controls['csp-bad_create-x']).toBeUndefined()
  })

  it('停用的插件不再接到新的播放器，也不重复加载', async () => {
    const created = vi.fn()
    const importer = vi.fn(async () => ({
      activate: (ctx: unknown) => (ctx as Ctx).player.onCreate(created),
    }))
    loadPlugins([plugin('demo.a')], importer)
    loadPlugins([plugin('demo.a')], importer)
    expect(importer).toHaveBeenCalledTimes(1)
    loadPlugins([], importer)
    const { art } = fakeArt()
    attachPlayer({ art: art as unknown as Artplayer, info: () => info, notice: () => undefined })()
    await settle()
    expect(created).not.toHaveBeenCalled()
  })
})

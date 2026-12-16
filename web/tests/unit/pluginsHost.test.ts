import { ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { PlaybackInfo } from '@/api/types'
import {
  attachPlayer,
  createExtensions,
  loadPlugins,
  resetPlugins,
  type BrowserContext,
  type PlayerHandle,
} from '@/plugins-host'

function fakePlayer() {
  const video = Object.assign(new EventTarget(), {
    paused: true,
    currentTime: 12,
    duration: 100,
    play: vi.fn(async () => undefined),
    pause: vi.fn(),
  }) as unknown as HTMLVideoElement
  return {
    video,
    controls: ref(true),
    fullscreen: ref(false),
    extensions: createExtensions(),
    info: () => info,
    notice: vi.fn(),
  }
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
    let ctx!: BrowserContext
    const cleaned = vi.fn()
    const destroyed = vi.fn()
    const clicked = vi.fn()
    loadPlugins([plugin('demo.skip')], async () => ({
      activate(context) {
        ctx = context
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
    const target = fakePlayer()
    const { controls, settings } = target.extensions
    const { ready, detach } = attachPlayer(target)
    await ready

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
    expect(target.video.currentTime).toBe(40)
    handle!.notice('hi')
    expect(target.notice).toHaveBeenCalledWith('hi')

    const control = controls.get('csp-demo.skip:skip')!
    expect(control.label).toMatch(/85/)
    control.onClick()
    expect(clicked).toHaveBeenCalled()
    const setting = settings.get('csp-demo.skip:auto')!
    setting.onChange(true)
    expect(setting.value).toBe(true)
    const event = vi.fn()
    handle!.on('timeupdate', event)
    handle!.on('fullscreen', event)
    handle!.on('controls', event)
    target.video.dispatchEvent(new Event('timeupdate'))
    target.fullscreen.value = true
    target.controls.value = false
    expect(event.mock.calls).toEqual([[undefined], [true], [false]])

    detach()
    detach()
    expect(cleaned).toHaveBeenCalledTimes(1)
    expect(destroyed).toHaveBeenCalledTimes(1)
    expect(controls.size).toBe(0)
    expect(settings.size).toBe(0)
    target.video.dispatchEvent(new Event('timeupdate'))
    target.fullscreen.value = false
    target.controls.value = true
    expect(event).toHaveBeenCalledTimes(3)
  })

  it('同名替换、主动移除、交互浮层与换集后的迟到回调互不干扰', async () => {
    let handle: PlayerHandle | undefined
    loadPlugins([plugin('a')], async () => ({
      activate(ctx) {
        ctx.player.onCreate((player) => {
          handle = player
        })
      },
    }))
    const target = fakePlayer()
    const { ready, detach } = attachPlayer(target)
    await ready
    const element = {} as HTMLElement
    const overlay = { name: 'hint', element }
    const old = handle!.addLayer(overlay)
    const next = handle!.addLayer({ ...overlay, interactive: true })
    old.dispose()
    expect(target.extensions.layers.get('csp-a:hint')?.interactive).toBe(true)
    next.dispose()
    expect(target.extensions.layers.size).toBe(0)
    handle!.addLayer(overlay)
    expect(target.extensions.layers.get('csp-a:hint')?.element).toBe(element)
    const change = vi.fn()
    handle!.addSetting({
      name: 'mode',
      type: 'select',
      label: 'Mode',
      value: 'a',
      options: [{ value: 'b', label: 'B' }],
      onChange: change,
    })
    const mode = target.extensions.settings.get('csp-a:mode')!
    mode.onChange('b')
    expect(mode.value).toBe('b')
    expect(change).toHaveBeenCalledWith('b')
    const remove = handle!.on('pause', change)
    remove.dispose()
    target.video.dispatchEvent(new Event('pause'))
    expect(change).toHaveBeenCalledTimes(1)
    detach()
    handle!.addLayer(overlay)
    expect(target.extensions.layers.size).toBe(0)
    expect(target.extensions.settings.size).toBe(0)
  })

  it('按后台顺序激活与挂载，加载完成前已经离开的播放页不会收到控件', async () => {
    const order: string[] = []
    let resume!: () => void
    const slow = new Promise<void>((resolve) => (resume = resolve))
    loadPlugins([plugin('slow'), plugin('missing'), plugin('fast')], async (entry) => {
      if (entry.includes('slow')) await slow
      if (entry.includes('missing')) throw new Error('404')
      return {
        activate(ctx) {
          const label = ctx.plugin.id
          order.push(label)
          ctx.player.onCreate((player: PlayerHandle) => {
            player.addControl({ name: 'demo', position: 'left', label, onClick: vi.fn() })
          })
        },
      }
    })
    const old = fakePlayer()
    const previous = attachPlayer(old)
    previous.detach()
    const target = fakePlayer()
    const { ready, detach } = attachPlayer(target)
    expect(order).toEqual([])
    resume()
    await Promise.all([previous.ready, ready])
    expect(order).toEqual(['slow', 'fast'])
    expect(old.extensions.controls.size).toBe(0)
    expect([...target.extensions.controls.values()].map((item) => item.label)).toEqual(order)
    detach()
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
            activate(ctx) {
              ctx.player.onCreate((player) => {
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
        return { activate: (ctx) => ctx.player.onCreate(good) }
      },
    )
    const target = fakePlayer()
    const { controls } = target.extensions
    const { ready, detach } = attachPlayer(target)
    await ready
    expect(good).toHaveBeenCalledTimes(1)
    // 插件回调里抛出的错误被接住，不会传到播放器里。
    expect(() => controls.get('csp-bad.create:x')!.onClick()).not.toThrow()
    expect(warn).toHaveBeenCalled()
    expect(() => detach()).not.toThrow()
    expect(controls.get('csp-bad.create:x')).toBeUndefined()
  })

  it('停用的插件不再接到新的播放器，也不重复加载', async () => {
    const created = vi.fn()
    const importer = vi.fn(async () => ({
      activate: (ctx: BrowserContext) => ctx.player.onCreate(created),
    }))
    loadPlugins([plugin('demo.a')], importer)
    loadPlugins([plugin('demo.a')], importer)
    expect(importer).toHaveBeenCalledTimes(1)
    const first = attachPlayer(fakePlayer())
    await first.ready
    expect(created).toHaveBeenCalledTimes(1)
    first.detach()
    loadPlugins([], importer)
    const { ready, detach } = attachPlayer(fakePlayer())
    await ready
    expect(created).toHaveBeenCalledTimes(1)
    detach()
  })
})

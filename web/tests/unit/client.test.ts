import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, onApiError, post, request } from '@/api/client'

afterEach(() => vi.unstubAllGlobals())

describe('API client', () => {
  it('sends JSON with the CSRF header and uses browser cookies', async () => {
    const fetch = vi
      .fn()
      .mockResolvedValue(new Response(JSON.stringify({ user: { id: 1 } }), { status: 200 }))
    vi.stubGlobal('fetch', fetch)
    expect(await post('/api/auth/login', { username: 'admin' })).toEqual({ user: { id: 1 } })
    expect(fetch).toHaveBeenCalledWith(
      '/api/auth/login',
      expect.objectContaining({
        credentials: 'same-origin',
        body: '{"username":"admin"}',
        headers: expect.objectContaining({
          'X-Requested-With': 'CineSail',
          'Content-Type': 'application/json',
        }),
      }),
    )
  })
  it('keeps stable field errors and retry timing while hiding the server message', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify({
            error: { code: 'rate_limited', message: 'internal detail', fields: { password: 'too_short' } },
          }),
          { status: 429, headers: { 'Retry-After': '900' } },
        ),
      ),
    )
    await expect(request('/api/auth/login')).rejects.toMatchObject({
      code: 'rate_limited',
      status: 429,
      fields: { password: 'too_short' },
      retryAfter: 900,
      message: 'rate_limited',
    })
  })
  it('reports a refused console request so the app can leave the console', async () => {
    const seen: string[] = []
    onApiError((error, path) => seen.push(error.code + ' ' + path))
    const refuse = () =>
      vi.stubGlobal(
        'fetch',
        vi
          .fn()
          .mockResolvedValue(new Response(JSON.stringify({ error: { code: 'forbidden' } }), { status: 403 })),
      )
    refuse()
    await expect(request('/api/console/overview')).rejects.toMatchObject({ code: 'forbidden' })
    refuse()
    // 前台的"无权执行"（例如没有转码权限）不是登录状态的问题，不触发全局处理。
    await expect(request('/api/playback/start')).rejects.toMatchObject({ code: 'forbidden' })
    expect(seen).toEqual(['forbidden /api/console/overview'])
    onApiError(() => {})
  })
  it('accepts an empty successful response', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(null, { status: 204 })))
    expect(await post('/api/auth/logout', {})).toBeUndefined()
  })
  it('retries an idempotent update once only for an explicit database lock', async () => {
    const busy = () =>
      new Response(JSON.stringify({ error: { code: 'busy', detail: { reason: 'database_busy' } } }), {
        status: 503,
      })
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(busy())
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', fetch)
    const path = '/api/me/favorites/1'
    await request(path, { method: 'PUT' })
    expect(fetch).toHaveBeenCalledTimes(2)
    fetch.mockClear().mockImplementation(() => Promise.resolve(busy()))
    await expect(request(path)).rejects.toMatchObject({ code: 'busy' })
    expect(fetch).toHaveBeenCalledTimes(2)
    fetch.mockClear()
    await expect(post('/api/console/backups', {})).rejects.toMatchObject({ code: 'busy' })
    expect(fetch).toHaveBeenCalledTimes(1)
    fetch
      .mockClear()
      .mockResolvedValueOnce(new Response(JSON.stringify({ error: { code: 'busy' } }), { status: 503 }))
    await expect(request(path)).rejects.toMatchObject({ code: 'busy' })
    expect(fetch).toHaveBeenCalledTimes(1)
  })
  it('distinguishes a network failure from an intentional cancellation', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('connection refused')))
    await expect(request('/api/bootstrap')).rejects.toBeInstanceOf(ApiError)
    await expect(request('/api/bootstrap')).rejects.toMatchObject({ code: 'network' })
    const abort = new DOMException('cancelled', 'AbortError')
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(abort))
    await expect(request('/api/bootstrap')).rejects.toBe(abort)
  })
})

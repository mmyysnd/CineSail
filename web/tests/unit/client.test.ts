import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, post, request } from '@/api/client'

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
  it('accepts an empty successful response', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(null, { status: 204 })))
    expect(await post('/api/auth/logout', {})).toBeUndefined()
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

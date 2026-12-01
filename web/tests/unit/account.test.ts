import { describe, expect, it } from 'vitest'
import type { Bootstrap, SessionUser } from '@/api/types'
import { consoleNext, routeRedirect } from '@/router'
import { safeNext } from '@/utils/account'

const user: SessionUser = {
  id: 1,
  username: 'admin',
  displayName: 'Admin',
  role: 'admin',
  mustChangePassword: false,
}
const state: Pick<Bootstrap, 'setupDone' | 'user' | 'access' | 'canBrowse'> = {
  setupDone: true,
  user: null,
  access: { guest: false, registration: false },
  canBrowse: false,
}

describe('account routes', () => {
  it('sends every initial route to setup and closes setup afterwards', () => {
    for (const path of ['/', '/login', '/register', '/unknown', '/console'])
      expect(routeRedirect({ ...state, setupDone: false }, path)).toBe('/setup')
    expect(routeRedirect({ ...state, setupDone: false }, '/setup')).toBeUndefined()
    expect(routeRedirect(state, '/setup')).toBe('/')
  })
  it('keeps a temporary-password user on the password screen', () => {
    const temporary = { ...state, user: { ...user, mustChangePassword: true }, canBrowse: true }
    for (const path of ['/', '/login', '/setup', '/unknown'])
      expect(routeRedirect(temporary, path)).toBe('/me/password')
    expect(routeRedirect(temporary, '/me/password')).toBeUndefined()
  })
  it('respects guest viewing, registration, and return destinations', () => {
    expect(routeRedirect(state, '/unknown', '/unknown?q=1')).toBe('/login?next=%2Funknown%3Fq%3D1')
    expect(
      routeRedirect({ ...state, canBrowse: true, access: { guest: true, registration: false } }, '/'),
    ).toBeUndefined()
    expect(routeRedirect(state, '/register')).toBe('/login')
    expect(
      routeRedirect({ ...state, access: { guest: false, registration: true } }, '/register'),
    ).toBeUndefined()
    expect(routeRedirect({ ...state, user, canBrowse: true }, '/login', '/login', '/item/12')).toBe(
      '/item/12',
    )
  })
})

describe('console routes', () => {
  const ordinary = { ...state, user: { ...user, role: 'user' as const }, canBrowse: true }
  const admin = { ...state, user, canBrowse: true }
  it('keeps everyone but administrators at the console sign-in', () => {
    for (const visitor of [state, { ...state, canBrowse: true }, ordinary]) {
      expect(routeRedirect(visitor, '/console')).toBe('/console/login?next=%2Fconsole')
      expect(routeRedirect(visitor, '/console/libraries', '/console/libraries?new=1')).toBe(
        '/console/login?next=%2Fconsole%2Flibraries%3Fnew%3D1',
      )
      expect(routeRedirect(visitor, '/console/playback')).toBe('/console/login?next=%2Fconsole%2Fplayback')
      expect(routeRedirect(visitor, '/console/login')).toBeUndefined()
    }
  })
  it('lets an administrator in and skips the sign-in page', () => {
    expect(routeRedirect(admin, '/console')).toBeUndefined()
    expect(routeRedirect(admin, '/console/libraries')).toBeUndefined()
    expect(routeRedirect(admin, '/console/playback')).toBeUndefined()
    expect(routeRedirect(admin, '/console/login')).toBe('/console')
    expect(routeRedirect(admin, '/console/login', '/console/login', '/console/libraries')).toBe(
      '/console/libraries',
    )
    expect(routeRedirect(admin, '/console/login', '/console/login', '/console/playback')).toBe(
      '/console/playback',
    )
  })
  it('asks for a new password before the console when the password is temporary', () => {
    const temporary = { ...admin, user: { ...user, mustChangePassword: true } }
    expect(routeRedirect(temporary, '/console')).toBe('/me/password')
  })
  it('only returns to addresses inside the console after signing in', () => {
    expect(consoleNext('/console/libraries?new=1')).toBe('/console/libraries?new=1')
    expect(consoleNext('/console/playback')).toBe('/console/playback')
    expect(consoleNext('/console')).toBe('/console')
    for (const raw of [
      undefined,
      '/',
      '/item/3',
      '/console/login',
      '/console/login?next=/console',
      '/consolex',
      '//evil.example/console',
      'https://evil.example/console',
    ])
      expect(consoleNext(raw)).toBe('/console')
  })
})

describe('return path validation', () => {
  it.each([
    'https://example.com',
    '//example.com',
    '/\\example.com',
    '/%2fexample.com',
    '/%5cexample.com',
    '/a\n',
    '/%00',
    '/%',
    '/login',
    '/register?next=/',
    '/setup',
  ])('rejects %j', (value) => expect(safeNext(value)).toBe('/'))
  it('preserves a local path, query and fragment', () =>
    expect(safeNext('/item/12?x=1#episode')).toBe('/item/12?x=1#episode'))
})

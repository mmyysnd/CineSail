import { describe, expect, it } from 'vitest'
import type { Bootstrap, SessionUser } from '@/api/types'
import { routeRedirect } from '@/router'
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

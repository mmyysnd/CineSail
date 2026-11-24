import { describe, expect, it } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import { createAppRouter } from '@/router'

describe('router', () => {
  it('resolves the root path to the home page', () => {
    const router = createAppRouter(createMemoryHistory(), false)
    expect(router.resolve('/').name).toBe('home')
  })

  it('shows the not-found page for unknown addresses and keeps the address', async () => {
    const router = createAppRouter(createMemoryHistory(), false)
    await router.push('/no/such/page')
    expect(router.currentRoute.value.name).toBe('not-found')
    expect(router.currentRoute.value.path).toBe('/no/such/page')
  })
})

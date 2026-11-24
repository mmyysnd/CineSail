import { describe, expect, it } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import { createAppRouter } from '@/router'

describe('router', () => {
  it('resolves the root path to the home page', () => {
    const router = createAppRouter(createMemoryHistory())
    expect(router.resolve('/').name).toBe('home')
  })

  it('sends unknown addresses back to the home page', async () => {
    const router = createAppRouter(createMemoryHistory())
    await router.push('/no/such/page')
    expect(router.currentRoute.value.name).toBe('home')
    expect(router.currentRoute.value.path).toBe('/')
  })
})

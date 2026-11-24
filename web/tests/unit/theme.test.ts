import { describe, expect, it } from 'vitest'
import { normalizeChoice, resolveTheme, themes } from '@/theme'

describe('theme', () => {
  it('accepts registered themes and "auto", and nothing else', () => {
    expect(normalizeChoice('dark')).toBe('dark')
    expect(normalizeChoice('light')).toBe('light')
    expect(normalizeChoice('auto')).toBe('auto')
    expect(normalizeChoice('sepia')).toBeNull()
    expect(normalizeChoice('')).toBeNull()
    expect(normalizeChoice(null)).toBeNull()
    expect(normalizeChoice(undefined)).toBeNull()
  })

  it('follows the system only when the choice is "auto"', () => {
    expect(resolveTheme('auto', true)).toBe('light')
    expect(resolveTheme('auto', false)).toBe('dark')
    expect(resolveTheme('dark', true)).toBe('dark')
    expect(resolveTheme('light', false)).toBe('light')
  })

  it('registers the dark and light themes', () => {
    expect(themes.map((x) => x.id)).toEqual(['dark', 'light'])
  })
})

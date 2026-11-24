import { beforeEach, describe, expect, it } from 'vitest'
import {
  addMessages,
  baseLang,
  lang,
  languages,
  matchLanguage,
  pickLanguage,
  setLang,
  t,
  tn,
  translate,
} from '@/i18n'

describe('choosing a language', () => {
  it('matches a browser tag to a registered language', () => {
    expect(matchLanguage('en')).toBe('en')
    expect(matchLanguage('en-US')).toBe('en')
    expect(matchLanguage('ZH-cn')).toBe('zh-CN')
    expect(matchLanguage('zh-TW')).toBe('zh-CN')
    expect(matchLanguage('fr-FR')).toBeNull()
    expect(matchLanguage('')).toBeNull()
    expect(matchLanguage(null)).toBeNull()
  })

  it('prefers the saved choice, then the browser, then the site default', () => {
    expect(pickLanguage('en', ['zh-CN'], 'zh-CN')).toBe('en')
    expect(pickLanguage(null, ['fr-FR', 'en-GB'], 'zh-CN')).toBe('en')
    expect(pickLanguage(null, ['fr-FR'], 'en')).toBe('en')
    expect(pickLanguage(null, [], 'zh-CN')).toBe('zh-CN')
  })

  it('ignores a saved value that is not a registered language', () => {
    expect(pickLanguage('klingon', ['en-US'], 'zh-CN')).toBe('en')
    expect(pickLanguage('klingon', [], 'zh-CN')).toBe('zh-CN')
  })

  it('uses Chinese as the base language and registers it', () => {
    expect(baseLang).toBe('zh-CN')
    expect(languages.map((l) => l.id)).toContain(baseLang)
  })
})

describe('reading messages', () => {
  beforeEach(async () => {
    await setLang('zh-CN', false)
  })

  it('switches every message when the language changes', async () => {
    expect(t('nav.home')).toBe('首页')
    await setLang('en', false)
    expect(lang.value).toBe('en')
    expect(t('nav.home')).toBe('Home')
  })

  it('fills in parameters', async () => {
    expect(t('resume.left', { n: 12 })).toBe('剩余 12 分钟')
    await setLang('en', false)
    expect(t('resume.left', { n: 12 })).toBe('12 min left')
  })

  it('picks the plural form the language needs', async () => {
    expect(tn('n.seasons', 1)).toBe('1 季')
    expect(tn('n.seasons', 3)).toBe('3 季')
    await setLang('en', false)
    expect(tn('n.seasons', 1)).toBe('1 season')
    expect(tn('n.seasons', 3)).toBe('3 seasons')
  })

  it('tells people how long to wait without a wrong plural', async () => {
    expect(tn('errors.wait', 1)).toBe('尝试过于频繁，请在 1 分钟后重试。')
    await setLang('en', false)
    expect(tn('errors.wait', 1)).toBe('Too many attempts. Please try again in 1 minute.')
    expect(tn('errors.wait', 15)).toBe('Too many attempts. Please try again in 15 minutes.')
  })

  it('returns the key itself when nothing matches', () => {
    expect(translate('no.such.key')).toBe('no.such.key')
  })

  it('falls back to the base language for a key the current language lacks', async () => {
    addMessages('zh-CN', { 'test.onlyBase': '只有中文' })
    await setLang('en', false)
    expect(translate('test.onlyBase')).toBe('只有中文')
  })

  it('never lets added messages overwrite built-in ones', () => {
    addMessages('zh-CN', { 'nav.home': '被改写', 'test.extra': '额外文案' })
    expect(t('nav.home')).toBe('首页')
    expect(translate('test.extra')).toBe('额外文案')
  })
})

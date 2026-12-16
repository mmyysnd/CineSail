import { beforeEach, describe, expect, it } from 'vitest'
import {
  baseLang,
  ensureNamespace,
  lang,
  languages,
  languageOptions,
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
    for (const tag of ['zh', 'ZH-cn', 'zh-SG', 'zh-Hans', 'zh-Hans-TW', 'zh_Hans_HK', 'zh-CN-x-hant']) {
      expect(matchLanguage(tag), tag).toBe('zh-CN')
    }
    for (const tag of [
      'zh-TW',
      'zh-HK',
      'zh-MO',
      'zh-Hant',
      'zh-Hant-CN',
      'ZH_hant_HK',
      'zh-Hant-TW-u-nu-latn',
    ]) {
      expect(matchLanguage(tag), tag).toBe('zh-TW')
    }
    expect(matchLanguage('fr-FR')).toBeNull()
    expect(matchLanguage('')).toBeNull()
    expect(matchLanguage(null)).toBeNull()
  })

  it('prefers the saved choice, then the browser, then the site default', () => {
    expect(pickLanguage('zh-TW', ['zh-CN'], 'en')).toBe('zh-TW')
    expect(pickLanguage(null, ['fr', 'zh-HK', 'zh-CN'], 'en')).toBe('zh-TW')
    expect(pickLanguage(null, ['fr'], 'zh-TW')).toBe('zh-TW')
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
    expect(languages).toContainEqual({ id: 'zh-TW', name: '繁體中文', hint: 'Chinese (Traditional)' })
    expect(languageOptions).toEqual(languages.map((l) => ({ value: l.id, label: l.name })))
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

  it('loads Taiwanese copy for setup, browsing, playback and console settings', async () => {
    await setLang('zh-TW', false)
    await Promise.all([ensureNamespace('player'), ensureNamespace('console')])
    expect(t('nav.search')).toBe('搜尋')
    expect(t('setup.adminT')).toBe('建立管理員帳號')
    expect(t('pl.settings')).toBe('播放設定')
    expect(t('c.nav.settings')).toBe('設定')
    expect(tn('errors.wait', 2)).toBe('嘗試次數過多，請在 2 分鐘後再試。')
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
})

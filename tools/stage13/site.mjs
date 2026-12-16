import assert from 'node:assert/strict'
import { movieTitle, seriesTitle } from './instance.mjs'

const button = (scope, name) => scope.getByRole('button', { name, exact: true })
const card = (page, title) => page.locator('.grid a[href^="/item/"]').filter({ hasText: title })
const heading = (page, name) => page.getByRole('heading', { name, exact: true })

const languageCases = [
  { lang: 'zh-CN', theme: 'light', recent: '最近添加', done: '站点初始化已完成', login: '登录', register: '创建账户', console: '登录控制台' },
  { lang: 'zh-TW', theme: 'dark', recent: '最近新增', done: '網站初始設定已完成', login: '登入', register: '建立帳號', console: '登入管理後台' },
  { lang: 'en', theme: 'dark', recent: 'Recently Added', done: 'Site setup completed', login: 'Sign in', register: 'Create an account', console: 'Sign in to Console' },
]

async function pickLanguage(page, lang) {
  await page.getByRole('button', { name: /^(Language|语言|語言)$/ }).click()
  await page.locator(`[role=menuitemradio][lang="${lang}"]`).click()
  await page.waitForFunction(expected => document.documentElement.lang === expected, lang)
}

async function inspectCopy(page, check) {
  await check()
  const overflow = await page.evaluate(() => {
    if (document.documentElement.scrollWidth > innerWidth + 1) return 'document'
    for (const button of document.querySelectorAll('button,.btn')) {
      if (button.closest('[inert],[aria-hidden=true]') || !button.getClientRects().length || !button.innerText.trim()) continue
      if (button.clientWidth > 0 && button.scrollWidth > button.clientWidth + 2 && getComputedStyle(button).overflowX !== 'auto') return button.innerText
    }
    return ''
  })
  assert.equal(overflow, '', `文字超出控件或页面：${overflow}`)
}

export async function setup({ page, paths, password, check }, lang) {
  await page.goto('/')
  await page.waitForURL('**/setup')
  const submit = page.locator('button[type=submit]')
  const [name, welcome] = {
    'zh-CN': [/简体中文/, '欢迎使用 CineSail'],
    'zh-TW': [/繁體中文.*Chinese \(Traditional\)/, '歡迎使用 CineSail'],
    en: [/English/, 'Welcome to CineSail'],
  }[lang]
  await page.getByRole('button', { name }).click()
  await heading(page, welcome).waitFor()
  await inspectCopy(page, check)
  await submit.click()
  await page.locator('[autocomplete=username]').fill('captain')
  for (const input of await page.locator('[type=password]').all()) await input.fill(password)
  await inspectCopy(page, check)
  await submit.click()
  await page.locator('input[maxlength="80"]').fill('Films')
  await page.locator('.path-row input').fill(paths.movies)
  await inspectCopy(page, check)
  await submit.click()
  assert.equal(await page.getByRole('switch').getAttribute('aria-checked'), 'false')
  await inspectCopy(page, check)
  await submit.click()
  await page.locator('.done a[href="/"]').waitFor()
  await inspectCopy(page, check)
  await page.locator('.done a[href="/"]').click()
  await page.waitForURL(url => url.pathname === '/')
  await page.goto('/setup')
  await page.waitForURL(url => url.pathname === '/')
  if (lang !== 'en') await pickLanguage(page, 'en')
}

async function selectLibrary(page, name, narrow) {
  await page.goto('/')
  if (narrow) await button(page, 'Menu').click()
  await page.locator(narrow ? '.msheet-nav' : '.nav-tabs').getByRole('link', { name, exact: true }).click()
  await heading(page, name).waitFor()
}

async function newLibrary(page, name, kind, path) {
  await page.goto('/console/libraries')
  await button(page, 'New library').click()
  const drawer = page.getByRole('dialog')
  await drawer.getByLabel('Name', { exact: true }).fill(name)
  await drawer.locator('.kind').filter({ hasText: kind }).click()
  await drawer.getByLabel('Folder path').fill(path)
  await button(drawer, 'Add').click()
  await drawer.locator('.folder code').getByText(path, { exact: true }).waitFor()
  assert.equal(await drawer.getByLabel('Name', { exact: true }).inputValue(), name)
  await button(drawer, 'Add and scan').click()
  await drawer.waitFor({ state: 'hidden' })
  const library = page.locator('.libcard').filter({ has: heading(page, name) })
  await library.getByText(/Last scan/).waitFor({ timeout: 30000 })
  assert.match(await library.innerText(), /[1-9]\d* item/i)
}

async function newUser(page, username, password) {
  await page.goto('/console/users')
  await button(page, 'New user').click()
  const drawer = page.getByRole('dialog')
  await drawer.getByLabel('Display name').fill(username)
  await drawer.getByLabel('Username').fill(username)
  await drawer.locator('[type=password]').fill(password)
  await button(drawer, 'Create user').click()
  await drawer.waitFor({ state: 'hidden' })
  const user = page.locator('.ur').filter({ hasText: `@${username}` })
  await user.click()
  const transcode = drawer.getByRole('switch', { name: 'Video transcoding', exact: true })
  assert.equal(await transcode.getAttribute('aria-checked'), 'false')
  await transcode.click()
  await button(drawer, 'Save changes').click()
  await drawer.waitFor({ state: 'hidden' })
  await page.reload()
  await user.click()
  assert.equal(await transcode.getAttribute('aria-checked'), 'true')
  await button(drawer, 'Close').click()
}

async function setSiteName(page, name) {
  await page.goto('/console/settings')
  await page.getByLabel('Site name').fill(name)
  const language = page.getByRole('combobox', { name: 'Default language' })
  await language.click()
  await page.getByRole('option', { name: '繁體中文' }).click()
  await button(page, 'Save changes').click()
  await page.getByText('Settings saved', { exact: true }).waitFor()
  await page.reload()
  assert.equal((await language.innerText()).trim(), '繁體中文')
  await page.goto('/')
  await page.waitForFunction(expected => document.title === expected, name)
}

export async function admin(args, narrow = false) {
  const { page, paths, plugin, password, step } = args
  const prefix = narrow ? '390px：' : ''
  await step(`${prefix}后台新建分类并等待扫描`, async () => {
    if (narrow) return newLibrary(page, 'Shorts', 'Videos', paths.shorts)
    await newLibrary(page, 'Series', 'TV Shows', paths.series)
    await newLibrary(page, 'Coastlines', 'Videos', paths.videos)
  })
  await step(`${prefix}新建普通用户并修改播放权限`, () => newUser(page, narrow ? 'mobileviewer' : 'viewer', password))
  await step(`${prefix}后台插件管理`, async () => {
    await page.goto('/console/plugins')
    if (!narrow) await page.locator('input[type=file]').setInputFiles(plugin)
    const pluginCard = page.locator('.mod.plug').filter({ hasText: 'Skip Button' })
    const toggle = pluginCard.getByRole('switch')
    if (narrow) {
      await toggle.click()
      await pluginCard.getByText('Disabled', { exact: true }).waitFor()
    }
    await toggle.click()
    await pluginCard.getByText('Running', { exact: true }).waitFor()
    assert.equal(await toggle.getAttribute('aria-checked'), 'true')
  })
  await step(`${prefix}保存站名并在前台确认`, () => setSiteName(page, narrow ? 'Harbour Screens' : 'Harbour Cinema'))
}

async function pickSort(page, name) {
  await page.locator('.fb-right [aria-haspopup="menu"]').click()
  await page.getByRole('menuitemradio', { name, exact: true }).click()
}

export async function browse({ page, check }, narrow = false) {
  await page.goto('/')
  if (narrow) {
    await button(page, 'Menu').click()
    await page.getByRole('radio', { name: '繁體中文' }).click()
    await button(page, '選單').waitFor()
    await inspectCopy(page, check)
    await page.getByRole('radio', { name: 'English' }).click()
    await button(page, 'Menu').click()
  }
  for (const name of ['Recently Added', 'Films', 'Series', 'Top Rated in Your Library', 'Coastlines']) await heading(page, name).waitFor()
  await page.locator('.hero:not(.hero-wait)').waitFor()
  await check()
  await selectLibrary(page, 'Films', narrow)
  if (await button(page, 'Adventure').getAttribute('aria-pressed') === 'true') await button(page, 'All').click()
  await button(page, 'Adventure').click()
  await pickSort(page, narrow ? 'Release year' : 'Name')
  await page.waitForURL(url => url.searchParams.get('genre') === 'Adventure' && url.searchParams.get('sort') === (narrow ? 'year' : 'name'))
  await card(page, movieTitle).waitFor()
  assert.equal(await page.locator('.grid a[href^="/item/"]').count(), 1)
  await card(page, movieTitle).click()
  await heading(page, movieTitle).waitFor()
  await check()
  await selectLibrary(page, 'Series', narrow)
  await card(page, seriesTitle).click()
  await page.locator('.ep-tx').getByText('Departure', { exact: true }).waitFor()
  const season = page.getByRole('radio', { name: 'Season 2' })
  if (await season.isVisible()) await season.click()
  else {
    await page.locator('#episodes [aria-haspopup="menu"]').click()
    await page.getByRole('menuitemradio', { name: 'Season 2' }).click()
  }
  await page.locator('.ep-tx').getByText('Return Voyage', { exact: true }).waitFor()
  assert.equal(await page.locator('.ep-tx').getByText('Departure', { exact: true }).count(), 0)
}

export async function search({ page, check }) {
  await page.goto('/')
  const input = page.locator('#q')
  await input.fill(movieTitle)
  await page.getByRole('option').filter({ hasText: movieTitle }).waitFor()
  await input.press('ArrowDown')
  await input.press('Enter')
  await heading(page, movieTitle).waitFor()
  await check()
  await input.fill('Signal')
  await page.locator('.search-pop .sp-all').click()
  await page.getByRole('button', { name: /^Movies/ }).click()
  await pickSort(page, 'Name')
  await page.waitForURL(url => url.searchParams.get('type') === 'movie' && url.searchParams.get('sort') === 'name')
  await card(page, movieTitle).waitFor()
  assert.equal(await card(page, seriesTitle).count(), 0)
  await input.fill('zxqvnomatches')
  await page.locator('.sp-empty').getByText(/Nothing found/).waitFor()
  await input.press('Enter')
  await heading(page, 'Nothing found for “zxqvnomatches”').waitFor()
}

export async function credentials(page, username, password) {
  await page.locator('[autocomplete=username]').fill(username)
  await page.locator('[autocomplete=current-password]').fill(password)
  await page.locator('button[type=submit]').click()
}

export async function account({ page, password, nextPassword }) {
  await page.goto(`/search?q=${encodeURIComponent(movieTitle)}`)
  const detail = await card(page, movieTitle).getAttribute('href')
  await card(page, movieTitle).click()
  const article = page.locator('article.detail')
  const persist = async (name, path, method) => {
    const [response] = await Promise.all([page.waitForResponse(reply => new URL(reply.url()).pathname.startsWith(path) && reply.request().method() === method), button(article, name).click()])
    assert.ok(response.ok(), `${method} ${path}: ${response.status()}`)
  }
  await persist('Add to favorites', '/api/me/favorites/', 'PUT')
  await button(article, 'Remove from favorites').waitFor()
  await page.goto('/me/favorites')
  await card(page, movieTitle).click()
  await persist('Remove from favorites', '/api/me/favorites/', 'DELETE')
  await button(article, 'Add to favorites').waitFor()
  await page.goto('/me/favorites')
  await heading(page, 'No favorites yet').waitFor()
  await page.goto(detail)
  await persist('Mark as watched', '/api/me/played/', 'PUT')
  await button(article, 'Mark as unwatched').waitFor()
  await page.goto('/me/history')
  await heading(page, 'No watch history yet').waitFor()
  await page.goto('/me/password')
  await page.getByLabel('Current password').fill(password)
  await page.locator('[autocomplete=new-password]').first().fill(nextPassword)
  await page.locator('[autocomplete=new-password]').last().fill(nextPassword)
  await page.locator('button[type=submit]').click()
  await page.waitForURL(url => url.pathname === '/')
  await page.goto('/me/favorites')
  await heading(page, 'No favorites yet').waitFor()
  await button(page, 'Account').click()
  await page.getByRole('menuitem', { name: 'Sign out' }).click()
  await page.waitForURL('**/login')
  await credentials(page, 'captain', nextPassword)
  await page.waitForURL(url => url.pathname === '/')
  await button(page, 'Account').waitFor()
}

export async function setGuest(page, enabled) {
  await page.goto('/console/users')
  const toggle = page.getByRole('switch', { name: 'Guest viewing', exact: true })
  assert.equal(await toggle.getAttribute('aria-checked'), String(!enabled))
  await toggle.click()
  if (!enabled) await button(page.getByRole('alertdialog'), 'Turn off').click()
  await page.waitForFunction(value => document.querySelector('.guest [role=switch]')?.getAttribute('aria-checked') === String(value), enabled)
}

export async function guestBrowse(page) {
  await page.goto('/')
  await heading(page, 'Recently Added').waitFor()
  assert.equal(await page.locator('a[href^="/me/"]').count(), 0)
  await selectLibrary(page, 'Films', false)
  await card(page, movieTitle).click()
  await heading(page, movieTitle).waitFor()
  assert.equal(await page.locator('.hero-act button').count(), 0)
}

export async function publicCopy(main, visitor) {
  const { page, check } = visitor
  await main.page.goto('/console/settings')
  const registration = main.page.getByRole('switch', { name: 'Open registration' })
  const toggle = async () => {
    await registration.click()
    await button(main.page, 'Save changes').click()
    await main.page.getByText('Settings saved', { exact: true }).waitFor()
  }
  assert.equal(await registration.getAttribute('aria-checked'), 'false')
  await toggle()
  try {
    for (const { lang, login, register, console: consoleLogin } of languageCases) {
      await page.goto('/login')
      // 等异步登录页就绪，避免点到路由切换前短暂显示的前台菜单。
      await page.locator('input[autocomplete=username]').waitFor()
      await pickLanguage(page, lang)
      for (const [path, label] of [['/login', login], ['/register', register], ['/console', consoleLogin]]) {
        await page.goto(path)
        await heading(page, label).waitFor()
        await inspectCopy(page, check)
      }
    }
    await page.goto('/register')
    await page.locator('[autocomplete=username]').fill('newviewer')
    await page.locator('[autocomplete=nickname]').fill('New Viewer')
    for (const input of await page.locator('input[type=password]').all()) await input.fill(main.password)
    await page.locator('button[type=submit]').click()
    await page.waitForURL(url => url.pathname === '/')
    await button(page, 'Account').waitFor()
  } finally { await toggle() }
}

export async function languages({ page, check }) {
  await page.goto('/')
  const detailURL = await page.locator('a.card[href^="/item/"]').first().getAttribute('href')
  const libURL = await page.locator('.nav-tabs a').filter({ hasText: 'Films' }).getAttribute('href')
  const routes = [[libURL, '.grid .card'], [detailURL, 'article.detail h1'], ['/search?q=Signal', '.grid .card'], ['/me/favorites', '.empty'], ['/me/history', '.empty'], ['/me/password', 'form input'], ['/unknown-stage13-page', '.empty'], ['/console', '.board .mod h2'], ['/console/libraries', '.libcard h2'], ['/console/users', 'button.ur'], ['/console/playback', 'input[readonly]'], ['/console/plugins', '.plug h2'], ['/console/settings', 'input[readonly]'], ['/console/activity', '.board .mod h2']]
  for (const { lang, theme, recent, done } of languageCases) {
    await page.goto('/')
    await pickLanguage(page, lang)
    if (await page.locator('html').getAttribute('data-theme') !== theme) await page.locator('.nav-tools [data-theme-toggle]').click()
    await page.waitForFunction(expected => document.documentElement.lang === expected.lang && document.documentElement.dataset.theme === expected.theme, { lang, theme })
    await page.reload()
    await heading(page, recent).waitFor()
    const font = await page.locator('body').evaluate(el => getComputedStyle(el).fontFamily)
    assert.equal(font.includes('PingFang TC'), lang === 'zh-TW')
    assert.equal(font.includes('PingFang SC'), lang !== 'zh-TW')
    assert.equal(await page.locator('html').getAttribute('lang'), lang)
    assert.equal(await page.locator('html').getAttribute('data-theme'), theme)
    await inspectCopy(page, check)
    for (const [path, ready] of routes) {
      await page.goto(path)
      await page.locator(ready).first().waitFor()
      assert.equal(await page.locator('html').getAttribute('lang'), lang)
      if (path === '/console/activity') await page.getByText(done, { exact: true }).waitFor()
      if (path === '/console/plugins' && lang === 'zh-TW') await page.getByText('範例快轉按鈕', { exact: true }).waitFor()
      await inspectCopy(page, check)
    }
  }
}

import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { join } from 'node:path'
import { readFile, readdir } from 'node:fs/promises'
import { root, startInstance } from './instance.mjs'
import { runPlayback, runGuestPlayback } from './playback.mjs'
import { setup, admin, browse, search, account, credentials, languages, setGuest, guestBrowse, publicCopy } from './site.mjs'

const args = process.argv.slice(2)
const engines = ['chromium', 'firefox', 'webkit']
const siteOnly = args.includes('--site-only')
const selection = args.filter(arg => arg !== '--site-only')
if (selection.some(engine => !engines.includes(engine))) throw Error('用法：node tools/stage13/browser.mjs [chromium firefox webkit] [--site-only]')
const playwright = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE || join(root, 'dist', 'stage13-tools', 'node_modules', 'playwright-core'))
const localeDir = join(root, 'web', 'src', 'i18n', 'locales', 'zh-CN')
const prefixes = new Set()
for (const filename of await readdir(localeDir)) {
  const source = await readFile(join(localeDir, filename), 'utf8')
  for (const match of source.matchAll(/^\s*'([\w]+)\.[\w.]+':/gm)) prefixes.add(match[1])
}
const keyPattern = `(?:^|[^\\w./])(?:${[...prefixes].join('|')})\\.(?:[a-zA-Z]\\w*\\.)*[a-zA-Z]\\w*\\b`

function observe(page) {
  const errors = []
  const failedHTTP = []
  let stepName = '准备页面'
  page.on('pageerror', error => errors.push({ text: error.message }))
  page.on('console', message => {
    if (message.type() === 'error') errors.push({ text: message.text(), url: message.location().url,
      details: Promise.all(message.args().map(arg => arg.evaluate(value => typeof value === 'object' && value !== null
        ? [value.name, value.message, value.stack].filter(Boolean).join(' ') || JSON.stringify(value) : String(value)).catch(() => ''))) })
  })
  page.on('response', response => {
    if (response.status() < 400) return
    const expected = stepName === '文件不存在：失败层、重试与返回详情' && response.request().method() === 'POST' &&
      new URL(response.url()).pathname === '/api/playback/start' && response.status() === 404
    failedHTTP.push({ url: response.url(), status: response.status(), expected: expected ? response.json().then(body => body.error?.code === 'source_missing', () => false) : false })
  })
  async function check() {
    const responses = failedHTTP.splice(0)
    const expected = new Set()
    for (const response of responses) {
      assert.ok(await response.expected, `意外的 HTTP ${response.status}：${response.url}`)
      expected.add(response.url)
    }
    for (const error of errors.splice(0)) {
      const handled = expected.has(error.url) && /Failed to load resource/i.test(error.text)
      assert.ok(handled, `浏览器错误：${error.text} ${error.url || ''} ${(await error.details || []).join(' ')}`)
    }
    const leak = await page.evaluate(pattern => {
      const text = [document.body.innerText, ...[...document.querySelectorAll('input,button,a,[aria-label]')]
        .filter(el => el.checkVisibility?.() ?? true).map(el => [el.getAttribute('aria-label'), el.getAttribute('title'), el.getAttribute('placeholder')].filter(Boolean).join(' '))].join('\n')
      return text.match(new RegExp(pattern))?.[0] ?? text.match(/\b(?:TODO|FIXME|lorem ipsum)\b|示例数据/i)?.[0]
    }, keyPattern)
    assert.equal(leak, undefined, `页面出现未翻译的键或开发文字：${leak}`)
  }
  async function step(label, run) {
    stepName = label
    try { await run(); await check(); console.log(`  ✓ ${label}`) }
    catch (error) { throw new Error(`${label}（${page.url()}）：${error.message}`, { cause: error }) }
  }
  return { page, check, step }
}

async function run(engine) {
  const site = await startInstance(engine)
  let browser, page, failed = true
  try {
    const options = engine === 'chromium' ? { channel: 'chromium', executablePath: process.env.CHROME, args: ['--autoplay-policy=no-user-gesture-required'] } : {}
    browser = await playwright[engine].launch(options)
    console.log(`${engine} ${browser.version()}${siteOnly ? '（仅非播放流程）' : ''}`)
    const open = async () => {
      const context = await browser.newContext({ baseURL: site.baseURL, viewport: { width: 1280, height: 800 }, locale: 'en-US', colorScheme: 'dark', reducedMotion: 'reduce' })
      context.setDefaultTimeout(10000)
      return { ...site, ...observe(await context.newPage()), context }
    }
    const main = await open()
    page = main.page
    await main.step('全新向导与初始化永久关闭', () => setup(main, { chromium: 'zh-TW', firefox: 'zh-CN', webkit: 'en' }[engine]))
    await admin(main)
    await main.step('首页、筛选排序、详情与换季', () => browse(main))
    await main.step('搜索预览、键盘选择、过滤排序及空结果', () => search(main))
    await main.step('收藏与取消、历史、改密、退出与登录', () => account(main))
    await main.step('简繁中文与英文前后台逐页、字体、主题切换与刷新保持', () => languages(main))
    const visitor = await open()
    await visitor.step('三种语言的登录、注册和后台登录页面，开放注册后可创建账户', () => publicCopy(main, visitor))
    await visitor.context.close()
    const ordinary = await open()
    await ordinary.step('未登录与普通用户不能进入后台', async () => {
      await ordinary.page.goto('/console')
      await ordinary.page.waitForURL(url => url.pathname === '/console/login')
      await credentials(ordinary.page, 'viewer', site.password)
      await ordinary.page.getByText(/does not have administrator access/).waitFor()
      assert.equal(await ordinary.page.locator('a[href="/console/settings"]').count(), 0)
    })
    await ordinary.context.close()
    const guest = await open()
    await guest.step('访客未开启：进入登录页', async () => {
      await guest.page.goto('/')
      await guest.page.waitForURL(url => url.pathname === '/login')
      await guest.page.locator('[autocomplete=current-password]').waitFor()
    })
    await main.step('开启访客', () => setGuest(page, true))
    await guest.step('访客可以浏览，不显示个人操作', () => guestBrowse(guest.page))
    const mediaErrors = []
    const playback = async run => {
      try { await run() } catch (error) { mediaErrors.push(error); console.error(`  ✗ ${error.message}`) }
    }
    if (!siteOnly) await playback(() => runGuestPlayback(guest))
    await main.step('关闭访客', () => setGuest(page, false))
    await guest.step('访客关闭后失去浏览权限', async () => {
      await guest.page.goto('/')
      await guest.page.waitForURL(url => url.pathname === '/login')
      await guest.page.locator('[autocomplete=current-password]').waitFor()
    })
    await guest.context.close()
    const playSteps = (label, action) => playback(() => main.step(label, action))
    if (!siteOnly) {
      await runPlayback({ ...main, narrow: false, step: playSteps })
      await playSteps('播放真实产生观看历史', async () => {
        await page.goto('/me/history')
        await page.locator('a.hist-link').filter({ hasText: site.fixtures.direct }).waitFor()
      })
    }
    await page.setViewportSize({ width: 390, height: 844 })
    await main.step('390px：菜单、筛选排序、详情与换季', () => browse(main, true))
    await admin(main, true)
    if (!siteOnly) await runPlayback({ ...main, narrow: true, step: playSteps })
    if (mediaErrors.length) throw new AggregateError(mediaErrors, mediaErrors.map(error => error.message).join('\n'))
    failed = false
  } catch (error) {
    if (page && !page.isClosed()) {
      console.error((await page.locator('body').innerText().catch(() => '')).slice(0, 1800))
      await page.screenshot({ path: join(site.directory, 'failure.png'), timeout: 5000 }).catch(() => {})
    }
    throw error
  } finally {
    try { await browser?.close() } finally { await site.close(failed) }
  }
  console.log(`${engine}：${siteOnly ? '非播放项目' : '本轮所有项目'}通过；媒体文件校验未改变。`)
}

for (const engine of selection.length ? selection : engines) {
  try { await run(engine) } catch (error) { console.error(`${engine} 未通过：`, error); process.exitCode = 1 }
}

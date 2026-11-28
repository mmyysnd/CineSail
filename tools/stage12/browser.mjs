import assert from 'node:assert/strict'
import { createRequire } from 'node:module'

const [mode, address, folder = '/media'] = process.argv.slice(2)
const password = process.env.CINESAIL_QA_PASSWORD
const url = new URL(address)
if (!['setup', 'login'].includes(mode) || !['http:', 'https:'].includes(url.protocol) ||
    !['localhost', '127.0.0.1'].includes(url.hostname) || !url.port || !password) {
  throw Error('仅用于临时测试站：CINESAIL_QA_PASSWORD=… node tools/stage12/browser.mjs setup|login http(s)://127.0.0.1:端口 [影片目录]')
}
const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE || 'playwright-core')
const browser = await chromium.launch({ executablePath: process.env.CHROME, args: ['--autoplay-policy=no-user-gesture-required'] })
try {
  const context = await browser.newContext({ baseURL: url.origin, ignoreHTTPSErrors: true })
  const page = await context.newPage()
  if (mode === 'setup') {
    await page.goto('/')
    await page.waitForURL('**/setup')
    const submit = page.locator('button[type=submit]')
    await submit.click()
    await page.locator('[autocomplete=username]').fill('captain')
    for (const input of await page.locator('[type=password]').all()) await input.fill(password)
    await submit.click()
    await page.locator('.path-row input').fill(folder)
    await submit.click()
    await page.locator('.sum').waitFor()
    await submit.click()
    await page.locator('.done a[href="/"]').click()
  } else {
    await page.goto('/console')
    await page.locator('[autocomplete=username]').fill('captain')
    await page.locator('[autocomplete=current-password]').fill(password)
    await page.locator('button[type=submit]').click()
    await page.locator('a[href="/console/settings"]').first().waitFor()
  }
  const settings = await context.request.get('/api/console/settings')
  assert.equal(settings.status(), 200)
  const { info: { client } } = await settings.json()
  if (url.protocol === 'https:') {
    assert.equal(client.proto, 'https')
    assert.equal(client.viaProxy, true)
    assert.ok(settings.headers()['strict-transport-security'])
    assert.ok((await context.cookies()).some(cookie => cookie.name === 'cs_session' && cookie.secure))
    await page.goto('/console/settings')
    await page.getByText(`${client.ip}　HTTPS`, { exact: false }).first().waitFor()
  }
  await page.goto('/lib/1')
  const film = page.locator('a[href^="/item/"]').filter({ hasText: 'Sails' }).first()
  await film.click()
  await page.locator('.hero-act a[href^="/play/"]').click()
  await page.waitForFunction(() => {
    const video = document.querySelector('video')
    return video && !video.paused && !video.error && video.currentTime >= 1 && video.getVideoPlaybackQuality().totalVideoFrames > 1
  }, null, { timeout: 45000 })
  const playback = await page.locator('video').evaluate(video => ({ seconds: video.currentTime, frames: video.getVideoPlaybackQuality().totalVideoFrames }))
  console.log(JSON.stringify({ mode, address: url.origin, client, playback }))
} finally {
  await browser.close()
}

import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { copyFile, mkdir, mkdtemp, rename, writeFile } from 'node:fs/promises'
import { dirname, join } from 'node:path'

export async function preparePlayback(directory) {
  const titles = { direct: 'Horizon Passage', remux: 'Lighthouse Crossing', missing: 'Absent Harbour' }
  await mkdir(directory, { recursive: true })
  const direct = join(directory, `${titles.direct} (2025).mp4`)
  const ffmpeg = (...args) => execFileSync('ffmpeg', ['-hide_banner', '-loglevel', 'error', '-nostdin', '-n', ...args], { windowsHide: true })
  ffmpeg('-f', 'lavfi', '-i', 'testsrc2=s=160x90:r=8', '-f', 'lavfi', '-i', 'sine=f=440:r=24000', '-t', '200',
    '-c:v', 'libx264', '-threads', '2', '-preset', 'veryfast', '-g', '16', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-movflags', '+faststart', direct)
  ffmpeg('-i', direct, '-c', 'copy', join(directory, `${titles.remux} (2025).mkv`))
  const target = join(await mkdtemp(join(dirname(directory), '.stage13-playback-')), 'target.mp4')
  await copyFile(direct, target)
  await writeFile(join(directory, `${titles.missing} (2025).strm`), `${target}\n`, { flag: 'wx' })
  return { ...titles, target }
}

async function openDetail(page, title) {
  const response = await page.request.get(`/api/search?type=movie&q=${encodeURIComponent(title)}`)
  assert.equal(response.status(), 200)
  const item = (await response.json()).items.find(item => item.title === title)
  assert.ok(item, `没有扫描到 ${title}`)
  await page.goto(`/item/${item.id}`)
  await page.locator('.d-info h1').filter({ hasText: title }).waitFor()
  return item.id
}

async function home(page) {
  if (new URL(page.url()).pathname !== '/') await page.goto('/')
  await page.locator('.rows .card').first().waitFor()
}

export async function decoded(page, minTime = 0, timeout = 20000) {
  await page.waitForFunction(minTime => {
    const video = document.querySelector('video')
    return video && !video.paused && !video.seeking && !video.error && video.readyState >= 2 && video.videoWidth > 0 && video.currentTime >= minTime && video.currentTime > 0
  }, minTime, { timeout })
  return page.locator('video').evaluate(video => new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('视频时间在走，但没有新画面')), 5000)
    const start = video.currentTime
    video.requestVideoFrameCallback((_, first) => {
      const advance = (_, next) => {
        if (next.mediaTime <= first.mediaTime || video.currentTime <= start) return video.requestVideoFrameCallback(advance)
        clearTimeout(timer)
        resolve(video.currentTime)
      }
      video.requestVideoFrameCallback(advance)
    })
  }))
}

const modeLabels = { direct: /Direct play|直接播放/i, remux: /Remux|重新封装/i }

async function play(page, trigger, mode) {
  const [response] = await Promise.all([page.waitForResponse(reply => new URL(reply.url()).pathname === '/api/playback/start'), trigger.click()])
  assert.equal(response.status(), 200)
  const info = await response.json()
  assert.equal(info.mode, mode)
  await decoded(page)
  assert.match(await page.locator('.pl-mode').innerText(), modeLabels[mode])
  return info
}

async function scrub(page, fraction) {
  const progress = page.locator('.art-control-progress')
  await page.mouse.move(75, 60)
  await progress.hover()
  const rect = await progress.boundingBox()
  assert.ok(rect && rect.width > 0 && rect.height > 0)
  const target = await page.locator('video').evaluate((video, fraction) => video.duration * fraction, fraction)
  const center = rect.y + rect.height / 2
  await page.mouse.move(rect.x + rect.width * 0.1, center)
  await page.mouse.down()
  await page.mouse.move(rect.x + rect.width * fraction, center, { steps: 5 })
  await page.mouse.up()
  const position = await decoded(page, target - 2)
  assert.ok(Math.abs(position - target) < 4, `拖动后位置错误：目标 ${target.toFixed(2)}，实际 ${position.toFixed(2)}`)
  return position
}

async function leave(page, info) {
  await page.mouse.move(65, 55)
  await page.mouse.move(75, 65)
  const [response] = await Promise.all([
    page.waitForResponse(reply => new URL(reply.url()).pathname === `/api/playback/${info.sessionId}/stop`),
    page.locator('.pl-top button').click(),
  ])
  assert.equal(response.status(), 204)
  await page.waitForURL(url => !url.pathname.startsWith('/play/'))
}

export async function runPlayback({ page, fixtures, narrow, check, step }) {
  await step(narrow ? '390px：播放、拖动、退出及续播' : '直接播放、拖动、退出及续播', async () => {
    const id = await openDetail(page, fixtures.direct)
    const initial = await play(page, page.locator('.hero-act a[href^="/play/"]'), 'direct')
    const position = await scrub(page, narrow ? 0.55 : 0.42)
    await check()
    await leave(page, initial)
    await home(page)
    const row = page.locator('section.row').filter({ has: page.locator('h2 a[href="/me/history"]') })
    const resume = row.locator(`a.card[href="/play/${id}"]`)
    await resume.waitFor()
    const resumed = await play(page, resume, 'direct')
    assert.ok(Math.abs(resumed.startMs / 1000 - position) < 4)
    const actual = await decoded(page, position - 2)
    assert.ok(actual <= position + 6)
    await leave(page, resumed)
    await home(page)
  })
  if (narrow) return
  await step('MKV 重新封装并拖动', async () => {
    await openDetail(page, fixtures.remux)
    const info = await play(page, page.locator('.hero-act a[href^="/play/"]'), 'remux')
    assert.equal(info.stream.type, 'hls')
    await scrub(page, 0.7)
    await check()
    await leave(page, info)
  })
  await step('文件不存在：失败层、重试与返回详情', async () => {
    const id = await openDetail(page, fixtures.missing)
    const offline = `${fixtures.target}.offline`
    await rename(fixtures.target, offline)
    try {
      for (const trigger of [page.locator('.hero-act a[href^="/play/"]'), page.locator('.pl-error .hero-act button')]) {
        const [reply] = await Promise.all([page.waitForResponse(response => new URL(response.url()).pathname === '/api/playback/start'), trigger.click()])
        assert.equal(reply.status(), 404)
        assert.equal((await reply.json()).error.code, 'source_missing')
        await page.locator('.pl-error code').filter({ hasText: 'source_missing' }).waitFor()
        await check()
      }
      await page.locator(`.pl-error a[href="/item/${id}"]`).click()
      await page.locator('.d-info h1').filter({ hasText: fixtures.missing }).waitFor()
    } finally {
      await rename(offline, fixtures.target)
    }
    await home(page)
  })
}

export async function runGuestPlayback({ page, fixtures, check, step }) {
  await step('访客直接播放，不出现收藏或观看历史', async () => {
    await openDetail(page, fixtures.direct)
    assert.equal(await page.locator('.hero-act button, a[href^="/me/"]').count(), 0)
    const info = await play(page, page.locator('.hero-act a[href^="/play/"]'), 'direct')
    await check()
    await leave(page, info)
    await home(page)
    assert.equal(await page.locator('a[href^="/me/"]').count(), 0)
  })
}

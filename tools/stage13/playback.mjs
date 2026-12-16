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
  const caption = 'The lighthouse was still shining when the last ferry crossed the bay and brought us home to the island.'
  await writeFile(join(directory, `${titles.direct} (2025).en.default.srt`), `1\n00:00:00,000 --> 00:03:19,000\n${caption}\n`, { flag: 'wx' })
  const target = join(await mkdtemp(join(dirname(directory), '.stage13-playback-')), 'target.mp4')
  await copyFile(direct, target)
  await writeFile(join(directory, `${titles.missing} (2025).strm`), `${target}\n`, { flag: 'wx' })
  return { ...titles, target }
}

async function openDetail(page, title, type = 'movie') {
  const response = await page.request.get(`/api/search?type=${type}&q=${encodeURIComponent(title)}`)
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
  const progress = page.locator('.pl-progress')
  await page.mouse.move(75, 60)
  await progress.hover()
  const rect = await progress.boundingBox()
  assert.ok(rect && rect.width > 0 && rect.height > 0)
  const target = await page.locator('video').evaluate((video, fraction) => video.duration * fraction, fraction)
  const center = rect.y + rect.height / 2
  await page.mouse.move(rect.x + rect.width * 0.1, center)
  const before = await page.locator('video').evaluate(video => video.currentTime)
  await page.mouse.down()
  await page.mouse.move(rect.x + rect.width * fraction, center, { steps: 5 })
  await page.locator('.pl-preview').waitFor()
  const during = await page.locator('video').evaluate(video => video.currentTime)
  assert.ok(Math.abs(during - before) < 4, '拖动预览期间不应提前跳转')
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

async function enterPanelItem(item) {
  // WebKit 在减少动态效果时可能先让面板获得焦点，下一帧菜单项才可见。press 本身不等待可见。
  await item.waitFor({ state: 'visible' })
  await item.press('Enter')
}

async function openSettings(page) {
  await page.locator('.pl-gear').press('Enter')
  const settings = page.locator('.pl-settings.open:focus')
  await settings.waitFor()
  // 等面板进场结束再测量位置。
  await settings.evaluate(el => Promise.all(el.getAnimations().map(animation => animation.finished)))
}

async function checkBars(page, visible) {
  await page.waitForFunction(shown => ['.pl-top', '.pl-bottom'].every(selector => {
    const bar = document.querySelector(selector)
    return bar && bar.inert === !shown && Number(getComputedStyle(bar).opacity) === Number(shown)
  }), visible)
  assert.equal(await page.locator('.pl-progress').evaluate(el => !!el.closest('[inert]')), !visible)
}

async function checkPanel(page, drawer) {
  await checkBars(page, !drawer)
  const panel = page.locator('.pl-panel.open')
  const usable = await panel.evaluate(el => !el.closest('[inert]') && el.contains(document.activeElement) &&
    getComputedStyle(el).cursor !== 'none')
  assert.ok(usable, '打开的面板应保留光标、交互和键盘焦点')
  if (drawer) return
  const gap = await panel.evaluate(el => {
    const bottom = document.querySelector('.pl-bottom').getBoundingClientRect()
    const menu = el.getBoundingClientRect()
    return { actual: bottom.top - menu.bottom, expected: parseFloat(getComputedStyle(el).getPropertyValue('--space-2')) }
  })
  assert.ok(gap.actual >= 0 && Math.abs(gap.actual - gap.expected) < 1, '设置菜单应在整条底栏上方')
}

async function checkSettings(page, narrow) {
  // 默认验收关闭动画，这里需要让新旧两页同时存在，验证退场页不会截获焦点。
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  try {
    await page.mouse.move(100, 140)
    const gear = page.locator('.pl-gear')
    const settings = page.locator('.pl-settings')
    const captions = page.locator('.pl-captions')
    await captions.locator('div').waitFor()
    await openSettings(page)
    await checkPanel(page, narrow)
    const shade = await page.locator('.pl-dismiss').evaluate(el => getComputedStyle(el).opacity)
    assert.equal(shade, narrow ? '1' : '0')
    const rate = settings.locator('[data-setting="rate"]')
    const firstPage = await settings.locator('.pl-page').elementHandle()
    await enterPanelItem(rate)
    assert.ok(await firstPage.evaluate(el => el.inert), '切换开始就应停止与退场页的交互')
    await settings.locator('.pl-option[aria-pressed=true]:focus').waitFor()
    for (let i = 0; i < 4; i++) await page.keyboard.press('Shift+Tab')
    await settings.locator('.pl-page[inert]').waitFor({ state: 'detached' })
    await checkPanel(page, narrow)
    assert.ok(await settings.evaluate(el => el.contains(document.activeElement)), '退场结束后焦点必须留在设置内')
    const box = await settings.boundingBox()
    const viewport = page.viewportSize()
    assert.ok(box && box.x >= 0 && box.y >= 0 && box.x + box.width <= viewport.width + 1 && box.y + box.height <= viewport.height + 1)
    if (narrow) assert.ok(Math.abs(box.y + box.height - viewport.height) < 1)
    const cue = await captions.boundingBox()
    assert.ok(cue && (narrow ? cue.y + cue.height < box.y : cue.x + cue.width < box.x), '长字幕应避开设置面板')
    await page.keyboard.press('Escape')
    await settings.locator('[data-setting="rate"]:focus').waitFor()
    await page.keyboard.press('Escape')
    const left = await captions.evaluate(async el => {
      let min = el.getBoundingClientRect().left
      while (el.getAnimations().length) {
        await new Promise(requestAnimationFrame)
        min = Math.min(min, el.getBoundingClientRect().left)
      }
      return min
    })
    assert.ok(left >= 0, '收起面板时字幕行首不能滑出画面')
    await settings.waitFor({ state: 'hidden' })
    const centered = await captions.boundingBox()
    assert.ok(centered && Math.abs(centered.x + centered.width / 2 - viewport.width / 2) < 1)
    assert.equal(await settings.evaluate(el => getComputedStyle(el).visibility), 'hidden')
    assert.ok(await gear.evaluate(el => el === document.activeElement), '关闭后焦点应回到设置按钮')
    await checkBars(page, true)
    if (narrow) {
      // 播放中点按遮罩关闭抽屉，应先恢复控制栏，再按空闲规则隐藏。
      await gear.click()
      await checkPanel(page, true)
      await page.mouse.click(viewport.width / 4, viewport.height / 4)
      await checkBars(page, true)
      await checkBars(page, false)
      await page.mouse.move(viewport.width / 2, viewport.height / 2)
      await checkBars(page, true)
    }
  } finally {
    await page.emulateMedia({ reducedMotion: 'reduce' })
  }
}

async function checkRanges(page, narrow) {
  // 滑钮、填充和原生值使用同一比例，负偏移的零点在轨道中央。
  const verify = async (input, expected) => {
    await page.waitForFunction(({ selector, expected }) => {
      const el = document.querySelector(selector)
      if (!el || el.valueAsNumber !== expected || el.offsetHeight < 40) return false
      const range = el.closest('.pl-range')
      const box = name => range.querySelector(name).getBoundingClientRect()
      const track = box('.pl-track')
      const knob = box('.pl-knob')
      const filled = box('.pl-played')
      const x = track.left + track.width * (expected - Number(el.min)) / (Number(el.max) - Number(el.min))
      return track.width > 0 && Math.abs(knob.left + knob.width / 2 - x) < 1 && Math.abs(filled.right - x) < 1
    }, { selector: input, expected })
  }
  if (!narrow) {
    const volume = '.pl-sound input'
    const saved = Number(await page.locator(volume).inputValue())
    await page.locator(volume).press('ArrowLeft')
    await verify(volume, Math.round(saved * 100 - 1) / 100)
    await page.locator(volume).press('ArrowRight')
    await verify(volume, saved)
  }
  // Firefox 的系统画中画浮钮可能覆盖设置区，用键盘进入和重置偏移。
  await openSettings(page)
  await enterPanelItem(page.locator('.pl-settings.open [data-setting="offset"]'))
  const offset = '.pl-offset input'
  await page.locator('.pl-offset input:focus').waitFor()
  await verify(offset, 0)
  await page.locator(offset).press('ArrowLeft')
  await verify(offset, -0.5)
  await page.locator(offset).press('End')
  await verify(offset, 10)
  await enterPanelItem(page.locator('.pl-offset > button'))
  await verify(offset, 0)
  await page.keyboard.press('Escape')
  await page.locator('.pl-settings.open [data-setting="offset"]:focus').waitFor()
  await page.locator('.pl-settings .pl-page[inert]').waitFor({ state: 'detached' })
  await page.keyboard.press('Escape')
  await page.locator('.pl-settings').waitFor({ state: 'hidden' })
}

async function checkControlRow(page, showVolume) {
  await page.locator('.pl-sound input').waitFor({ state: showVolume ? 'visible' : 'hidden' })
  const row = await page.locator('.pl-bottom').evaluate(bottom => {
    const [start, bar, end] = [...bottom.querySelector('.pl-timeline').children].map(el => el.getBoundingClientRect())
    const tools = bottom.querySelector('.pl-tools').getBoundingClientRect()
    const buttons = [...bottom.querySelectorAll('.pl-tools button, .pl-sound input')]
      .filter(el => el.offsetWidth && getComputedStyle(el).visibility === 'visible')
      .map(el => el.getBoundingClientRect())
    return {
      timeline: start.right < bar.left && bar.right < end.left && bar.bottom <= tools.top &&
        [start, end].every(box => box.top >= bar.top && box.bottom <= bar.bottom),
      buttons: buttons.every((box, i) => box.width >= 40 && box.height >= 40 && box.top >= tools.top && box.bottom <= tools.bottom &&
        box.right <= innerWidth && box.left >= (buttons[i - 1]?.right ?? 0)),
    }
  })
  assert.ok(row.timeline && row.buttons, '时间和进度条共用上行，按钮热区完整且不换行')
}

async function checkOverflow(page) {
  const viewport = page.viewportSize()
  const more = page.locator('.pl-actions [aria-haspopup]')
  try {
    await page.locator('.pl-tools .pl-extensions button').first().waitFor()
    await page.setViewportSize({ width: 320, height: 240 })
    await checkControlRow(page, false)
    await page.setViewportSize({ width: 328, height: 240 })
    await checkControlRow(page, true)
    await more.press('Enter')
    await page.locator('.pl-panel.open:focus').waitFor()
    await checkPanel(page, true)
    await page.keyboard.press('Escape')
    await page.locator('.pl-actions [aria-haspopup]:focus').waitFor()
    await checkBars(page, true)
    await more.press('Enter')
    await enterPanelItem(page.locator('.pl-panel.open').getByRole('button', { name: /Episodes|选集/ }))
    await page.locator('.pl-panel.open .pl-ep.on').waitFor()
    await checkPanel(page, true)
    await page.keyboard.press('Escape')
    await page.locator('.pl-actions [aria-haspopup]:focus').waitFor()
    await more.press('Enter')
    await page.locator('.pl-panel.open:focus').waitFor()
    await page.setViewportSize({ width: 844, height: 390 })
    await page.locator('.pl-gear:focus').waitFor()
    assert.equal(await page.locator('.pl-panel.open, .pl-actions [aria-haspopup], html.modal-open').count(), 0)
    await checkBars(page, true)
    await page.locator('.pl-episodes').press('Enter')
    await page.locator('.pl-panel.open:focus').waitFor()
    await checkPanel(page, true)
    await page.keyboard.press('Escape')
    await page.locator('.pl-episodes:focus').waitFor()
    await checkBars(page, true)
    assert.ok(await page.locator('video').evaluate(el => el.paused), '操作抽屉不改变暂停状态')
    await checkControlRow(page, true)
  } finally {
    await page.setViewportSize(viewport)
  }
}

async function checkControls(page, narrow) {
  await checkControlRow(page, !narrow)
  const video = page.locator('video')
  const start = await video.evaluate(el => { el.pause(); return el.currentTime })
  await openSettings(page)
  await enterPanelItem(page.locator('.pl-settings.open [data-setting="seekStep"]'))
  const options = page.locator('.pl-page:not([inert]) .pl-option')
  await page.locator('.pl-settings.open .pl-option[aria-pressed=true]:focus').waitFor()
  assert.equal(await options.count(), 6)
  // 桌面选择 15 秒，同一浏览器再次进入窄屏播放时仍应选中这一档。
  assert.equal(await options.nth(narrow ? 2 : 1).getAttribute('aria-pressed'), 'true')
  await enterPanelItem(options.nth(narrow ? 1 : 2))
  await page.locator('.pl-settings').waitFor({ state: 'hidden' })
  await page.keyboard.press('ArrowRight')
  const at = async () => {
    await page.waitForFunction(() => {
      const el = document.querySelector('video')
      return el && !el.seeking && el.readyState >= 2
    })
    return video.evaluate(el => el.currentTime)
  }
  assert.ok(Math.abs(await at() - start - (narrow ? 10 : 15)) < 0.2)
  await page.locator('.pl-progress').press('ArrowLeft')
  assert.ok(Math.abs(await at() - start) < 0.2, '进度条左右键应只跳一次，且与画面步长相同')
  await page.locator('.pl-settings .pl-page[inert]').waitFor({ state: 'detached' })
  await checkRanges(page, narrow)
  assert.ok(Math.abs(await at() - start) < 0.2, '调节滑块时左右键不能让视频跳转')
  // 用播放器快捷键继续播放，以新画面确认恢复。WebKit 在暂停跳转后可能迟迟不兑现 play()。
  await page.keyboard.press('k')
  await decoded(page)
}

export async function runPlayback({ page, fixtures, narrow, check, step }) {
  await step(narrow ? '390px：播放、拖动、退出及续播' : '直接播放、拖动、退出及续播', async () => {
    const id = await openDetail(page, fixtures.direct)
    const initial = await play(page, page.locator('.hero-act a[href^="/play/"]'), 'direct')
    await checkSettings(page, narrow)
    await checkControls(page, narrow)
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
  await step('极窄窗口保留完整按钮，展开底栏后焦点回到设置', async () => {
    await openDetail(page, fixtures.series, 'series')
    const info = await play(page, page.locator('.ep-tx').getByText('Departure', { exact: true }), 'direct')
    await page.locator('video').evaluate(el => el.pause())
    await checkOverflow(page)
    await leave(page, info)
  })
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

import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { existsSync } from 'node:fs'
import { createRequire } from 'node:module'
import { basename, join } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { decoded } from './playback.mjs'

const [address, engine, scenario = 'formats', selectedTitle] = process.argv.slice(2)
if (!/^http:\/\/(localhost|127\.0\.0\.1):\d+$/.test(address) || !['chrome', 'firefox', 'webkit'].includes(engine) ||
    !['formats', 'long', 'pause', 'startup', 'close'].includes(scenario) || !process.env.CINESAIL_QA_PASSWORD) {
  throw Error('先运行 verify-stage7.sh --guest 并设置 CINESAIL_QA_PASSWORD，再执行：node tools/stage13/playback-matrix.mjs http://127.0.0.1:端口 chrome|firefox|webkit [formats|long|pause|startup|close]')
}
if (scenario === 'close' && !process.env.CINESAIL_MATRIX_CACHE) throw Error('请用 CINESAIL_MATRIX_CACHE 指定本次临时测试站的缓存目录')
const playwright = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE || 'playwright-core')
function launchBrowser(name) {
  if (name === 'chrome') {
    return playwright.chromium.launch({ channel: 'chrome', args: ['--autoplay-policy=no-user-gesture-required'] })
  }
  const options = name === 'firefox'
    ? { firefoxUserPrefs: { 'media.autoplay.default': 0, 'media.suspend-bkgnd-video.enabled': false } }
    : {}
  return playwright[name].launch(options)
}

function titlesForScenario(name, guest) {
  if (name === 'long') return ['gop2.mkv', 'gop10.mkv']
  if (name !== 'formats') return ['h264-aac.mp4', 'h264-aac.mkv', 'h264-dts.mkv', 'mpeg4-mp3.avi']
  return [...Object.keys(expectedTitles), ...(guest ? [] : ['4k-high.mkv', '双轨航线'])]
}

const browser = await launchBrowser(engine)
const origin = new URL(address).origin
const menuLabels = { audio: '音轨', quality: '画质', subtitle: '字幕', version: '版本' }
const labels = { direct: '直接播放', remux: '重新封装', audio: '音频转码', video: '视频转码' }
const expectedTitles = {
  'h264-aac.mp4': 'direct', 'h264-aac.mkv': 'remux', 'h264-ac3.mkv': 'ac3', 'h264-dts.mkv': 'audio',
  'hevc10-aac.mkv': 'hevc', 'mpeg4-mp3.avi': 'video', 'multi-audio.mkv': 'remux', 'subs-pgs.mkv': 'remux',
  'subs-text.mkv': 'remux', 'remote-HLS': 'direct', '远方来信': 'direct', 'gop10.mkv': 'remux', 'gop2.mkv': 'remux',
}
const errors = []
const playbackInfo = new WeakMap()

async function choose(page, group, option) {
  await page.mouse.move(80, 90)
  await page.mouse.move(100, 100)
  const toggle = page.locator('.art-control-setting')
  if (!await page.locator('.art-setting-show').count()) await toggle.click()
  await page.locator('.art-setting-item:visible').filter({ hasText: menuLabels[group] }).first().click()
  await page.locator('.art-setting-item:visible').filter({ hasNot: page.locator('.art-icon-arrowLeft'), hasText: option }).last().click()
  if (await page.locator('.art-setting-show').count()) await toggle.click()
}

async function switchAt(page, group, option) {
  const video = page.locator('video')
  await video.evaluate(async video => {
    video.pause()
    const sought = new Promise(resolve => video.addEventListener('seeked', resolve, { once: true }))
    video.currentTime = 9
    await sought
  })
  await video.evaluate(video => {
    window.matrixSourceReady = false
    video.addEventListener('loadedmetadata', () => video.addEventListener('canplay', () => { window.matrixSourceReady = true }, { once: true }), { once: true })
  })
  const [reply] = await Promise.all([page.waitForResponse(reply => /\/api\/playback\/[^/]+\/switch$/.test(new URL(reply.url()).pathname)), choose(page, group, option)])
  assert.equal(reply.status(), 200)
  const info = await reply.json()
  assert.ok(Math.abs(info.startMs - 9000) < 800)
  const old = playbackInfo.get(page)
  playbackInfo.set(page, info)
  const replaced = old.stream.url !== info.stream.url || old.versionId !== info.versionId || old.mode !== info.mode
  await page.waitForFunction(replaced => {
    const video = document.querySelector('video')
    return (!replaced || window.matrixSourceReady) && video?.paused && !video.seeking && video.readyState >= 2 && Math.abs(video.currentTime - 9) < 1
  }, replaced)
  await video.evaluate(video => video.play())
  await decoded(page, 9.1)
  return info
}

async function subtitles(page) {
  for (const [option, expected] of [[/外挂/, '测试字幕'], [/内嵌/, 'CineSail 测试字幕'], [/ASS/i, 'CineSail subtitle signal']]) {
    await choose(page, 'subtitle', option)
    await page.waitForFunction(expected => Array.from(document.querySelector('video').textTracks).some(track =>
      Array.from(track.cues ?? []).some(cue => cue.text === expected)), expected)
  }
}

async function episodes(context, id) {
  const list = await context.request.get(`/api/items/${id}/episodes?season=1`)
  const { items } = await list.json()
  assert.equal(items.length, 2)
  const page = await context.newPage()
  const problems = []
  page.on('pageerror', error => problems.push(error.message))
  try {
    await page.goto(`/play/${items[0].id}?t=0`)
    await decoded(page)
    await page.mouse.move(95, 95)
    await page.locator('.art-control-cs-episodes').click()
    await page.locator(`.pl-panel.open a.pl-ep.on[href="/play/${items[0].id}"]`).waitFor()
    await page.keyboard.press('Escape')
    await page.locator('.pl-panel.open').waitFor({ state: 'hidden' })
    const muted = await page.locator('video').evaluate(video => video.muted)
    await page.keyboard.press('m')
    await page.waitForFunction(muted => document.querySelector('video').muted !== muted, muted)
    await page.keyboard.press('m')
    await page.locator('video').evaluate(video => { video.currentTime = video.duration - 0.7 })
    await page.locator('.pl-resume[role=status]').waitFor()
    await page.waitForURL(`**/play/${items[1].id}`, { timeout: 20000 })
    await decoded(page)
    assert.deepEqual(problems, [])
  } finally {
    await page.close()
  }
}

function windowsNumber(command, env) {
  const result = execFileSync('powershell.exe', ['-NoProfile', '-NonInteractive', '-Command', `$ErrorActionPreference="Stop"; ${command}`],
    { encoding: 'utf8', windowsHide: true, env: { ...process.env, ...env } }).trim()
  assert.match(result, /^\d+$/)
  return Number(result)
}

function serverPID() {
  const port = new URL(address).port
  const pid = process.platform === 'win32'
    ? windowsNumber('(Get-NetTCPConnection -State Listen -LocalPort ([int]$env:CINESAIL_MATRIX_PORT) | Select-Object -ExpandProperty OwningProcess -Unique)', { CINESAIL_MATRIX_PORT: port })
    : Number(process.env.CINESAIL_MATRIX_PID || execFileSync('lsof', ['-nP', `-iTCP:${port}`, '-sTCP:LISTEN', '-t'], { encoding: 'utf8' }).trim())
  assert.ok(Number.isSafeInteger(pid) && pid > 1, '无法识别本机临时站点的进程号')
  return pid
}

function hasEncoder(pid) {
  if (process.platform === 'win32') {
    return windowsNumber('(Get-CimInstance Win32_Process -Filter "Name=\'ffmpeg.exe\' AND ParentProcessId=$env:CINESAIL_MATRIX_SERVER_PID" | Measure-Object).Count',
      { CINESAIL_MATRIX_SERVER_PID: String(pid) }) > 0
  }
  return execFileSync('ps', ['-axo', 'ppid=,comm='], { encoding: 'utf8' }).split('\n').some(line => {
    const match = /^\s*(\d+)\s+(.+)$/.exec(line)
    return match && Number(match[1]) === pid && basename(match[2].trim()) === 'ffmpeg'
  })
}

async function startup(page, id, mode) {
  const samples = []
  for (let count = 0; count < 5; count++) {
    await page.goto(`/item/${id}`)
    const trigger = page.locator('.hero-act a[href^="/play/"]')
    await trigger.waitFor()
    await trigger.evaluate(button => button.addEventListener('click', () => {
      const began = performance.now()
      const observer = new MutationObserver(() => {
        const video = document.querySelector('video')
        if (!video) return
        observer.disconnect()
        video.requestVideoFrameCallback(() => {
          const visible = () => {
            const cover = document.querySelector('.pl-load')
            if (cover && Number(getComputedStyle(cover).opacity) >= 0.9) requestAnimationFrame(visible)
            else window.firstVisibleFrame = performance.now() - began
          }
          visible()
        })
      })
      observer.observe(document.body, { childList: true, subtree: true })
    }, { once: true, capture: true }))
    await trigger.click()
    await page.waitForFunction(() => window.firstVisibleFrame > 0)
    assert.ok((await page.locator('.pl-mode').innerText()).startsWith(labels[mode]))
    samples.push(Math.round(await page.evaluate(() => window.firstVisibleFrame)))
  }
  const median = [...samples].sort((left, right) => left - right)[2]
  const budget = { direct: 1000, remux: 3000, video: 6000 }[mode]
  if (budget) assert.ok(median <= budget, `起播中位 ${median}ms，目标 ${budget}ms（${samples.join(', ')}）`)
  return { medianMs: median, samples }
}

async function testFilm({ context, id, title, guest, expected, pid }) {
  const page = await context.newPage()
  page.setDefaultTimeout(10000)
  const pageErrors = []
  page.on('pageerror', error => pageErrors.push(error.message))
  const urls = new Set()
  page.on('request', request => urls.add(request.url()))
  let failed = false
  try {
    if (scenario === 'startup') return await startup(page, id, expected)
    const [reply] = await Promise.all([page.waitForResponse(reply => new URL(reply.url()).pathname === '/api/playback/start'), page.goto(`/play/${id}?t=0`)])
    const data = await reply.json()
    playbackInfo.set(page, data)
    const caps = reply.request().postDataJSON().caps
    if (expected === 'hevc') expected = caps.video.some(entry => entry.codec === 'hevc' && entry.maxBitDepth >= 10) ? 'remux' : 'video'
    if (expected === 'ac3') expected = caps.audio.includes('ac3') ? 'remux' : 'audio'
    if (title === 'subs-pgs.mkv' && data.subtitles?.burned && !guest) expected = 'video'
    if (guest && expected === 'video') {
      assert.equal(data.error?.code, 'transcode_required')
      await page.locator('.pl-error code').filter({ hasText: data.error.code }).waitFor()
      return data.error.code
    }
    assert.equal(reply.status(), 200, JSON.stringify(data.error))
    if (expected) assert.equal(data.mode, expected)
    let actualMode = data.mode
    if (title === 'hevc10-aac.mkv' && data.mode === 'remux') {
      await page.waitForFunction(() => document.querySelector('.pl-error code') || (document.querySelector('video')?.videoWidth > 0 && document.querySelector('video')?.currentTime > 0.15), null, { timeout: 30000 })
      if (await page.locator('.pl-error code').count()) {
        assert.equal(guest, true)
        assert.equal(await page.locator('.pl-error code').innerText(), 'transcode_required')
        return '浏览器实际不能解码 HEVC：transcode_required'
      }
      if ((await page.locator('.pl-mode').innerText()).startsWith(labels.video)) {
        assert.equal(guest, false)
        actualMode = 'video'
      }
    }
    await decoded(page)
    assert.ok((await page.locator('.pl-mode').innerText()).startsWith(labels[actualMode]))
    const pauseFirst = scenario === 'pause' || (scenario === 'close' && process.env.CINESAIL_MATRIX_PAUSE_BEFORE_CLOSE === '1')
    if (pauseFirst) {
      const before = await page.locator('video').evaluate(video => { video.pause(); return video.currentTime })
      await delay(180000)
      assert.ok(Math.abs(await page.locator('video').evaluate(video => video.currentTime) - before) < 0.2)
      await page.locator('video').evaluate(video => video.play())
      await decoded(page, before + 0.2, 5000)
      if (scenario === 'pause') return '暂停三分钟后继续出帧'
    }
    if (scenario === 'close') {
      assert.ok(/^[a-zA-Z0-9_-]+$/.test(data.sessionId))
      const directory = join(process.env.CINESAIL_MATRIX_CACHE, 'transcode', data.sessionId)
      assert.equal(existsSync(directory), data.mode !== 'direct')
      const began = performance.now()
      await Promise.all([page.waitForEvent('close'), page.close({ runBeforeUnload: true })])
      let cleared = false
      while (performance.now() - began < 15000) {
        if (!existsSync(directory) && !hasEncoder(pid)) { cleared = true; break }
        await delay(50)
      }
      assert.equal(existsSync(directory), false, '关闭页面超过 15 秒仍有转码目录')
      assert.ok(cleared, '关闭页面后临时站点仍有 FFmpeg 子进程')
      const elapsedMs = Math.round(performance.now() - began)
      assert.ok(elapsedMs <= 15000)
      return { pauseSeconds: pauseFirst ? 180 : 0, cleanedMs: elapsedMs }
    }
    if (scenario === 'long') {
      await page.locator('video').evaluate(video => {
        window.matrixWaits = 0
        video.addEventListener('waiting', () => window.matrixWaits++)
      })
      const start = await page.locator('video').evaluate(video => video.currentTime)
      await delay(600000)
      const advanced = await decoded(page, start + 598, 1500) - start
      assert.equal(await page.evaluate(() => window.matrixWaits), 0)
      const seekStart = performance.now()
      await page.locator('video').evaluate(video => { video.currentTime = 688 })
      const at = await decoded(page, 688.15, 5000)
      const seekMs = Math.round(performance.now() - seekStart)
      assert.ok(seekMs <= 5000 && Math.abs(at - 688) <= (title === 'gop2.mkv' ? 2 : 10))
      return { advanced, seekMs, at }
    }
    if (title === '远方来信' || title === 'remote-HLS') {
      assert.equal(data.proxied, !guest)
      assert.equal(data.stream.type, title === '远方来信' ? 'file' : 'hls')
      assert.equal(new URL(data.stream.url, address).origin === origin, !guest)
      const external = [...urls].filter(url => /^https?:/.test(url) && new URL(url).origin !== origin)
      assert.equal(external.length > 0, guest)
      return `${data.mode}/${guest ? '直连' : '站内代理'}`
    }
    if (title === 'multi-audio.mkv') {
      if (data.audio.index === data.audio.tracks[1].index) await switchAt(page, 'audio', /英语|English|中文/)
      const switched = await switchAt(page, 'audio', /日语|Japanese/)
      assert.equal(switched.audio.index, data.audio.tracks[1].index)
      assert.equal(switched.mode, 'remux')
    }
    if (title === 'subs-pgs.mkv') {
      if (data.subtitles.burned) await switchAt(page, 'subtitle', /^关闭$/)
      const switched = await switchAt(page, 'subtitle', /PGS/i)
      assert.equal(switched.mode, guest ? 'remux' : 'video')
      assert.equal(Boolean(switched.subtitles.dropped), guest)
      assert.equal(Boolean(switched.subtitles.burned), !guest)
    }
    if (title === 'subs-text.mkv') await subtitles(page)
    if (title === '4k-high.mkv') {
      if (data.quality === '480p') await switchAt(page, 'quality', /^原画$/)
      const switched = await switchAt(page, 'quality', /^480p$/)
      assert.equal(switched.quality, '480p')
      assert.equal(switched.mode, 'video')
    }
    if (title === '双轨航线') {
      const other = data.versions.find(version => version.id !== data.versionId)
      const switched = await switchAt(page, 'version', other.label)
      assert.equal(switched.versionId, other.id)
    }
    return actualMode === data.mode ? actualMode : `${data.mode} → ${actualMode}`
  } catch (error) {
    failed = true
    throw error
  } finally {
    if (!page.isClosed()) await page.goto('about:blank').finally(() => page.close())
    if (!failed) assert.deepEqual(pageErrors, [])
  }
}

try {
  console.log(`${engine} ${browser.version()} · ${scenario}`)
  const pid = scenario === 'close' ? serverPID() : undefined
  if (pid) assert.equal(hasEncoder(pid), false, '请在临时站点没有其他 FFmpeg 作业时串行测回收')
  for (const guest of scenario === 'formats' ? [false, true] : [false]) {
    const context = await browser.newContext({ baseURL: address, locale: 'zh-CN', viewport: { width: 1280, height: 760 } })
    try {
      const bootstrap = await (await context.request.get('/api/bootstrap')).json()
      assert.ok(bootstrap.libraries?.some(library => library.name === '播放实验'), '只能连接已打开访客的阶段 7 临时测试站')
      if (!guest) {
        const reply = await context.request.post('/api/auth/login', { headers: { 'X-Requested-With': 'CineSail' }, data: { username: 'admin', password: process.env.CINESAIL_QA_PASSWORD } })
        assert.equal(reply.status(), 200)
      }
      const ids = new Map()
      for (const { id } of bootstrap.libraries) {
        const { items } = await (await context.request.get(`/api/libraries/${id}/items?limit=100`)).json()
        for (const item of items) ids.set(item.title, item.id)
      }
      const titles = titlesForScenario(scenario, guest)
      const run = async title => {
        try {
          assert.ok(ids.has(title), `找不到 ${title}`)
          const result = await testFilm({ context, id: ids.get(title), title, guest, expected: expectedTitles[title], pid })
          console.log(`${guest ? '访客' : '管理员'} ${title}`, result)
        } catch (error) {
          errors.push(`${guest ? '访客' : '管理员'} ${title}：${error.message}`)
          console.error(errors.at(-1))
        }
      }
      const selected = selectedTitle ? titles.filter(title => title === selectedTitle) : titles
      if (selectedTitle && !guest) assert.ok(selected.length, `没有这个测试素材：${selectedTitle}`)
      for (const title of selected) await run(title)
      if (scenario === 'formats' && !guest && !selectedTitle) {
        await episodes(context, ids.get('短途'))
        console.log('选集面板、键盘静音与片尾自动下一集通过')
      }
    } finally {
      await context.close()
    }
  }
} finally {
  await browser.close()
}
assert.deepEqual(errors, [])

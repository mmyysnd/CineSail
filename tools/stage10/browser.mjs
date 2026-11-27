import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { access, mkdtemp, readFile, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { setTimeout as sleep } from 'node:timers/promises'
import { gzipSync } from 'node:zlib'

const [url, scenario] = process.argv.slice(2)
if (!process.env.CHROME || !['startup', 'multi', 'low', 'assets', 'browse'].includes(scenario) || !/^http:\/\/(127\.0\.0\.1|localhost):\d+$/.test(url)) {
  throw new Error('CHROME=浏览器路径 node tools/stage10/browser.mjs http://127.0.0.1:端口 startup|multi|low|assets|browse')
}
await access(process.env.CHROME)
const browsers = []
let closing
const expected = { Direct: ['Direct play', '直接播放'], Remux: ['Remux', '重新封装'], Transcode: ['Video transcode', '视频转码'] }
const items = (await (await fetch(`${url}/api/libraries/1/items?limit=60`)).json()).items
const ids = Object.fromEntries(items.map(item => [item.title, item.id]))
if (!Object.keys(expected).every(title => Number.isInteger(ids[title]))) throw new Error('需要名为 Direct、Remux、Transcode 的演示片与开放访客播放的测试站点')

async function until(test, description) {
  const deadline = Date.now() + 30_000
  while (Date.now() < deadline) {
    const result = await test()
    if (result) return result
    await sleep(50)
  }
  throw new Error(`超时：${description}`)
}

async function openBrowser() {
  const profile = await mkdtemp(join(tmpdir(), 'cinesail-bench-'))
  const chrome = spawn(process.env.CHROME, ['--headless', '--remote-debugging-port=0', `--user-data-dir=${profile}`,
    '--no-first-run', '--disable-sync', '--disable-background-networking', '--disable-extensions', '--mute-audio',
    '--autoplay-policy=no-user-gesture-required', '--window-size=600,360', 'about:blank'], { windowsHide: true, stdio: 'ignore' })
  const browser = { chrome, profile, exited: once(chrome, 'exit') }
  browsers.push(browser)
  const port = await until(async () => (await readFile(join(profile, 'DevToolsActivePort'), 'utf8').catch(() => '')).split('\n')[0], '启动浏览器')
  const tabs = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json()
  const socket = new WebSocket(tabs.find(tab => tab.type === 'page').webSocketDebuggerUrl)
  await once(socket, 'open')
  let next = 0
  const pending = new Map()
  socket.addEventListener('message', ({ data }) => {
    const response = JSON.parse(data)
    const wait = pending.get(response.id)
    if (!wait) return
    pending.delete(response.id)
    clearTimeout(wait.timer)
    if (response.error) wait.reject(new Error(response.error.message))
    else wait.resolve(response.result)
  })
  const send = (method, params = {}) => new Promise((resolve, reject) => {
    const id = ++next
    const timer = setTimeout(() => { pending.delete(id); reject(new Error(`超时：${method}`)) }, 30_000)
    pending.set(id, { resolve, reject, timer })
    socket.send(JSON.stringify({ id, method, params }))
  })
  const evaluate = async expression => {
    const result = await send('Runtime.evaluate', { expression, returnByValue: true, awaitPromise: true, userGesture: true })
    if (result.exceptionDetails) throw new Error(result.exceptionDetails.exception?.description || result.exceptionDetails.text)
    return result.result.value
  }
  Object.assign(browser, { send, evaluate, socket })
  return browser
}

async function play(browser, title) {
  await browser.send('Page.navigate', { url: `${url}/item/${ids[title]}` })
  await until(() => browser.evaluate(`Boolean(document.querySelector('.hero-act a[href="/play/${ids[title]}"]'))`), `打开 ${title} 详情`)
  const firstMs = await browser.evaluate(`new Promise((resolve, reject) => {
    const started = performance.now()
    const timer = setTimeout(() => { observer.disconnect(); reject(Error(document.body.innerText.slice(-500))) }, 20000)
    const observer = new MutationObserver(() => {
      const video = document.querySelector('video')
      if (!video) return
      observer.disconnect()
      video.requestVideoFrameCallback(() => {
        clearTimeout(timer)
        window.bench = { longestWaitMs: 0, waits: 0, waitingSince: 0, started }
        video.addEventListener('waiting', () => { window.bench.waitingSince ||= performance.now() })
        video.addEventListener('playing', () => {
          if (!window.bench.waitingSince) return
          window.bench.longestWaitMs = Math.max(window.bench.longestWaitMs, performance.now() - window.bench.waitingSince)
          window.bench.waits++; window.bench.waitingSince = 0
        })
        resolve(Math.round(performance.now() - started))
      })
    })
    observer.observe(document.body, {subtree: true, childList: true})
    document.querySelector('.hero-act a[href="/play/${ids[title]}"]').click()
  })`)
  const mode = await browser.evaluate("document.querySelector('.pl-mode')?.textContent.trim()")
  if (!expected[title].some(label => mode?.startsWith(label))) throw new Error(`${title}: ${mode}, expected ${expected[title]}`)
  const visibleMs = await browser.evaluate(`new Promise(resolve => {
    const visible = () => {
      const layer = document.querySelector('.pl-load')
      if (!layer || Number(getComputedStyle(layer).opacity) < 0.9) resolve(Math.round(performance.now() - window.bench.started))
      else requestAnimationFrame(visible)
    }; visible()
  })`)
  return { firstMs, visibleMs }
}

async function snapshot(browser) {
  return browser.evaluate(`(() => {
    const video = document.querySelector('video')
    if (!video || video.error || video.paused) throw Error('播放已中断：' + document.body.innerText.slice(-200))
    const quality = video.getVideoPlaybackQuality()
    return { at: video.currentTime, frames: quality.totalVideoFrames, dropped: quality.droppedVideoFrames, ...window.bench }
  })()`)
}

async function browse() {
  const browser = await openBrowser()
  await browser.send('Page.navigate', { url: `${url}/lib/1` })
  const card = '.page a[href^="/item/"]'
  const times = []
  for (let index = 0; index < 10; index++) {
    await until(() => browser.evaluate(`Boolean(document.querySelector('${card}'))`), '分类列表')
    const started = performance.now()
    await browser.evaluate(`document.querySelector('${card}').click()`)
    await until(() => browser.evaluate("Boolean(document.querySelector('.hero-act a[href^=\"/play/\"]'))"), '影片详情')
    times.push(Math.round(performance.now() - started))
    await browser.evaluate('history.back()')
    await sleep(1000)
  }
  console.log('detailFromClickMs', times)
}

function closeBrowsers() {
  return closing ??= Promise.all(browsers.map(async browser => {
    if (browser.evaluate) await browser.evaluate("document.querySelector('.pl-top button')?.click()").catch(() => {})
    await sleep(250)
    if (browser.send) await browser.send('Browser.close').catch(() => {})
    else browser.chrome.kill()
    await browser.exited
    browser.socket?.close()
    await rm(browser.profile, { recursive: true, force: true, maxRetries: 8, retryDelay: 200 })
  }))
}
for (const signal of ['SIGINT', 'SIGTERM']) process.once(signal, () => { void closeBrowsers().finally(() => process.exit(130)) })

try {
  if (scenario === 'browse') {
    await browse()
  } else if (scenario === 'assets') {
    const browser = await openBrowser()
    await browser.send('Page.navigate', { url })
    await until(() => browser.evaluate("Boolean(document.querySelector('a[href^=\"/item/\"]'))"), '等待首页内容')
    const scripts = await browser.evaluate("performance.getEntriesByType('resource').map(entry => entry.name).filter(name => new URL(name).pathname.endsWith('.js'))")
    let bytes = 0
    for (const name of new Set(scripts)) {
      if (new URL(name).origin !== url) throw new Error('首页请求了站外脚本')
      const content = await (await fetch(name)).arrayBuffer()
      const size = gzipSync(Buffer.from(content)).length
      console.log(new URL(name).pathname, size)
      bytes += size
    }
    console.log('homepageGzipBytes', bytes)
    if (!bytes || bytes > 120000) throw new Error('首屏脚本超标')
  } else if (scenario === 'startup') {
    const browser = await openBrowser()
    for (const title of Object.keys(expected)) {
      const samples = []
      for (let count = 0; count < 5; count++) samples.push(await play(browser, title))
      const median = key => samples.map(sample => sample[key]).sort((left, right) => left - right)[2]
      console.log(title, { samples, medianFirstMs: median('firstMs'), medianVisibleMs: median('visibleMs') })
    }
  } else {
    const titles = scenario === 'low' ? ['Direct', 'Remux'] : [...Array(6).fill('Direct'), 'Remux', 'Remux', 'Transcode']
    const clients = await Promise.all(titles.map(() => openBrowser()))
    console.log('startup', await Promise.all(clients.map((client, index) => play(client, titles[index]))))
    await Promise.all(clients.map(client => client.evaluate('Object.assign(window.bench, { longestWaitMs: 0, waits: 0, waitingSince: 0 }); true')))
    const starts = await Promise.all(clients.map(snapshot))
    const browseMs = []
    const began = performance.now()
    const browsing = browse().then(() => null, error => error)
    const duration = (scenario === 'low' ? 60 : 600) * 1000
    while (performance.now() - began < duration) {
      const before = performance.now()
      const response = await fetch(`${url}/api/home`)
      if (!response.ok || !(await response.json()).rows) throw new Error('并发浏览失败')
      browseMs.push(Math.round(performance.now() - before))
      await sleep(Math.max(0, Math.min(5000, began + duration - performance.now())))
    }
    const seconds = (performance.now() - began) / 1000
    const ends = await Promise.all(clients.map(snapshot))
    const progress = ends.map((end, index) => ({ title: titles[index], seconds: +(end.at - starts[index].at).toFixed(2),
      frames: end.frames - starts[index].frames, dropped: end.dropped - starts[index].dropped, longestWaitMs: Math.round(end.longestWaitMs), waits: end.waits, stillWaiting: Boolean(end.waitingSince) }))
    const browseError = await browsing
    if (browseError) throw browseError
    console.log(JSON.stringify({ seconds, progress, homeP95Ms: browseMs.sort((left, right) => left - right)[Math.ceil(browseMs.length * 0.95) - 1] }, null, 2))
    if (progress.some(item => item.seconds < seconds - 1 || item.stillWaiting || item.longestWaitMs > 500 || item.frames === 0)) throw new Error('播放不连续')
  }
} finally {
  await closeBrowsers()
}

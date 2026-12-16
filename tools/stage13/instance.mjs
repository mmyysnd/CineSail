import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { createHash, randomBytes } from 'node:crypto'
import { once } from 'node:events'
import { closeSync, openSync } from 'node:fs'
import { chmod, copyFile, mkdir, mkdtemp, readdir, readFile, rm, writeFile } from 'node:fs/promises'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { basename, dirname, join, resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { fileURLToPath } from 'node:url'
import { preparePlayback } from './playback.mjs'

export const root = fileURLToPath(new URL('../../', import.meta.url))
export const movieTitle = 'Signal at Dawn'
export const seriesTitle = 'Signal Islands'

async function hashTree(directory) {
  const hash = createHash('sha256')
  for (const entry of (await readdir(directory, { recursive: true, withFileTypes: true }))
    .filter(entry => entry.isFile()).sort((left, right) => join(left.parentPath, left.name).localeCompare(join(right.parentPath, right.name)))) {
    hash.update(join(entry.parentPath, entry.name)).update(await readFile(join(entry.parentPath, entry.name)))
  }
  return hash.digest('hex')
}

async function prepare(directory) {
  const media = join(directory, 'media')
  const paths = Object.fromEntries(['movies', 'series', 'videos', 'shorts'].map(key => [key, join(media, key)]))
  for (const path of Object.values(paths)) await mkdir(path, { recursive: true })
  const fixtures = await preparePlayback(paths.movies)
  const sample = join(directory, 'sample.mp4')
  const art = join(directory, 'art.jpg')
  const ffmpeg = args => execFileSync('ffmpeg', ['-hide_banner', '-loglevel', 'error', '-nostdin', ...args], { windowsHide: true })
  ffmpeg(['-f', 'lavfi', '-i', 'color=c=teal:s=160x90:r=8', '-t', '1', '-c:v', 'libx264', '-pix_fmt', 'yuv420p', sample])
  ffmpeg(['-i', sample, '-frames:v', '1', art])
  const titles = [movieTitle, 'Signal at Dusk', 'Cape Grey', 'Low Tide', 'North Star']
  for (const [index, title] of titles.entries()) {
    const folder = join(paths.movies, `${title} (${2020 + index})`)
    await mkdir(folder)
    await copyFile(sample, join(folder, `${title}.mp4`))
    await copyFile(art, join(folder, 'poster.jpg'))
    await copyFile(art, join(folder, 'fanart.jpg'))
    await writeFile(join(folder, 'movie.nfo'), `<movie><title>${title}</title><year>${2020 + index}</year><rating>${8 + index / 10}</rating><genre>${index === 0 ? 'Adventure' : 'Drama'}</genre><plot>A lighthouse keeper returns home.</plot></movie>`)
  }
  const show = join(paths.series, `${seriesTitle} (2022)`)
  await mkdir(show)
  await writeFile(join(show, 'tvshow.nfo'), `<tvshow><title>${seriesTitle}</title></tvshow>`)
  for (const season of [1, 2]) {
    const folder = join(show, `Season ${season}`)
    const name = `${seriesTitle} - S0${season}E01`
    await mkdir(folder)
    await copyFile(sample, join(folder, `${name}.mp4`))
    await writeFile(join(folder, `${name}.nfo`), `<episodedetails><title>${season === 1 ? 'Departure' : 'Return Voyage'}</title><season>${season}</season><episode>1</episode></episodedetails>`)
  }
  for (const path of [paths.videos, paths.shorts]) await copyFile(sample, join(path, 'Coast.mp4'))
  const plugin = join(directory, 'skip.csplugin')
  const packer = process.env.CINESAIL_TEST_PACKPLUGIN
  execFileSync(packer || 'go', [...(packer ? [] : ['run', './tools/packplugin']), '--out', plugin, 'plugins/examples/player-skip'], { cwd: root, windowsHide: true })
  return { paths, fixtures: { ...fixtures, series: seriesTitle }, plugin, media }
}

async function freePort() {
  const server = createServer()
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  const { port } = server.address()
  await new Promise((resolve, reject) => server.close(error => error ? reject(error) : resolve()))
  return port
}

export async function startInstance(engine) {
  const directory = await mkdtemp(join(tmpdir(), `cinesail-stage13-${engine}-`))
  console.log(`${engine} 临时站：${directory}`)
  const assets = await prepare(directory)
  const original = await hashTree(assets.media)
  const filename = process.platform === 'win32' ? 'cinesail.exe' : 'cinesail'
  const binary = join(directory, filename)
  await copyFile(process.env.CINESAIL_TEST_BIN || join(root, 'dist', filename), binary)
  await chmod(binary, 0o755)
  const port = await freePort()
  const baseURL = `http://127.0.0.1:${port}`
  const log = openSync(join(directory, 'server.log'), 'wx')
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !/^CINESAIL_/i.test(key)))
  const service = spawn(binary, ['--host', '127.0.0.1', '--port', String(port), '--data', join(directory, 'data')], { cwd: directory, env, windowsHide: true, stdio: ['ignore', log, log] })
  closeSync(log)
  const stopped = once(service, 'exit')
  const stop = async () => {
    if (service.exitCode === null && service.signalCode === null) service.kill()
    await stopped
  }
  try {
    let ready = false
    for (let attempt = 0; attempt < 100; attempt++) {
      if (service.exitCode !== null) break
      try { ready = (await fetch(`${baseURL}/api/health`)).ok } catch { /* not listening yet */ }
      if (ready) break
      await delay(100)
    }
    assert.ok(ready, `临时站未启动：${join(directory, 'server.log')}`)
    return {
      ...assets, baseURL, directory, password: randomBytes(18).toString('hex'), nextPassword: randomBytes(18).toString('hex'),
      async close(keep) {
        await stop()
        assert.equal(await hashTree(assets.media), original, '验收前后媒体文件不一致')
        if (!keep && dirname(resolve(directory)) === resolve(tmpdir()) && basename(directory).startsWith(`cinesail-stage13-${engine}-`)) {
          await rm(directory, { recursive: true, force: true, maxRetries: 3 })
        }
      },
    }
  } catch (error) { await stop(); throw error }
}

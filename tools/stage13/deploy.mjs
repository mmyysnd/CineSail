import assert from 'node:assert/strict'
import { execFileSync, spawnSync } from 'node:child_process'
import { createHash, randomUUID } from 'node:crypto'
import { mkdir, mkdtemp, readFile, realpath, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { basename, dirname, join, resolve } from 'node:path'
import { setTimeout as sleep } from 'node:timers/promises'
import { fileURLToPath } from 'node:url'

const root = fileURLToPath(new URL('../../', import.meta.url))
const [image, option] = process.argv.slice(2)
if (!image || image.startsWith('-') || (option && option !== '--nvenc') || process.argv.length > 4) {
  throw Error('用法：node tools/stage13/deploy.mjs 本地候选镜像 [--nvenc]')
}
const temporary = await realpath(tmpdir())
const work = await mkdtemp(join(temporary, 'cinesail-delivery-'))
const name = `sail-${randomUUID()}`
const media = join(work, 'media')
const certificates = join(work, 'tls')
const movie = join(media, 'Sails (2026).mp4')
const env = { ...process.env, CINESAIL_QA_PASSWORD: randomUUID(), CINESAIL_IMAGE: image,
  CINESAIL_BIND: '127.0.0.1', CINESAIL_PORT: '0', CINESAIL_DATA_DIR: join(work, 'compose-data'), CINESAIL_MEDIA: media }
const run = (program, ...args) => execFileSync(program, args, { cwd: root, env, encoding: 'utf8', windowsHide: true, timeout: 150000 }).trim()
const docker = (...args) => run('docker', ...args)
const compose = (...args) => docker('compose', '-p', name, '-f', resolve(root, 'deploy/docker-compose.yml'), '-f', join(work, 'override.yml'), ...args)
const address = (container, port) => docker('port', container, `${port}/tcp`).split('\n')[0]
const browse = (mode, url) => JSON.parse(run(process.execPath, 'tools/stage12/browser.mjs', mode, url, '/media').split('\n').at(-1))
const containers = []
const start = (label, ...args) => {
  const id = docker('run', '-d', '--name', `${name}-${label}`, ...args)
  containers.push(id)
  return id
}
async function ready(url) {
  for (let attempt = 0; attempt < 90; attempt++) {
    try { if ((await fetch(`${url}/api/health`, { signal: AbortSignal.timeout(2000) })).ok) return } catch {}
    await sleep(400)
  }
  throw Error(`服务未就绪：${url}`)
}
let volume, composed = false
try {
  const id = docker('image', 'inspect', '-f', '{{.Id}}', image)
  await Promise.all([media, certificates, env.CINESAIL_DATA_DIR].map(path => mkdir(path)))
  await writeFile(join(work, 'override.yml'), `services:\n  cinesail:\n    container_name: ${name}-compose\n`)
  run('ffmpeg', '-hide_banner', '-loglevel', 'error', '-nostdin', '-f', 'lavfi', '-i', 'testsrc2=size=1280x720:rate=24', '-f', 'lavfi', '-i', 'sine=frequency=440', '-t', '30', '-c:v', 'libx264', '-threads', '2', '-preset', 'veryfast', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-movflags', '+faststart', movie)
  const digest = async () => createHash('sha256').update(await readFile(movie)).digest('hex')
  const before = await digest()
  volume = docker('volume', 'create', `${name}-db`)
  const dataMount = `type=volume,source=${volume},target=/data`
  const site = start('run', ...(option ? ['--gpus', 'all'] : []), '-p', '127.0.0.1::7245', '-p', '127.0.0.1::443', '-p', '127.0.0.1::8443', '--mount', dataMount, '--mount', `type=bind,source=${media},target=/media,readonly`, id)
  let url = `http://${address(site, 7245)}`
  await ready(url)
  console.log('Docker run', browse('setup', url))
  composed = true
  compose('up', '-d', '--pull', 'never', '--wait')
  console.log('Compose', browse('setup', `http://${address(`${name}-compose`, 7245)}`))

  const nginxExample = await readFile(resolve(root, 'deploy/nginx.conf.example'), 'utf8')
  const readme = await readFile(resolve(root, 'README.md'), 'utf8')
  const caddyExample = readme.match(/^```caddyfile\r?\n([\s\S]+?)\r?\n```$/m)?.[1]
  assert.ok(caddyExample, 'README.md 缺少 Caddyfile 示例')
  run(process.env.OPENSSL || 'openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1', '-subj', '/CN=localhost', '-addext', 'subjectAltName=DNS:localhost,IP:127.0.0.1', '-keyout', join(certificates, 'privkey.pem'), '-out', join(certificates, 'fullchain.pem'))
  await writeFile(join(certificates, 'nginx.conf'), nginxExample.replaceAll('video.example.com', 'localhost').replaceAll('/path/to/', '/tls/'))
  const caddy = caddyExample.replace('video.example.com {', 'https://localhost:8443 {\n    tls /tls/fullchain.pem /tls/privkey.pem\n    log')
  await writeFile(join(certificates, 'Caddyfile'), `{\n    auto_https disable_redirects\n}\n${caddy}\n`)
  const tlsMount = ['--network', `container:${site}`, '--mount', `type=bind,source=${certificates},target=/tls,readonly`]
  const nginx = start('nginx', ...tlsMount, '--mount', `type=bind,source=${join(certificates, 'nginx.conf')},target=/etc/nginx/conf.d/default.conf,readonly`, 'nginx:stable-alpine')
  const caddyId = start('caddy', ...tlsMount, 'caddy:2-alpine', 'caddy', 'run', '--config', '/tls/Caddyfile', '--adapter', 'caddyfile')
  for (const [proxy, port] of [[nginx, 443], [caddyId, 8443]]) {
    const https = `https://localhost:${address(site, port).split(':').at(-1)}`
    const result = browse('login', https)
    const logs = spawnSync('docker', ['logs', proxy], { encoding: 'utf8', windowsHide: true })
    assert.equal(logs.status, 0)
    assert.ok((logs.stdout + logs.stderr).includes(result.client.ip), '代理日志与应用的客户端 IP 不一致')
    console.log(`HTTPS ${port === 443 ? 'Nginx' : 'Caddy'}`, result)
  }

  const headers = { 'Content-Type': 'application/json', 'X-Requested-With': 'CineSail' }
  const api = async (path, method = 'GET', body) => {
    const response = await fetch(url + path, { method, headers, body: body && JSON.stringify(body), signal: AbortSignal.timeout(30000) })
    assert.ok(response.ok, `${method} ${path.split('/')[2]}: ${response.status}`)
    return response
  }
  const login = async () => {
    const response = await api('/api/auth/login', 'POST', { username: 'captain', password: env.CINESAIL_QA_PASSWORD })
    headers.Cookie = response.headers.getSetCookie().find(value => value.startsWith('cs_session=')).split(';')[0]
  }
  await login()
  const getSettings = async () => (await api('/api/console/settings')).json()
  if (option) {
    await api('/api/console/settings', 'PATCH', { 'transcode.hwaccel': 'nvenc' })
    let hardware
    for (let attempt = 0; attempt < 50; attempt++) {
      hardware = (await getSettings()).info.hardware
      if (hardware.ready && hardware.active === 'nvenc') break
      await sleep(600)
    }
    assert.equal(hardware.active, 'nvenc')
    const item = (await (await api('/api/libraries/1/items')).json()).items.find(entry => entry.title === 'Sails')
    const result = await (await api('/api/playback/start', 'POST', { itemId: item.id, quality: '480p', caps: { containers: ['mp4', 'mse'], video: [{ codec: 'h264', maxBitDepth: 8 }], audio: ['aac'] } })).json()
    assert.equal(result.mode, 'video')
    try {
      const encoder = async () => {
        for (let attempt = 0; attempt < 30; attempt++) {
          if (docker('top', site, '-eo', 'pid,args').includes('h264_nvenc')) return
          await sleep(100)
        }
        throw Error('未见到实际工作的硬件编码器')
      }
      const [segment] = await Promise.all([api(result.stream.url.replace('index.m3u8', 'seg-00000.m4s')).then(response => response.arrayBuffer()), encoder()])
      assert.ok(segment.byteLength > 1024)
      console.log(`NVENC：h264_nvenc，首个分段 ${segment.byteLength} 字节`)
    } finally { await api(`/api/playback/${result.sessionId}/stop`, 'POST', {}) }
  }
  const siteName = (await getSettings()).values['site.name']
  assert.equal(typeof siteName, 'string')
  docker('exec', site, 'cinesail', 'backup', '/data/roundtrip.db')
  await api('/api/console/settings', 'PATCH', { 'site.name': `${name}-after-backup` })
  assert.equal((await getSettings()).values['site.name'], `${name}-after-backup`)
  docker('stop', site)
  docker('run', '--rm', '--network', 'none', '--mount', dataMount, id, 'restore', '/data/roundtrip.db')
  docker('start', site)
  url = `http://${address(site, 7245)}`
  await ready(url)
  delete headers.Cookie
  await login()
  assert.equal((await getSettings()).values['site.name'], siteName)
  assert.equal(await digest(), before)
  console.log('备份、改动、停服恢复、原账号登录及片源只读校验通过。')
} finally {
  const cleanup = async (label, run) => {
    try { await run() } catch (error) { console.error(`清理失败（${label}）：`, error.message) }
  }
  if (composed) await cleanup('compose down', () => compose('down', '--volumes'))
  for (const container of containers.reverse()) {
    await cleanup(`容器 ${container}`, () => docker('rm', '-fv', container))
  }
  if (volume) await cleanup(`数据卷 ${volume}`, () => docker('volume', 'rm', volume))
  await cleanup('临时目录', async () => {
    if (dirname(await realpath(work)) === temporary && basename(work).startsWith('cinesail-delivery-')) {
      await rm(work, { recursive: true, force: true })
    }
  })
}

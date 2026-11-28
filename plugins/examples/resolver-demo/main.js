// 示例：播放解析。
//
// 真实的解析插件会带着登录凭据去问网盘或直播平台"这个分享链接现在的直链是什么"；
// 这个示例把它简化成：demo://<路径>  →  <管理员填写的服务器地址>/<路径>。
// 演示的要点：
//   · 清单里的 resolver.schemes 认领 demo:// 开头的 .strm；别的地址不会交给这个插件
//   · "config:server" 网络权限：只能访问管理员亲手填写的那台服务器（可以是内网地址）
//   · 用 cs.http.fetch 确认文件确实存在，用 cs.cache 记住结果
//   · 返回 headers 的地址只能经由服务器播放；返回 expiresInSec 告诉网站多久之后要重新解析

const CONTAINERS = { mp4: 'mp4', m4v: 'mp4', mkv: 'mkv', webm: 'webm', mov: 'mov', ts: 'ts' }

function serverBase(value) {
  return String(value || '')
    .trim()
    .replace(/\/+$/, '')
}

// 只接受相对路径：不让 .strm 里的内容跳出填写的服务器。
function cleanPath(url) {
  const rest = url.replace(/^demo:\/\//i, '')
  const path = rest.split(/[?#]/)[0]
  const parts = path.split('/').filter(Boolean)
  if (!parts.length || parts.some((part) => part === '..' || part === '.')) return null
  return parts.map(encodeURIComponent).join('/')
}

function authHeaders() {
  const token = cs.config.get('token')
  return token ? { 'X-Demo-Token': String(token) } : undefined
}

module.exports = {
  resolver: {
    resolve(req) {
      const path = cleanPath(req.url)
      if (!path) return null
      const base = serverBase(cs.config.get('server'))
      const address = base + '/' + path
      const headers = authHeaders()
      const ttl = Number(cs.config.get('ttl')) || 300

      // 同一个文件短时间内不必再问一遍服务器。令牌换了要重新确认，所以把它的摘要也算进键里。
      const tokenMark = headers ? cs.util.hash('sha256', headers['X-Demo-Token']).slice(0, 12) : ''
      const cacheKey = 'file:' + tokenMark + ':' + address
      let known = cs.cache.get(cacheKey)
      if (!known) {
        const response = cs.http.fetch(address, { method: 'HEAD', headers, timeoutMs: 8000 })
        if (response.status === 404) return null
        if (!response.ok) throw new Error('the server answered ' + response.status)
        known = { sizeBytes: Number(response.headers['content-length']) || undefined }
        cs.cache.set(cacheKey, known, Math.min(ttl, 600))
      }

      const extension = (path.split('.').pop() || '').toLowerCase()
      const result = {
        url: address,
        type: extension === 'm3u8' ? 'hls' : 'file',
        expiresInSec: ttl,
        container: CONTAINERS[extension],
        sizeBytes: known.sizeBytes,
      }
      // 带请求头的地址由服务器去访问；浏览器直连时（req.proxied 为 false）不需要也带不了。
      if (headers) result.headers = headers
      cs.log.info('resolved', req.url, req.proxied ? '(via server)' : '(direct)')
      return result
    },
  },

  validateConfig(config) {
    const base = serverBase(config.server)
    if (!/^https?:\/\/[^\s/]+/i.test(base)) {
      return { ok: false, fields: { server: cs.i18n.t('badAddress') } }
    }
    try {
      cs.http.fetch(base + '/', { method: 'HEAD', timeoutMs: 5000 })
    } catch (error) {
      return { ok: false, message: cs.i18n.t('unreachable'), fields: { server: String(error.message || error) } }
    }
    return { ok: true, message: cs.i18n.t('ready') }
  },
}

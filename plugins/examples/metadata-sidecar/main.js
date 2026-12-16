// 示例：元数据 + 海报。
//
// 真实的资料插件会用 cs.http.fetch 去问资料站；这个示例把"资料站"换成下面这张自带的表，
// 所以不联网也能跑，适合照着改，也用作插件宿主的自动化测试素材。
// 演示的要点：
//   · metadata.lookup / artwork.lookup 的请求与返回；找不到时返回 null（宁缺毋滥）
//   · 按 req.language 给出对应语言的资料
//   · 图片地址来自管理员填写的配置项，对应清单里的 "config:imageBase" 网络权限
//   · validateConfig：保存前检查填写的地址，并给"测试"按钮用
//   · cs.cache：把查过的结果记一会儿

const CATALOG = [
  {
    key: 'echo-north',
    year: 2023,
    externalIds: { sidecar: 'sc-1001' },
    zh: {
      title: '北纬的回声',
      overview: '一位录音师回到北方的故乡，想在老灯塔拆除之前，把这座小城的声音一一录下来。',
      tagline: '有些地方，只能用耳朵回去。',
      genres: ['剧情', '家庭'],
    },
    'zh-TW': {
      title: '北緯的回聲',
      overview: '一位錄音師回到北方的故鄉，想趕在老燈塔拆除前，錄下小鎮裡每一種聲音。',
      tagline: '有些地方，只能用耳朵回去。',
      genres: ['劇情', '家庭'],
      people: [
        { name: '林知夏', kind: 'actor', role: '周南', order: 1 },
        { name: '許望舒', kind: 'actor', role: '老站長', order: 2 },
        { name: '陳嶼', kind: 'director' },
      ],
    },
    en: {
      title: 'Echoes of the North',
      overview:
        'A sound recordist returns to her northern hometown to capture its voices before the old lighthouse is torn down.',
      tagline: 'Some places you can only return to by ear.',
      genres: ['Drama', 'Family'],
    },
    rating: 7.8,
    runtimeMinutes: 104,
    countries: ['CN'],
    people: [
      { name: '林知夏', kind: 'actor', role: '周南', order: 1 },
      { name: '许望舒', kind: 'actor', role: '老站长', order: 2 },
      { name: '陈屿', kind: 'director' },
    ],
    poster: 'echo-north.jpg',
    backdrop: 'echo-north-wide.jpg',
  },
  {
    key: 'paper-boat',
    year: 2021,
    externalIds: { sidecar: 'sc-1002' },
    zh: {
      title: '纸船与海',
      overview: '暑假的最后一周，两个孩子决定把一百只纸船放进海里，看哪一只能漂到对岸。',
      genres: ['儿童', '冒险'],
    },
    'zh-TW': {
      title: '紙船與海',
      overview: '暑假最後一週，兩個孩子決定將一百艘紙船放進海裡，看看哪一艘能漂到對岸。',
      genres: ['兒童', '冒險'],
      people: [
        { name: '宋小滿', kind: 'actor', role: '阿澄', order: 1 },
        { name: '顧北', kind: 'director' },
        { name: '顧北', kind: 'writer' },
      ],
    },
    en: {
      title: 'Paper Boats',
      overview:
        'In the last week of summer, two children set a hundred paper boats on the sea to find out which one reaches the other shore.',
      genres: ['Children', 'Adventure'],
    },
    rating: 7.1,
    runtimeMinutes: 88,
    countries: ['CN'],
    people: [
      { name: '宋小满', kind: 'actor', role: '阿澄', order: 1 },
      { name: '顾北', kind: 'director' },
      { name: '顾北', kind: 'writer' },
    ],
    poster: 'paper-boat.jpg',
    backdrop: 'paper-boat-wide.jpg',
  },
  {
    key: 'night-beacon',
    year: 2024,
    externalIds: { sidecar: 'sc-1003' },
    zh: {
      title: '夜航灯塔',
      overview: '暴风雨之夜，守塔人收到一段没有署名的无线电呼叫，对方说自己就在灯光照不到的地方。',
      tagline: '光照不到的地方，也有人在等。',
      genres: ['悬疑', '惊悚'],
    },
    'zh-TW': {
      title: '夜航燈塔',
      overview: '暴風雨中，守塔人收到一通來路不明的無線電呼叫。對方說，自己就在燈光照不到的地方。',
      tagline: '光照不到的地方，也有人在等。',
      genres: ['懸疑', '驚悚'],
      people: [
        { name: '沈星回', kind: 'actor', role: '守塔人', order: 1 },
        { name: '梁晚', kind: 'actor', role: '呼叫者', order: 2 },
        { name: '聞笛', kind: 'director' },
      ],
    },
    en: {
      title: 'Night Beacon',
      overview:
        'On a stormy night a lighthouse keeper picks up an unsigned radio call from someone who says they are just beyond the reach of the light.',
      tagline: 'Someone is waiting where the light cannot reach.',
      genres: ['Mystery', 'Thriller'],
    },
    rating: 8.2,
    runtimeMinutes: 117,
    countries: ['CN'],
    people: [
      { name: '沈星回', kind: 'actor', role: '守塔人', order: 1 },
      { name: '梁晚', kind: 'actor', role: '呼叫者', order: 2 },
      { name: '闻笛', kind: 'director' },
    ],
    poster: 'night-beacon.jpg',
    backdrop: 'night-beacon-wide.jpg',
  },
]

function normalize(text) {
  return String(text || '')
    .toLowerCase()
    .replace(/[\s·:：,，.。!！?？'"“”‘’\-_]/g, '')
}

// 先按外部编号精确查，再按"标题 + 年份"保守地比对：年份对不上就当作没找到。
function find(req) {
  const known = req.externalIds && req.externalIds.sidecar
  if (known) {
    const byId = CATALOG.find((entry) => entry.externalIds.sidecar === known)
    if (byId) return byId
  }
  const wanted = [normalize(req.title), normalize(req.originalTitle)].filter(Boolean)
  return (
    CATALOG.find(
      (entry) =>
        [entry.zh, entry['zh-TW'], entry.en].some((text) => wanted.includes(normalize(text.title))) &&
        (!req.year || !entry.year || req.year === entry.year),
    ) || null
  )
}

function imageBase() {
  const base = String(cs.config.get('imageBase') || '').trim()
  return base ? base.replace(/\/+$/, '') : ''
}

function imageUrl(file) {
  const base = imageBase()
  return base && file ? base + '/posters/' + file : undefined
}

module.exports = {
  metadata: {
    lookup(req) {
      // 这张表里只有电影；剧集、季、分集一律回答"没找到"。
      if (req.type !== 'movie') return null
      const cacheKey = 'meta:' + req.language + ':' + normalize(req.title) + ':' + (req.year || '')
      const cached = cs.cache.get(cacheKey)
      if (cached !== undefined) return cached

      const entry = find(req)
      let result = null
      if (entry) {
        const language = String(req.language).toLowerCase()
        let text = entry.en
        if (language === 'zh-tw') text = entry['zh-TW']
        else if (language.split('-')[0] === 'zh') text = entry.zh
        result = {
          title: text.title,
          originalTitle: entry.zh.title,
          year: entry.year,
          overview: text.overview,
          tagline: text.tagline,
          genres: text.genres,
          rating: entry.rating,
          runtimeMinutes: entry.runtimeMinutes,
          countries: entry.countries,
          externalIds: entry.externalIds,
          images: {},
        }
        if (cs.config.get('withPeople') !== false) result.people = text.people || entry.people
        const poster = imageUrl(entry.poster)
        if (poster) result.images.poster = poster
        cs.log.debug('matched', req.title, '->', entry.key)
      }
      // 找到与没找到都记十分钟：同一次扫描里不必重复比对。
      cs.cache.set(cacheKey, result, 600)
      return result
    },
  },

  artwork: {
    lookup(req) {
      if (req.type !== 'movie' || !imageBase()) return null
      const entry = find(req)
      if (!entry) return null
      const out = {}
      if (req.need.indexOf('poster') >= 0) out.poster = [{ url: imageUrl(entry.poster), width: 600, height: 900 }]
      if (req.need.indexOf('backdrop') >= 0)
        out.backdrop = [{ url: imageUrl(entry.backdrop), width: 1280, height: 720 }]
      return out.poster || out.backdrop ? out : null
    },
  },

  // 保存配置之前、以及管理员点"测试"时调用。config 是面板上此刻填写的值。
  validateConfig(config) {
    const base = String(config.imageBase || '').trim()
    if (!base) return { ok: true }
    if (!/^https?:\/\/[^\s/]+/i.test(base)) {
      return { ok: false, fields: { imageBase: cs.i18n.t('badAddress') } }
    }
    try {
      const response = cs.http.fetch(base.replace(/\/+$/, '') + '/posters/' + CATALOG[0].poster, {
        method: 'HEAD',
        timeoutMs: 5000,
      })
      if (!response.ok) {
        return { ok: false, fields: { imageBase: cs.i18n.t('noPosters', { status: response.status }) } }
      }
    } catch (error) {
      return { ok: false, message: cs.i18n.t('unreachable'), fields: { imageBase: String(error.message || error) } }
    }
    return { ok: true, message: cs.i18n.t('ready') }
  },
}

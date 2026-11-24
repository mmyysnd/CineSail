// 文案检查：各语言的语言包必须与基准语言（zh-CN）一致。
//   · 命名空间文件一一对应
//   · 键集合一致（基准里以 .other 结尾的键，其他语言可以额外提供 .one 等复数形式）
//   · {参数} 占位符一致
//   · 没有空文案
//   · 语言目录与语言注册表一一对应
// 用法：npm run i18n:check（已接入 scripts/test.sh 与持续集成）
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const BASE = 'zh-CN'
const PLURAL = /\.(zero|one|two|few|many)$/
const web = fileURLToPath(new URL('..', import.meta.url))

// 正式语言包，以及只在开发期使用的陈列页文案（同样要求中英文齐全）。
const roots = ['src/i18n/locales', 'src/dev/locales']
const registry = 'src/i18n/index.ts'

const problems = []
const say = (where, what) => problems.push(`  ${where}：${what}`)

const params = (text) => new Set([...text.matchAll(/\{(\w+)\}/g)].map((m) => m[1]))
const sameSet = (a, b) => a.size === b.size && [...a].every((x) => b.has(x))

async function readDict(file) {
  const mod = await import(pathToFileURL(file).href)
  return mod.default
}

let total = 0
const seenLangs = new Set()

for (const rel of roots) {
  const root = join(web, rel)
  if (!existsSync(root)) continue
  const langs = readdirSync(root, { withFileTypes: true })
    .filter((d) => d.isDirectory())
    .map((d) => d.name)
  if (!langs.includes(BASE)) {
    say(rel, `缺少基准语言目录 ${BASE}`)
    continue
  }
  langs.forEach((l) => seenLangs.add(l))
  const files = (lang) =>
    readdirSync(join(root, lang))
      .filter((f) => f.endsWith('.ts'))
      .sort()
  const baseFiles = files(BASE)

  for (const lang of langs) {
    const own = files(lang)
    for (const f of baseFiles) if (!own.includes(f)) say(`${rel}/${lang}`, `缺少文件 ${f}`)
    for (const f of own) if (!baseFiles.includes(f)) say(`${rel}/${lang}`, `多出文件 ${f}（基准语言里没有）`)
  }

  for (const file of baseFiles) {
    const base = await readDict(join(root, BASE, file))
    total += Object.keys(base).length
    for (const [key, value] of Object.entries(base)) {
      if (typeof value !== 'string' || !value.trim()) say(`${rel}/${BASE}/${file}`, `"${key}" 是空的`)
      if (PLURAL.test(key) && !(key.replace(PLURAL, '.other') in base))
        say(`${rel}/${BASE}/${file}`, `"${key}" 缺少对应的 .other 形式`)
    }
    for (const lang of langs) {
      if (lang === BASE || !existsSync(join(root, lang, file))) continue
      const where = `${rel}/${lang}/${file}`
      const dict = await readDict(join(root, lang, file))
      for (const key of Object.keys(base)) if (!(key in dict)) say(where, `缺少 "${key}"`)
      for (const [key, value] of Object.entries(dict)) {
        if (typeof value !== 'string' || !value.trim()) {
          say(where, `"${key}" 是空的`)
          continue
        }
        const variantOf = PLURAL.test(key) ? key.replace(PLURAL, '.other') : null
        const ref = key in base ? key : variantOf && variantOf in base ? variantOf : null
        if (!ref) {
          say(where, `多出 "${key}"（基准语言里没有）`)
          continue
        }
        const want = params(base[ref])
        const got = params(value)
        // 复数的单数形式可以不写数量（如 "1 season" 写成 "a season"），其余参数必须一致。
        if (variantOf && ref === variantOf) {
          got.add('n')
          want.add('n')
        }
        if (!sameSet(want, got))
          say(
            where,
            `"${key}" 的参数不一致：基准是 {${[...want].join('} {')}}，这里是 {${[...got].join('} {')}}`,
          )
      }
    }
  }
}

// 语言目录与注册表一一对应。
const source = readFileSync(join(web, registry), 'utf8')
const block = source.match(/export const languages = \[([\s\S]*?)\]/)
const registered = new Set([...(block?.[1] ?? '').matchAll(/id:\s*'([^']+)'/g)].map((m) => m[1]))
if (!registered.size) say(registry, '没有找到语言注册表')
const official = readdirSync(join(web, roots[0]), { withFileTypes: true })
  .filter((d) => d.isDirectory())
  .map((d) => d.name)
for (const l of official) if (!registered.has(l)) say(registry, `语言目录 ${l} 没有在注册表登记`)
for (const l of registered) if (!official.includes(l)) say(registry, `注册表里的 ${l} 没有对应的语言目录`)

if (problems.length) {
  console.error(`文案检查没有通过，共 ${problems.length} 处：`)
  console.error(problems.join('\n'))
  process.exit(1)
}
console.log(`文案检查通过：${seenLangs.size} 种语言，${total} 条文案，键与参数一致。`)

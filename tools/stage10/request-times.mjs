import { createInterface } from 'node:readline/promises'

const times = new Map(['/api/home', '/api/libraries/1/items', '/api/search/suggest'].map(path => [path, []]))
const multiplier = { ns: 0.000001, 'µs': 0.001, ms: 1, s: 1000 }
for await (const line of createInterface({ input: process.stdin })) {
  const match = line.match(/method=GET path=(\S+) .*status=200 .*duration=([\d.]+)(ns|µs|ms|s)$/u)
  if (match && times.has(match[1])) times.get(match[1]).push(Number(match[2]) * multiplier[match[3]])
}
for (const [path, samples] of times) {
  if (samples.length !== 11) throw new Error(`${path}: 预期 11 个成功响应，实际 ${samples.length}`)
  samples.sort((left, right) => left - right)
  console.log(`${path}: median ${samples[5].toFixed(2)} ms, max ${samples.at(-1).toFixed(2)} ms`)
}

import { beforeAll, describe, expect, it } from 'vitest'
import type { ScraperPlugin } from '@/api/types'
import { ensureNamespace, setLang } from '@/i18n'
import {
  canRefill,
  chosenScrapers,
  dropSlots,
  moved,
  nearestSlot,
  rowShifts,
  sameScrapers,
  scraperRows,
  scrapersToSave,
} from '@/views/console/scrapers'
import { scanBusy, scanPercent, scanText } from '@/views/console/text'

const now = new Date(2026, 11, 3, 14, 30).getTime()

beforeAll(async () => {
  await setLang('zh-CN', false)
  await ensureNamespace('console')
})

function plugin(id: string, provides: string[], status: ScraperPlugin['status'] = 'running'): ScraperPlugin {
  return { id, name: id, provides, status }
}

describe('插件刮削的进度', () => {
  const idle = { phase: 'idle' as const, completed: 0, total: 0 }

  it('扫描结束后刮削还在排队或进行时，不显示成空闲', () => {
    const queued = {
      state: 'idle' as const,
      lastScanAt: now / 1000 - 300,
      progress: { ...idle, scrape: { state: 'queued' as const, completed: 0, total: 0 } },
    }
    expect(scanBusy(queued)).toBe(true)
    expect(scanText(queued, now)).toBe('等待刮削资料')
    expect(scanPercent(queued)).toBeNull()

    const running = {
      scanState: 'idle' as const,
      lastScanAt: now / 1000 - 300,
      progress: { ...idle, scrape: { state: 'running' as const, completed: 3, total: 12 } },
    }
    expect(scanBusy(running)).toBe(true)
    expect(scanText(running, now)).toBe('正在刮削资料　3 / 12')
    expect(scanPercent(running)).toBe(25)

    // 刚开始、还没数出有多少条目时不写数字，进度条来回滑动。
    const starting = {
      state: 'idle' as const,
      progress: { ...idle, scrape: { state: 'running' as const, completed: 0, total: 0 } },
    }
    expect(scanText(starting, now)).toBe('正在刮削资料')
    expect(scanPercent(starting)).toBeNull()
  })

  it('刮削结束后回到"上次扫描"', () => {
    const done = { state: 'idle' as const, lastScanAt: now / 1000 - 300, progress: idle }
    expect(scanBusy(done)).toBe(false)
    expect(scanText(done, now)).toBe('5 分钟前')
    expect(scanPercent(done)).toBeUndefined()
    expect(scanBusy({ scanState: 'idle' })).toBe(false)
  })

  it('扫描在进行时以扫描的进度为准', () => {
    const scrape = { state: 'running' as const, completed: 9, total: 10 }
    const probing = {
      state: 'scanning' as const,
      progress: { phase: 'probe' as const, completed: 1, total: 4, scrape },
    }
    expect(scanBusy(probing)).toBe(true)
    expect(scanText(probing, now)).toBe('正在读取媒体信息　1 / 4')
    expect(scanPercent(probing)).toBe(25)
    const waiting = { scanState: 'queued' as const, progress: { ...idle, scrape } }
    expect(scanText(waiting, now)).toBe('等待扫描')
    expect(scanPercent(waiting)).toBeNull()
    // 数据盘空间不足而暂停时，照旧只说暂停。
    const paused = {
      state: 'idle' as const,
      progress: { phase: 'disk_low' as const, completed: 0, total: 0, scrape },
    }
    expect(scanText(paused, now)).toBe('已暂停，等待数据盘腾出空间')
    expect(scanPercent(paused)).toBeUndefined()
  })
})

describe('分类选用的刮削插件', () => {
  const offered = [
    plugin('t.alpha', ['metadata']),
    plugin('t.beta', ['analyzer']),
    plugin('t.gamma', ['metadata', 'artwork'], 'needs_setup'),
  ]

  it('没有单独设置过的分类摆出全部插件，按「插件」页的顺序', () => {
    expect(chosenScrapers(undefined, offered)).toEqual(['t.alpha', 't.beta', 't.gamma'])
    expect(chosenScrapers(undefined, [])).toEqual([])
  })

  it('设置过的分类只摆出保存的那些里此刻可以选用的，先后不变', () => {
    expect(chosenScrapers(['t.gamma', 't.gone', 't.alpha', 't.gamma'], offered)).toEqual([
      't.gamma',
      't.alpha',
    ])
    expect(chosenScrapers([], offered)).toEqual([])
  })

  it('列表开始时选用的在前，没选用的按「插件」页的顺序跟在后面', () => {
    expect(scraperRows(['t.gamma', 't.alpha'], offered)).toEqual(['t.gamma', 't.alpha', 't.beta'])
    expect(scraperRows([], offered)).toEqual(['t.alpha', 't.beta', 't.gamma'])
    expect(scraperRows(['t.gone', 't.beta'], offered)).toEqual(['t.beta', 't.alpha', 't.gamma'])
  })

  it('保存时不丢掉此刻没法选用的插件', () => {
    // 保存过、但已经停用或卸载的插件界面上看不到：跟在后面原样保留，重新启用后照旧生效。
    expect(scrapersToSave(['t.beta'], ['t.gone', 't.alpha', 't.away'], offered)).toEqual([
      't.beta',
      't.gone',
      't.away',
    ])
    expect(scrapersToSave([], ['t.gone'], offered)).toEqual(['t.gone'])
    expect(scrapersToSave(['t.alpha', 't.beta'], undefined, offered)).toEqual(['t.alpha', 't.beta'])
    expect(scrapersToSave([], undefined, offered)).toEqual([])
  })

  it('比较两个选择时先后也算', () => {
    expect(sameScrapers(['t.alpha', 't.beta'], ['t.alpha', 't.beta'])).toBe(true)
    expect(sameScrapers(['t.alpha', 't.beta'], ['t.beta', 't.alpha'])).toBe(false)
    expect(sameScrapers(['t.alpha'], ['t.alpha', 't.beta'])).toBe(false)
    expect(sameScrapers([], [])).toBe(true)
  })

  it('知道重新读取之后有没有插件能把资料刮回来', () => {
    // 没有单独设置过：只要有正在运行的元数据或海报插件。
    expect(canRefill(undefined, offered)).toBe(true)
    expect(canRefill(undefined, [])).toBe(false)
    // 只选了文件识别插件、选中的插件没在运行、或者一个都没选：清掉的资料不会再回来。
    expect(canRefill(['t.beta'], offered)).toBe(false)
    expect(canRefill(['t.gamma'], offered)).toBe(false)
    expect(canRefill([], offered)).toBe(false)
    expect(canRefill(['t.gone'], offered)).toBe(false)
    expect(canRefill(['t.beta', 't.alpha'], offered)).toBe(true)
  })
})

describe('拖动排序的位置计算', () => {
  // 三行，高度不同，行与行之间隔 8。
  const rows = { tops: [100, 148, 236], heights: [40, 80, 40], gap: 8 }

  it('挪动列表里的一项', () => {
    expect(moved(['a', 'b', 'c'], 0, 2)).toEqual(['b', 'c', 'a'])
    expect(moved(['a', 'b', 'c'], 2, 0)).toEqual(['c', 'a', 'b'])
    expect(moved(['a', 'b', 'c'], 1, 1)).toEqual(['a', 'b', 'c'])
  })

  it('算出被拖的行排到各个位置时的落点', () => {
    // 第一行排到第 0、1、2 位：前面分别有 0、1、2 行。
    expect(dropSlots(rows, 0)).toEqual([100, 188, 236])
    expect(dropSlots(rows, 1)).toEqual([100, 148, 196])
    expect(dropSlots(rows, 2)).toEqual([100, 148, 236])
  })

  it('离哪个落点最近就排到哪个位置', () => {
    const slots = dropSlots(rows, 0)
    expect(nearestSlot(slots, 100)).toBe(0)
    expect(nearestSlot(slots, 140)).toBe(0)
    expect(nearestSlot(slots, 150)).toBe(1)
    expect(nearestSlot(slots, 500)).toBe(2)
    expect(nearestSlot(slots, -50)).toBe(0)
  })

  it('其余各行按各自的高度让位', () => {
    // 第一行（高 40）挪到最后：后两行各上移 48，它自己下移 136。
    expect(rowShifts(rows, 0, 2)).toEqual([136, -48, -48])
    // 最后一行挪到最前：前两行各下移 48，它自己上移 136。
    expect(rowShifts(rows, 2, 0)).toEqual([48, 48, -136])
    // 中间一行（高 80）与第一行对调。
    expect(rowShifts(rows, 1, 0)).toEqual([88, -48, 0])
    expect(rowShifts(rows, 1, 1)).toEqual([0, 0, 0])
  })
})

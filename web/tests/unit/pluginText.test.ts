import { beforeAll, describe, expect, it } from 'vitest'
import type { PluginInfo } from '@/api/types'
import { ensureNamespace, setLang } from '@/i18n'
import {
  networkLabel,
  pluginIcon,
  pluginNotice,
  pluginSchedule,
  pluginTaskState,
  pluginText,
  pointLabel,
  statusLabel,
  statusTone,
} from '@/views/console/pluginText'

const base: PluginInfo = {
  id: 'demo.x',
  name: 'X',
  version: '1.0.0',
  provides: ['metadata'],
  enabled: true,
  status: 'running',
  dev: false,
  hasConfig: false,
  installedAt: 0,
  updatedAt: 0,
}

beforeAll(async () => {
  await setLang('zh-CN', false)
  await ensureNamespace('console')
})

describe('插件页的文字', () => {
  it('清单里的文字按界面语言取，没有时退回英文', async () => {
    expect(pluginText('Plain')).toBe('Plain')
    expect(pluginText({ 'zh-CN': '演示', en: 'Demo' })).toBe('演示')
    expect(pluginText({ zh: '演示', en: 'Demo' })).toBe('演示')
    expect(pluginText({ en: 'Demo' })).toBe('Demo')
    expect(pluginText(undefined)).toBe('')
    await setLang('zh-TW', false)
    expect(pluginText({ 'zh-TW': '範例', zh: '示例', en: 'Demo' })).toBe('範例')
    expect(pluginText({ zh: '示例', en: 'Demo' })).toBe('示例')
    expect(pluginText({ 'zh-CN': '演示', en: 'Demo' })).toBe('Demo')
    await setLang('en', false)
    expect(pluginText({ 'zh-CN': '演示', en: 'Demo' })).toBe('Demo')
    await setLang('zh-CN', false)
  })

  it('状态、扩展点与图标', () => {
    expect(statusLabel('running')).toBe('运行中')
    expect(statusLabel('needs_setup')).toBe('需要配置')
    expect(statusTone('running')).toBe('good')
    expect(statusTone('disabled')).toBeUndefined()
    expect(statusTone('incompatible')).toBe('bad')
    expect(pointLabel('resolver')).toBe('播放解析')
    expect(pointLabel('future-point')).toBe('future-point')
    expect(pluginIcon({ provides: ['resolver'] })).toBe('link')
    expect(pluginIcon({ provides: [] })).toBe('blocks')
  })

  it('提醒：需要配置、出错的原因、最近一次调用失败', () => {
    expect(pluginNotice(base)).toBeUndefined()
    expect(pluginNotice({ ...base, status: 'needs_setup', detail: { code: 'missing_config' } })).toEqual({
      tone: 'warn',
      text: '还有必填的设置没有填写。',
    })
    const failed = pluginNotice({
      ...base,
      status: 'error',
      detail: { code: 'load_failed', message: 'SyntaxError' },
    })
    expect(failed?.tone).toBe('bad')
    expect(failed?.text).toContain('SyntaxError')
    expect(pluginNotice({ ...base, status: 'error', detail: { code: 'brand_new' } })?.text).toBe(
      '插件无法运行。',
    )
    expect(pluginNotice({ ...base, lastError: 'timeout' })?.text).toContain('timeout')
  })

  it('网络权限、任务周期与任务现状', () => {
    const name = (key: string) => `<${key}>`
    expect(networkLabel({ kind: 'host', host: 'api.example.com' }, name)).toBe('api.example.com')
    expect(networkLabel({ kind: 'wildcard', host: '*.example.com' }, name)).toBe('*.example.com')
    expect(networkLabel({ kind: 'config', key: 'server' }, name)).toBe('「<server>」里填写的地址')
    expect(networkLabel({ kind: 'any' }, name)).toBe('任意外部网站')
    expect(pluginSchedule({ every: '6h' })).toBe('每 6 小时')
    expect(pluginSchedule({ every: '30m' })).toBe('每 30 分钟')
    expect(pluginSchedule({ daily: '03:30' })).toBe('每天 03:30')
    expect(pluginSchedule({ weekly: 'mon 04:00' })).toBe('每周一 04:00')
    const now = new Date(2026, 10, 27, 14, 30).getTime()
    const task = { id: 't', name: 'T', schedule: { every: '1h' }, running: false }
    expect(pluginTaskState({ ...task, running: true }, now)).toBe('正在执行')
    expect(pluginTaskState(task, now)).toBe('尚未执行')
    const done = pluginTaskState(
      {
        ...task,
        lastFinishedAt: now / 1000 - 120,
        lastStatus: 'ok',
        message: '3 updated',
        nextRunAt: now / 1000 + 3600,
      },
      now,
    )
    expect(done).toContain('已完成')
    expect(done).toContain('3 updated')
    expect(done).toContain('下次')
  })
})

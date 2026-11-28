import type { PluginInfo, PluginNetworkRule, PluginStatus, PluginTask, PluginText } from '@/api/types'
import type { IconName } from '@/components/base/icons'
import { lang, t, translate, type MessageKey } from '@/i18n'
import { futureLabel, pastLabel } from './text'

/** 插件清单里的文字按当前界面语言取：没有这种语言时退回英文。 */
export function pluginText(text: PluginText | undefined): string {
  if (!text) return ''
  if (typeof text === 'string') return text
  const id = lang.value
  return text[id] ?? text[id.split('-')[0] ?? ''] ?? text.en ?? Object.values(text)[0] ?? ''
}

const tones: Record<PluginStatus, 'good' | 'warn' | 'bad' | undefined> = {
  running: 'good',
  disabled: undefined,
  needs_setup: 'warn',
  error: 'bad',
  incompatible: 'bad',
}

export function statusTone(status: PluginStatus): 'good' | 'warn' | 'bad' | undefined {
  return tones[status]
}

export function statusLabel(status: PluginStatus): string {
  return t(`c.plug.status.${status}` as MessageKey)
}

const points: Record<string, IconName> = {
  analyzer: 'search',
  metadata: 'film',
  artwork: 'film',
  resolver: 'link',
  subtitles: 'cc',
  task: 'clock',
  player: 'play',
}

/** 卡片图标：插件自带图标时用它，否则按它提供的第一种功能取一个。 */
export function pluginIcon(plugin: Pick<PluginInfo, 'provides'>): IconName {
  for (const point of plugin.provides) {
    const icon = points[point]
    if (icon) return icon
  }
  return 'blocks'
}

/** 扩展点的名称；以后的版本新增的扩展点原样显示。 */
export function pointLabel(point: string): string {
  const key = `c.plug.point.${point}`
  const text = translate(key)
  return text === key ? point : text
}

/** 卡片与抽屉里的提醒：需要配置、不兼容、出错的原因。没有要提醒的返回空。 */
export function pluginNotice(plugin: PluginInfo): { tone: 'warn' | 'bad'; text: string } | undefined {
  const detail = plugin.detail
  if (detail) {
    const key = `c.plug.why.${detail.code}`
    const known = translate(key)
    const text = known === key ? t('c.plug.why.other') : known
    return {
      tone: plugin.status === 'needs_setup' ? 'warn' : 'bad',
      // 插件自己给出的原文附在后面，方便对照它的说明排查。
      text: detail.message && detail.code !== 'missing_config' ? `${text}　${detail.message}` : text,
    }
  }
  if (plugin.status === 'running' && plugin.lastError)
    return { tone: 'warn', text: t('c.plug.lastError', { message: plugin.lastError }) }
  return undefined
}

export function networkLabel(rule: PluginNetworkRule, fieldName: (key: string) => string): string {
  if (rule.kind === 'any') return t('c.plug.net.any')
  if (rule.kind === 'config') return t('c.plug.net.config', { name: fieldName(rule.key ?? '') })
  return rule.host ?? ''
}

const weekdays = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat']

export function pluginSchedule(schedule: PluginTask['schedule']): string {
  if (schedule.daily) return t('c.task.every.day', { time: schedule.daily })
  if (schedule.weekly) {
    const [day = '', time = ''] = schedule.weekly.split(' ')
    const weekday = Math.max(0, weekdays.indexOf(day))
    return t('c.task.every.week', { weekday: t(`c.weekday.${weekday}` as MessageKey), time })
  }
  const match = /^(\d+)([mhd])$/.exec(schedule.every ?? '')
  if (!match) return ''
  const n = Number(match[1])
  const unit = match[2] === 'm' ? 'minutes' : match[2] === 'h' ? 'hours' : 'days'
  return t(`c.plug.every.${unit}` as MessageKey, { n })
}

/** 任务的现状：正在执行、上一次的结果与下一次的时间。 */
export function pluginTaskState(task: PluginTask, nowMs: number): string {
  if (task.running) return t('c.task.running')
  const parts: string[] = []
  if (task.lastFinishedAt && task.lastStatus) {
    const line = t(`c.task.last.${task.lastStatus}` as MessageKey, {
      time: pastLabel(task.lastFinishedAt, nowMs),
    })
    parts.push(task.message ? `${line}　${task.message}` : line)
  } else parts.push(t('c.task.never'))
  if (task.nextRunAt) parts.push(t('c.task.next', { time: futureLabel(task.nextRunAt, nowMs) }))
  return parts.join('　')
}

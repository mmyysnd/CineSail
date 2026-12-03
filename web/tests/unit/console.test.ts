import { beforeAll, describe, expect, it } from 'vitest'
import type { ActivityEntry, PlaybackPolicy, TaskState } from '@/api/types'
import { ensureNamespace, setLang } from '@/i18n'
import {
  activityIcon,
  activityText,
  futureLabel,
  newAdminPolicy,
  newUserPolicy,
  pastLabel,
  policyChips,
  policyForRole,
  scanPercent,
  scanText,
  scheduleLabel,
  sizeLabel,
  taskPlan,
  taskResult,
  taskTone,
  togglePolicy,
  tookLabel,
  uptimeLabel,
} from '@/views/console/text'

// 2026-11-27 14:30（本地时间）。
const now = new Date(2026, 10, 27, 14, 30).getTime()
const at = (...parts: [number, number, number, number, number]) => new Date(...parts).getTime() / 1000

beforeAll(async () => {
  await setLang('zh-CN', false)
  await ensureNamespace('console')
  await ensureNamespace('player')
})

describe('console time labels', () => {
  it('writes past moments the way the overview shows them', () => {
    expect(pastLabel(now / 1000 - 20, now)).toBe('刚刚')
    expect(pastLabel(now / 1000 - 12 * 60, now)).toBe('12 分钟前')
    expect(pastLabel(at(2026, 10, 27, 9, 0), now)).toBe('5 小时前')
    expect(pastLabel(at(2026, 10, 26, 21, 14), now)).toBe('昨天 21:14')
    expect(pastLabel(at(2026, 10, 20, 4, 0), now)).toBe('11月20日 04:00')
  })
  it('writes upcoming moments with only as much date as needed', () => {
    expect(futureLabel(at(2026, 10, 27, 15, 0), now)).toBe('15:00')
    expect(futureLabel(at(2026, 10, 28, 4, 0), now)).toBe('明天 04:00')
    expect(futureLabel(at(2026, 11, 1, 5, 0), now)).toBe('12月1日 05:00')
  })
  it('describes uptime, sizes and scan durations', () => {
    expect(uptimeLabel(now / 1000 - 30, now)).toBe('不到 1 分钟')
    expect(uptimeLabel(now / 1000 - 45 * 60, now)).toBe('45 分钟')
    expect(uptimeLabel(now / 1000 - (18 * 24 + 6) * 3600, now)).toBe('18 天 6 小时')
    expect(sizeLabel(300 * 1024)).toBe('300 KB')
    expect(sizeLabel(20 * 1024 ** 3)).toBe('20.0 GB')
    expect(tookLabel(400)).toBe('1 秒')
    expect(tookLabel(125_000)).toBe('2 分 5 秒')
  })
})

describe('maintenance task lines', () => {
  const task: TaskState = {
    name: 'db_backup',
    schedule: { every: 'day', time: '04:00' },
    enabled: true,
    running: false,
    deferred: false,
    keep: 7,
    nextRunAt: at(2026, 10, 28, 4, 0),
  }
  it('describes each kind of schedule', () => {
    expect(scheduleLabel({ every: 'hour' })).toBe('每小时')
    expect(scheduleLabel({ every: 'week', weekday: 0, time: '03:30' })).toBe('每周日 03:30')
    expect(scheduleLabel({ every: 'month', day: 1, time: '05:00' })).toBe('每月 1 日 05:00')
  })
  it('shows the plan, and why a task is not going to run', () => {
    expect(taskPlan(task, now)).toBe('每天 04:00　保留 7 份　下次 明天 04:00')
    expect(taskPlan({ ...task, enabled: false }, now)).toBe('每天 04:00　保留 7 份　自动执行已关闭')
    expect(taskPlan({ ...task, keep: undefined, deferred: true }, now)).toBe(
      '每天 04:00　已推迟：有人正在观看',
    )
  })
  it('shows the last result with what it did', () => {
    expect(taskResult(task, now)).toBe('尚未执行')
    expect(taskTone(task)).toBe('')
    const done: TaskState = {
      ...task,
      lastFinishedAt: at(2026, 10, 27, 4, 0),
      lastStatus: 'ok',
      lastDetail: { file: 'cinesail-auto-20261127.db', sizeBytes: 4.2 * 1024 ** 2, removed: 1 },
    }
    expect(taskResult(done, now)).toBe('上次 10 小时前　已完成　备份文件 4 MB')
    expect(taskTone(done)).toBe('good')
    const skipped: TaskState = { ...done, lastStatus: 'skipped', lastDetail: { reason: 'disk_low' } }
    expect(taskResult(skipped, now)).toBe('上次 10 小时前　已跳过　磁盘空间不足')
    expect(taskTone(skipped)).toBe('warn')
    expect(taskResult({ ...done, running: true }, now)).toBe('正在执行')
    expect(taskTone({ ...done, lastStatus: 'failed' })).toBe('bad')
    const checked: TaskState = {
      ...done,
      name: 'media_check',
      keep: undefined,
      lastDetail: { items: 2, files: 3, artifacts: 0, folders: 1 },
    }
    expect(taskResult(checked, now)).toBe('上次 10 小时前　已完成　清理 5 项　1 个文件夹不可用')
    expect(taskResult({ ...done, name: 'session_cleanup', lastDetail: { searchHits: 3 } }, now)).toContain(
      '清理 3 项',
    )
  })
})

describe('scan progress', () => {
  it('reports the phase and a percentage only when the total is known', () => {
    expect(scanText({ state: 'idle' }, now)).toBe('尚未扫描')
    expect(scanPercent({ state: 'idle' })).toBeUndefined()
    expect(scanText({ scanState: 'queued' }, now)).toBe('等待扫描')
    expect(scanPercent({ scanState: 'queued' })).toBeNull()
    const finding = {
      state: 'scanning' as const,
      progress: { phase: 'traverse' as const, completed: 0, total: 0 },
    }
    expect(scanText(finding, now)).toBe('正在查找文件')
    expect(scanPercent(finding)).toBeNull()
    const probing = {
      state: 'scanning' as const,
      progress: { phase: 'probe' as const, completed: 3, total: 12 },
    }
    expect(scanText(probing, now)).toBe('正在读取媒体信息　3 / 12')
    expect(scanPercent(probing)).toBe(25)
    expect(scanText({ state: 'idle', lastScanAt: now / 1000 - 300 }, now)).toBe('5 分钟前')
  })
})

describe('activity entries', () => {
  const entry = (type: string, params: Record<string, unknown> = {}): ActivityEntry => ({
    id: 1,
    at: 0,
    level: 'info',
    type,
    params,
  })
  it('names the library, or says it is gone', () => {
    const done = entry('scan.done', { libraryId: 1, libraryName: '电影', added: 2, updated: 0, removed: 1 })
    expect(activityText(done)).toBe('「电影」扫描完成：新增 2，更新 0，移除 1')
    expect(activityIcon(done)).toBe('plus')
    const gone = entry('scan.done', { libraryId: 9, added: 0, updated: 0, removed: 0 })
    expect(activityText(gone)).toBe('「已移除的分类」扫描完成：新增 0，更新 0，移除 0')
    expect(activityIcon(gone)).toBe('refresh')
    expect(activityText(entry('item.added', { count: 1, title: '远帆', libraryName: '电影' }))).toBe(
      '《远帆》已加入「电影」',
    )
    expect(activityText(entry('item.added', { count: 42, libraryName: '电影' }))).toBe(
      '「电影」新增 42 个条目',
    )
    expect(activityText(entry('playback.failed', { title: '远帆', reason: 'transcode_failed' }))).toBe(
      '《远帆》播放失败：视频处理失败。',
    )
    expect(
      scanText({ state: 'scanning', progress: { phase: 'disk_low', completed: 0, total: 0 } }, now),
    ).toBe('已暂停，等待数据盘腾出空间')
  })
  it('covers account, maintenance and system events, and tolerates unknown ones', () => {
    expect(activityText(entry('auth.login', { username: 'admin', ip: '10.0.0.2' }))).toBe(
      'admin 登录　来自 10.0.0.2',
    )
    expect(activityText(entry('library.deleted', { name: '纪录片' }))).toBe('移除分类「纪录片」')
    expect(activityText(entry('task.failed', { task: 'db_backup' }))).toBe('自动维护「数据库备份」执行失败')
    expect(activityText(entry('system.started', { version: '0.1.0' }))).toBe('CineSail 0.1.0 已启动')
    expect(activityText(entry('playback.hardware_fallback'))).toBe('硬件加速不可用，已改用软件编码')
    expect(activityText(entry('setup.done'))).toBe('站点初始化已完成')
    expect(activityText(entry('plugin.something', { a: 1 }))).toBe('系统记录了一条活动')
    expect(activityIcon(entry('plugin.something'))).toBe('info')
  })
  it('用户、访客与设置的操作', () => {
    expect(activityText(entry('user.deleted', { username: 'lin' }))).toBe('删除用户 lin')
    expect(activityText(entry('user.password_reset', { username: 'lin' }))).toBe('重置了 lin 的密码')
    expect(activityIcon(entry('user.password_reset'))).toBe('key')
    expect(activityText(entry('guest.changed', { enabled: true }))).toBe('访客观看已开启')
    expect(activityText(entry('guest.changed', { enabled: false }))).toBe('访客观看已关闭')
    expect(activityText(entry('settings.changed', { sections: ['access', 'site'] }))).toBe(
      '设置已更新：访问、站点',
    )
    expect(activityText(entry('settings.changed', { sections: ['transcode'] }))).toBe('设置已更新：转码')
    expect(activityText(entry('settings.changed', { sections: ['guest'] }))).toBe('设置已更新：访客播放设置')
    // 以后的版本多出来的模块名认不出时，只说"设置已更新"。
    expect(activityText(entry('settings.changed', { sections: ['future'] }))).toBe('设置已更新')
  })
})

describe('播放设置的开关联动', () => {
  const all: PlaybackPolicy = {
    remux: true,
    audioTranscode: true,
    videoTranscode: true,
    proxy: true,
    maxBitrateKbps: 8000,
    maxStreams: 2,
    libraries: 'all',
  }
  const none: PlaybackPolicy = {
    ...all,
    remux: false,
    audioTranscode: false,
    videoTranscode: false,
    maxBitrateKbps: 0,
  }

  it('打开视频转码会连带打开它依赖的两项', () => {
    expect(togglePolicy(none, 'videoTranscode', true)).toMatchObject({
      remux: true,
      audioTranscode: true,
      videoTranscode: true,
    })
    expect(togglePolicy(none, 'audioTranscode', true)).toMatchObject({
      remux: true,
      audioTranscode: true,
      videoTranscode: false,
    })
  })
  it('关掉被依赖的一项会连带关掉依赖它的，码率上限回到不限制', () => {
    expect(togglePolicy(all, 'remux', false)).toMatchObject({
      remux: false,
      audioTranscode: false,
      videoTranscode: false,
      maxBitrateKbps: 0,
    })
    expect(togglePolicy(all, 'audioTranscode', false)).toMatchObject({
      remux: true,
      audioTranscode: false,
      videoTranscode: false,
      maxBitrateKbps: 0,
    })
    expect(togglePolicy(all, 'videoTranscode', false)).toMatchObject({
      audioTranscode: true,
      maxBitrateKbps: 0,
    })
  })
  it('代理转发与其余三项互不影响，别的设置保持原样', () => {
    expect(togglePolicy(all, 'proxy', false)).toEqual({ ...all, proxy: false })
    expect(policyChips(none).map((chip) => chip.on)).toEqual([false, false, false, true])
  })
  it('新建用户默认只允许重新封装和音频转码', () => {
    // 默认配置即安全：视频转码与代理转发要管理员自己打开。
    expect(policyChips(newUserPolicy).map((chip) => chip.on)).toEqual([true, true, false, false])
    expect(newUserPolicy).toMatchObject({ maxBitrateKbps: 0, maxStreams: 0, libraries: 'all' })
  })
  it('管理员默认四项全开；换角色时还没调过的设置跟着换成新角色的默认值', () => {
    expect(policyChips(newAdminPolicy).map((chip) => chip.on)).toEqual([true, true, true, true])
    expect(newAdminPolicy).toMatchObject({ maxBitrateKbps: 0, maxStreams: 0, libraries: 'all' })
    // 可见分类不跟着角色变：改回普通用户时还要用。
    expect(policyForRole({ ...newUserPolicy, libraries: [2] }, 'user', 'admin')).toEqual({
      ...newAdminPolicy,
      libraries: [2],
    })
    expect(policyForRole({ ...newAdminPolicy }, 'admin', 'user')).toEqual({ ...newUserPolicy })
  })
  it('已经单独调过的播放设置，换角色时保持原样', () => {
    const tuned: PlaybackPolicy = { ...newUserPolicy, maxStreams: 2 }
    expect(policyForRole(tuned, 'user', 'admin')).toBe(tuned)
    const capped: PlaybackPolicy = { ...newAdminPolicy, proxy: false }
    expect(policyForRole(capped, 'admin', 'user')).toBe(capped)
  })
})

import { computed, reactive, ref, type Ref } from 'vue'
import { onBeforeRouteLeave, useRouter, type RouteLocationNormalized } from 'vue-router'
import { ApiError, errorText } from '@/api/client'
import { saveSettings } from '@/api/console'
import type { SettingsInfo, SettingsState, SettingValues } from '@/api/types'
import { toast } from '@/components/base/toast'
import { t, type MessageKey } from '@/i18n'
import { validNumber, type NumberRange, type NumberRule } from '@/utils/number'

export type SettingKey = keyof SettingValues

export function cloneSettings(values: SettingValues): SettingValues {
  return JSON.parse(JSON.stringify(values)) as SettingValues
}

/**
 * 数值设置能存什么，与服务端的校验一致（internal/settings/settings.go）。
 * special 是"自动""永久"这类特殊值：界面上是下拉里的一项预设，不在自定义能填的范围里。
 */
export const numberRules = {
  'access.session_days': { min: 1, max: 365, special: 0 },
  'transcode.max_video': { min: 1, max: 128, special: 0 },
  'transcode.cache_limit_gb': { min: 1, max: 1_048_576 },
  'network.proxy_concurrency': { min: 1, max: 1024 },
  'backup.keep': { min: 1, max: 365 },
  'history.retention_days': { min: 1, max: 3650, special: 0 },
} as const satisfies Partial<Record<SettingKey, NumberRule>>

/** 一项数值设置在输入框里能填的范围。 */
export function numberRange(key: keyof typeof numberRules): NumberRange {
  const { min, max } = numberRules[key]
  return { min, max }
}

function numberRule(key: SettingKey): NumberRule | undefined {
  return (numberRules as Partial<Record<SettingKey, NumberRule>>)[key]
}

/** 数值设置没填或超出范围时写在它下面的提示；不是数值设置时是空字符串。 */
function rangeMessage(key: SettingKey): string {
  const rule = numberRule(key)
  return rule ? t('c.num.err.int', { min: rule.min, max: rule.max }) : ''
}

export interface SettingsFormOptions<S extends string> {
  sections: Record<S, readonly SettingKey[]>
  current?: (key: SettingKey, draft: SettingValues) => unknown
  validate?: (section: S, draft: SettingValues, fieldErrors: Partial<Record<SettingKey, string>>) => void
  prepare?: (section: S, draft: SettingValues) => void
  onRevert?: (section: S, saved: SettingValues) => void
  onSaved?: (section: S, state: SettingsState) => void
  errorKey?: (key: SettingKey) => MessageKey
}

/** 后台设置页面共用的草稿、脏检查、撤销、保存与离开确认。 */
export function useSettingsForm<S extends string>(options: SettingsFormOptions<S>) {
  const router = useRouter()

  const saved = ref<SettingValues>()
  const draft = ref<SettingValues>()
  const info = ref<SettingsInfo>()
  const saving = ref<S>() as Ref<S | undefined>
  const fieldErrors = reactive<Partial<Record<SettingKey, string>>>({})

  function applyState(state: SettingsState) {
    saved.value = state.values
    draft.value = cloneSettings(state.values)
    info.value = state.info
  }

  function current(key: SettingKey): unknown {
    const values = draft.value
    if (!values) return undefined
    return options.current ? options.current(key, values) : values[key]
  }

  function isDirty(section: S): boolean {
    const base = saved.value
    if (!base) return false
    return options.sections[section].some((key) => JSON.stringify(current(key)) !== JSON.stringify(base[key]))
  }

  const anyDirty = computed(() => (Object.keys(options.sections) as S[]).some(isDirty))

  function clearErrors(section: S) {
    for (const key of options.sections[section]) delete fieldErrors[key]
  }

  function revert(section: S) {
    const base = saved.value
    const target = draft.value
    if (!base || !target) return
    const copy = cloneSettings(base)
    for (const key of options.sections[section]) Object.assign(target, { [key]: copy[key] })
    options.onRevert?.(section, base)
    clearErrors(section)
  }

  async function save(section: S) {
    const values = draft.value
    if (!values || saving.value) return
    clearErrors(section)
    // 数值项没填或超出范围：就地提示，不提交。
    for (const key of options.sections[section]) {
      const rule = numberRule(key)
      const value = values[key]
      if (rule && !(typeof value === 'number' && validNumber(value, rule)))
        fieldErrors[key] = rangeMessage(key)
    }
    options.validate?.(section, values, fieldErrors)
    if (options.sections[section].some((key) => fieldErrors[key])) return
    options.prepare?.(section, values)
    const patch: Partial<SettingValues> = {}
    for (const key of options.sections[section]) Object.assign(patch, { [key]: current(key) })
    saving.value = section
    try {
      const state = await saveSettings(patch)
      // 只换掉这个模块的内容：别的模块里还没保存的改动留着。
      const copy = cloneSettings(state.values)
      for (const key of options.sections[section]) Object.assign(values, { [key]: copy[key] })
      saved.value = state.values
      info.value = state.info
      toast(t('c.set.saved'))
      options.onSaved?.(section, state)
    } catch (reason) {
      if (reason instanceof ApiError && reason.code === 'validation' && Object.keys(reason.fields).length) {
        for (const key of options.sections[section])
          if (reason.fields[key])
            fieldErrors[key] = rangeMessage(key) || t(options.errorKey?.(key) ?? 'c.set.err.value')
      } else toast(errorText(reason), 'warn')
    } finally {
      saving.value = undefined
    }
  }

  // 还有没保存的改动就离开这一页：先问一句。
  const leaveOpen = ref(false)
  let leavingTo: RouteLocationNormalized | undefined
  let leaveConfirmed = false

  onBeforeRouteLeave((to) => {
    if (leaveConfirmed || !anyDirty.value) return true
    leavingTo = to
    leaveOpen.value = true
    return false
  })

  function leave() {
    leaveOpen.value = false
    leaveConfirmed = true
    if (leavingTo) void router.push(leavingTo.fullPath)
  }

  return {
    saved,
    draft,
    info,
    saving,
    fieldErrors,
    applyState,
    isDirty,
    revert,
    save,
    leaveOpen,
    leave,
  }
}

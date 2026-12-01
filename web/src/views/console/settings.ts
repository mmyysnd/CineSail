import { computed, reactive, ref, type Ref } from 'vue'
import { onBeforeRouteLeave, useRouter, type RouteLocationNormalized } from 'vue-router'
import { ApiError, errorText } from '@/api/client'
import { saveSettings } from '@/api/console'
import type { SettingsInfo, SettingsState, SettingValues } from '@/api/types'
import { toast } from '@/components/base/toast'
import { t, type MessageKey } from '@/i18n'

export type SettingKey = keyof SettingValues

export function cloneSettings(values: SettingValues): SettingValues {
  return JSON.parse(JSON.stringify(values)) as SettingValues
}

function asText(value: number): string {
  return String(value)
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
          if (reason.fields[key]) fieldErrors[key] = t(options.errorKey?.(key) ?? 'c.set.err.value')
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

  /** 数字设置的下拉选项。已经存着的值不在常用选项里时也列出来，不悄悄改掉它。 */
  function numberOptions(key: SettingKey, values: number[], label: (n: number) => string) {
    const stored = Number(saved.value?.[key] ?? values[0])
    const all = values.includes(stored) ? values : [...values, stored].sort((a, b) => a - b)
    return all.map((value) => ({ value: asText(value), label: label(value) }))
  }

  function numberModel(key: SettingKey) {
    return computed({
      get: () => asText(Number(draft.value?.[key] ?? 0)),
      set: (value: string) => {
        if (draft.value) Object.assign(draft.value, { [key]: Number(value) })
      },
    })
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
    numberOptions,
    numberModel,
  }
}

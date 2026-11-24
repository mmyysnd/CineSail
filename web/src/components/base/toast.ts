import { reactive } from 'vue'
import type { IconName } from './icons'

/** 轻提示的当前内容。由 ToastHost 渲染；全站同一时间只有一条。 */
export const toastState = reactive<{ text: string; icon: IconName; show: boolean }>({
  text: '',
  icon: 'check',
  show: false,
})

const STAY_MS = 2200
let timer: ReturnType<typeof setTimeout> | undefined

/** 在屏幕底部弹出一条轻提示，2.2 秒后自动消失。新的提示直接替换旧的。 */
export function toast(text: string, icon: IconName = 'check'): void {
  toastState.text = text
  toastState.icon = icon
  toastState.show = true
  clearTimeout(timer)
  timer = setTimeout(() => {
    toastState.show = false
  }, STAY_MS)
}

import { computed, nextTick, ref } from 'vue'
import type { IconName } from '@/components/base/icons'
import type { MessageKey } from '@/i18n'
import { readPref, writePref } from '@/utils/storage'

/**
 * 主题注册表。新增主题：在 styles/tokens.css 增加一个 [data-theme="xxx"] 变量块，在这里登记，
 * 并把它的 id 加进 index.html 首屏脚本认识的名单。
 */
export const themes = [
  { id: 'dark', label: 'theme.dark', icon: 'moon' },
  { id: 'light', label: 'theme.light', icon: 'sun' },
] as const satisfies readonly { id: string; label: MessageKey; icon: IconName }[]

export type ThemeId = (typeof themes)[number]['id']
/** 可以选择的值：某个主题，或"跟随系统"。 */
export type ThemeChoice = ThemeId | 'auto'

const STORE_KEY = 'cs_theme'

/** 把任意来源的值（本地存储、服务端）规整成合法的选择；不认识的返回 null。 */
export function normalizeChoice(raw: string | null | undefined): ThemeChoice | null {
  if (raw === 'auto') return 'auto'
  return themes.find((x) => x.id === raw)?.id ?? null
}

/** 由选择和系统偏好得出实际生效的主题。 */
export function resolveTheme(choice: ThemeChoice, systemPrefersLight: boolean): ThemeId {
  if (choice === 'auto') return systemPrefersLight ? 'light' : 'dark'
  return choice
}

const media = typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: light)') : null
const systemLight = ref(media?.matches ?? false)
const ownChoice = ref<ThemeChoice | null>(normalizeChoice(readPref(STORE_KEY)))
const siteChoice = ref<ThemeChoice>('dark')

/** 当前的选择：访问者自己的选择优先，否则是站点默认值。 */
export const themeChoice = computed<ThemeChoice>(() => ownChoice.value ?? siteChoice.value)
/** 实际生效的主题。 */
export const theme = computed<ThemeId>(() => resolveTheme(themeChoice.value, systemLight.value))

function apply(): void {
  if (typeof document === 'undefined') return
  const root = document.documentElement
  root.dataset.theme = theme.value
  // 浏览器地址栏的颜色跟着页面背景走；颜色只从样式表里读，不在这里写死。
  const bg = getComputedStyle(root).getPropertyValue('--bg').trim()
  if (bg) document.querySelector('meta[name="theme-color"]')?.setAttribute('content', bg)
}

function reducedMotion(): boolean {
  return typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches
}

/**
 * 切换主题并记住选择。传入点击事件且浏览器支持时，从点击位置以圆形展开过渡；
 * 用键盘触发时从按钮中心展开。
 */
export function setTheme(choice: ThemeChoice, event?: MouseEvent): void {
  const commit = () => {
    ownChoice.value = choice
    writePref(STORE_KEY, choice)
    apply()
  }
  const changes = resolveTheme(choice, systemLight.value) !== theme.value
  if (
    typeof document === 'undefined' ||
    !changes ||
    !event ||
    !('startViewTransition' in document) ||
    reducedMotion()
  ) {
    commit()
    return
  }
  let x = event.clientX
  let y = event.clientY
  if (event.detail === 0 && event.currentTarget instanceof Element) {
    const box = event.currentTarget.getBoundingClientRect()
    x = box.left + box.width / 2
    y = box.top + box.height / 2
  }
  const root = document.documentElement
  root.style.setProperty('--vx', `${x}px`)
  root.style.setProperty('--vy', `${y}px`)
  // 在过渡的回调里才改状态：旧画面定格时界面还是原样，新画面里图标和选中项已随主题更新。
  document.startViewTransition(async () => {
    commit()
    await nextTick()
  })
}

/** 站点默认主题（来自服务端）。访问者没有自己的选择时才生效；校正不做动画。 */
export function applySiteTheme(raw: string): void {
  siteChoice.value = normalizeChoice(raw) ?? 'dark'
  apply()
}

/** 启动时调用一次：与首屏脚本设好的主题对齐，并开始跟随系统偏好的变化。 */
export function initTheme(): void {
  apply()
  media?.addEventListener('change', (e) => {
    systemLight.value = e.matches
    apply()
  })
}

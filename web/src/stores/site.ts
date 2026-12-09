import { defineStore } from 'pinia'
import { reactive, ref } from 'vue'
import type { Bootstrap, LibraryRef } from '@/api/types'
import { request } from '@/api/client'
import { applySiteLanguage } from '@/i18n'
import { applySiteTheme } from '@/theme'
import { useAuthStore } from './auth'

/** 站点信息与当前访问者可见的内容。由服务端的启动数据填充。 */
export const useSiteStore = defineStore('site', () => {
  /** 可见的媒体分类，按展示顺序。 */
  const libraries = ref<LibraryRef[]>([])
  const ready = ref(false)
  const error = ref<unknown>(null)
  const setupDone = ref(false)
  const name = ref('CineSail')
  const access = reactive({ guest: false, registration: false })
  const canBrowse = ref(false)
  /** 要在播放器里加载的浏览器端插件，按后台排好的顺序。 */
  const plugins = ref<Bootstrap['plugins']>([])
  let pending: Promise<boolean> | undefined

  async function load(force = false): Promise<boolean> {
    if (pending) return pending
    if (ready.value && !force) return true
    error.value = null
    pending = (async () => {
      try {
        const data = await request<Bootstrap>('/api/bootstrap')
        await applySiteLanguage(data.site.language)
        setupDone.value = data.setupDone
        name.value = data.site.name
        access.guest = data.access.guest
        access.registration = data.access.registration
        canBrowse.value = data.canBrowse
        libraries.value = data.libraries
        plugins.value = data.plugins ?? []
        useAuthStore().user = data.user
        applySiteTheme(data.site.theme)
        if (typeof document !== 'undefined') document.title = data.site.name
        ready.value = true
        return true
      } catch (reason) {
        error.value = reason
        return false
      } finally {
        pending = undefined
      }
    })()
    return pending
  }

  return {
    libraries,
    ready,
    error,
    setupDone,
    name,
    access,
    canBrowse,
    plugins,
    load,
  }
})

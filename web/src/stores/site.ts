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
  /**
   * 哪些入口已经可用。外壳据此决定显示什么：对应的页面还没有接通时，入口不出现，
   * 界面上不留点了没反应的东西。
   */
  const features = reactive({ search: true, account: true, library: true, personal: true })
  const ready = ref(false)
  const loading = ref(false)
  const error = ref<unknown>(null)
  const setupDone = ref(false)
  const name = ref('CineSail')
  const access = reactive({ guest: false, registration: false })
  const canBrowse = ref(false)
  /** 要在播放器里加载的浏览器端插件，按后台排好的顺序。 */
  const plugins = ref<Bootstrap['plugins']>([])
  let pending: Promise<boolean> | undefined

  function apply(data: Bootstrap) {
    setupDone.value = data.setupDone
    name.value = data.site.name
    access.guest = data.access.guest
    access.registration = data.access.registration
    canBrowse.value = data.canBrowse
    libraries.value = data.libraries
    plugins.value = data.plugins ?? []
    useAuthStore().user = data.user
    applySiteTheme(data.site.theme)
    void applySiteLanguage(data.site.language)
    if (typeof document !== 'undefined') document.title = data.site.name
    ready.value = true
  }

  async function load(force = false): Promise<boolean> {
    if (pending) return pending
    if (ready.value && !force) return true
    loading.value = true
    error.value = null
    pending = (async () => {
      try {
        const data = await request<Bootstrap>('/api/bootstrap')
        await applySiteLanguage(data.site.language)
        apply(data)
        return true
      } catch (reason) {
        error.value = reason
        return false
      } finally {
        loading.value = false
        pending = undefined
      }
    })()
    return pending
  }

  return {
    libraries,
    features,
    ready,
    loading,
    error,
    setupDone,
    name,
    access,
    canBrowse,
    plugins,
    apply,
    load,
  }
})

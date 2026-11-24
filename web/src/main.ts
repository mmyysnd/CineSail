import { createPinia } from 'pinia'
import { createApp } from 'vue'
import App from './App.vue'
import { initI18n } from './i18n'
import { createAppRouter } from './router'
import { initTheme } from './theme'
import { onApiError } from './api/client'
import { useAuthStore } from './stores/auth'
import { useSiteStore } from './stores/site'
import { toast } from './components/base/toast'
import { t } from './i18n'
import './styles/tokens.css'
import './styles/base.css'
import './styles/components.css'
import './styles/auth.css'

async function boot() {
  initTheme()
  const pinia = createPinia()
  const app = createApp(App).use(pinia)
  // 语言包到位后再显示界面，避免先闪一下文案的键名。
  await initI18n()
  // 在路由第一次读取站点状态之前装好开发模拟层。
  if (import.meta.env.DEV) {
    const dev = await import('./dev')
    dev.setupDev()
  }
  const router = createAppRouter()
  app.use(router)
  onApiError((error) => {
    if (error.detail.reason === 'must_change_password') {
      if (useAuthStore().user) useAuthStore().user!.mustChangePassword = true
      void router.replace('/me/password')
    } else {
      useAuthStore().user = null
      const site = useSiteStore()
      site.canBrowse = site.access.guest
      site.libraries = []
      toast(t(error.code === 'account_disabled' ? 'errors.account_disabled' : 'errors.unauthorized'), 'warn')
      void router.replace({ path: '/login', query: { next: router.currentRoute.value.fullPath } })
    }
  })
  app.mount('#app')
}

void boot()

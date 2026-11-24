import { createPinia } from 'pinia'
import { createApp } from 'vue'
import App from './App.vue'
import { initI18n } from './i18n'
import { createAppRouter } from './router'
import { initTheme } from './theme'
import './styles/tokens.css'
import './styles/base.css'
import './styles/components.css'

async function boot() {
  initTheme()
  const app = createApp(App).use(createPinia()).use(createAppRouter())
  // 语言包到位后再显示界面，避免先闪一下文案的键名。
  await initI18n()
  // 开发工具（组件陈列页的文案、模拟数据）只在开发时加载，不进入正式构建。
  if (import.meta.env.DEV) {
    const dev = await import('./dev')
    dev.setupDev()
  }
  app.mount('#app')
}

void boot()

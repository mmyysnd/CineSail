// 开发工具的入口：只在开发时由 main.ts 动态加载，不进入正式构建。
import { addMessages } from '@/i18n'
import { installMock, mockRequested } from './mock'
import { installMockApi } from './mockApi'

// 陈列页自己的文案，不放进正式语言包。
const packs = import.meta.glob<{ default: Record<string, string> }>('./locales/*/*.ts', { eager: true })

let mockOn = false

/** 模拟数据是否打开。 */
export function isMockOn(): boolean {
  return mockOn
}

export function setupDev(): void {
  for (const [path, mod] of Object.entries(packs)) {
    const id = path.split('/')[2]
    if (id) addMessages(id, mod.default)
  }
  mockOn = mockRequested()
  if (mockOn) {
    installMock()
    installMockApi()
  }
}

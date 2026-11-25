import { defineStore } from 'pinia'
import { ref } from 'vue'

/** 外壳的界面状态。 */
export const useShellStore = defineStore('shell', () => {
  /** 当前页面顶部是否是一张大图：是的话导航栏在滚动前保持透明、用浅色文字。 */
  const overImage = ref(false)
  /** 手机端的全屏菜单是否展开。 */
  const menuOpen = ref(false)
  /** 手机端的全屏搜索层是否打开。 */
  const searchOpen = ref(false)
  /**
   * 当前页面属于哪个分类（详情页用）：导航里把这个分类标成选中。
   * 分类页自己的地址就能对上，不需要设置。
   */
  const activeLibrary = ref<number | null>(null)

  return { overImage, menuOpen, searchOpen, activeLibrary }
})

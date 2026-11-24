import { defineStore } from 'pinia'
import { ref } from 'vue'

/** 外壳的界面状态。 */
export const useShellStore = defineStore('shell', () => {
  /** 当前页面顶部是否是一张大图：是的话导航栏在滚动前保持透明、用浅色文字。 */
  const overImage = ref(false)
  /** 手机端的全屏菜单是否展开。 */
  const menuOpen = ref(false)

  return { overImage, menuOpen }
})

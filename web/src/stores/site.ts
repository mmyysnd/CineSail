import { defineStore } from 'pinia'
import { reactive, ref } from 'vue'
import type { HomeRow, LibraryRef } from '@/api/types'

/** 站点信息与当前访问者可见的内容。由服务端的启动数据填充。 */
export const useSiteStore = defineStore('site', () => {
  /** 可见的媒体分类，按展示顺序。 */
  const libraries = ref<LibraryRef[]>([])
  /**
   * 哪些入口已经可用。外壳据此决定显示什么：对应的页面还没有接通时，入口不出现，
   * 界面上不留点了没反应的东西。
   */
  const features = reactive({ search: false, account: false })
  /** 首页的各行内容；空数组表示片库里还没有可展示的内容。 */
  const homeRows = ref<HomeRow[]>([])

  return { libraries, features, homeRows }
})

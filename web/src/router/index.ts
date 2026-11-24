import {
  createRouter,
  createWebHistory,
  type Router,
  type RouterHistory,
  type RouteRecordRaw,
} from 'vue-router'

// 只在开发时存在的页面。正式构建里这个条件恒为假，整段连同页面代码都会被去掉。
const devRoutes: RouteRecordRaw[] = import.meta.env.DEV
  ? [{ path: '/dev/gallery', name: 'dev-gallery', component: () => import('@/dev/Gallery.vue') }]
  : []

export const routes: RouteRecordRaw[] = [
  { path: '/', name: 'home', component: () => import('@/views/front/Home.vue') },
  ...devRoutes,
  { path: '/:pathMatch(.*)*', name: 'not-found', component: () => import('@/views/front/NotFound.vue') },
]

/** history 可替换，便于在没有浏览器的环境里测试。 */
export function createAppRouter(history: RouterHistory = createWebHistory()): Router {
  return createRouter({
    history,
    routes,
    // 后退、前进时回到原来的位置；同一页内只变参数时不动；去往新页面时直接回到顶部，不做滚动动画。
    scrollBehavior(to, from, saved) {
      if (saved) return saved
      if (to.path === from.path) return false
      return { top: 0, behavior: 'instant' }
    },
  })
}

import {
  createRouter,
  createWebHistory,
  type Router,
  type RouterHistory,
  type RouteRecordRaw,
} from 'vue-router'

export const routes: RouteRecordRaw[] = [
  { path: '/', name: 'home', component: () => import('@/views/front/Home.vue') },
  // 其余地址暂时都回到首页；正式的"找不到页面"在界面外壳阶段加入。
  { path: '/:pathMatch(.*)*', redirect: { name: 'home' } },
]

/** history 可替换，便于在没有浏览器的环境里测试。 */
export function createAppRouter(history: RouterHistory = createWebHistory()): Router {
  return createRouter({ history, routes })
}

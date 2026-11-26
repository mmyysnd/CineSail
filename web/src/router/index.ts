import {
  createRouter,
  createWebHistory,
  type Router,
  type RouterHistory,
  type RouteRecordRaw,
} from 'vue-router'
import { ensureNamespace } from '@/i18n'
import { useSiteStore } from '@/stores/site'
import { useAuthStore } from '@/stores/auth'
import { safeNext } from '@/utils/account'
import type { Bootstrap } from '@/api/types'

// 只在开发时存在的页面。正式构建里这个条件恒为假，整段连同页面代码都会被去掉。
const devRoutes: RouteRecordRaw[] = import.meta.env.DEV
  ? [{ path: '/dev/gallery', name: 'dev-gallery', component: () => import('@/dev/Gallery.vue') }]
  : []

export const routes: RouteRecordRaw[] = [
  { path: '/', name: 'home', component: () => import('@/views/front/Home.vue') },
  { path: '/lib/:id', name: 'library', component: () => import('@/views/front/Library.vue') },
  { path: '/item/:id', name: 'item', component: () => import('@/views/front/Detail.vue') },
  { path: '/search', name: 'search', component: () => import('@/views/front/Search.vue') },
  {
    path: '/me/favorites',
    name: 'favorites',
    component: () => import('@/views/front/Me.vue'),
    props: { tab: 'favorites' },
  },
  {
    path: '/me/history',
    name: 'history',
    component: () => import('@/views/front/Me.vue'),
    props: { tab: 'history' },
  },
  // 播放页全屏、没有外壳；播放器的代码与文案到这里才加载，不进首屏。
  {
    path: '/play/:id',
    name: 'play',
    component: async () => {
      await ensureNamespace('player')
      return import('@/views/player/PlayerView.vue')
    },
    meta: { bare: true },
  },
  { path: '/setup', name: 'setup', component: () => import('@/views/auth/Setup.vue'), meta: { bare: true } },
  { path: '/login', name: 'login', component: () => import('@/views/auth/Login.vue'), meta: { bare: true } },
  {
    path: '/register',
    name: 'register',
    component: () => import('@/views/auth/Register.vue'),
    meta: { bare: true },
  },
  {
    path: '/me/password',
    name: 'password',
    component: () => import('@/views/auth/Password.vue'),
    meta: { bare: true },
  },
  ...devRoutes,
  { path: '/:pathMatch(.*)*', name: 'not-found', component: () => import('@/views/front/NotFound.vue') },
]

/** 顺序与服务端权限一致。守卫可以单独测试，不依赖浏览器或网络。 */
export function routeRedirect(
  state: Pick<Bootstrap, 'setupDone' | 'user' | 'access' | 'canBrowse'>,
  path: string,
  fullPath = path,
  next?: unknown,
): string | undefined {
  if (!state.setupDone) return path === '/setup' ? undefined : '/setup'
  if (state.user?.mustChangePassword) return path === '/me/password' ? undefined : '/me/password'
  if (path === '/setup') return '/'
  if (state.user && (path === '/login' || path === '/register')) return safeNext(next)
  if (path === '/register' && !state.access.registration) return '/login'
  if (!state.user && path === '/me/password') return `/login?next=${encodeURIComponent(fullPath)}`
  if (!state.canBrowse && path !== '/login' && path !== '/register')
    return `/login?next=${encodeURIComponent(fullPath)}`
  return undefined
}

/** history 可替换，便于在没有浏览器的环境里测试。 */
export function createAppRouter(history: RouterHistory = createWebHistory(), guarded = true): Router {
  const router = createRouter({
    history,
    routes,
    // 后退、前进时回到原来的位置；同一页内只变参数时不动；去往新页面时直接回到顶部，不做滚动动画。
    scrollBehavior(to, from, saved) {
      if (saved) return saved
      if (to.path === from.path) return false
      return { top: 0, behavior: 'instant' }
    },
  })
  if (guarded)
    router.beforeEach(async (to) => {
      // 陈列页只在开发构建存在，保持未初始化时也能独立检查基础组件。
      if (import.meta.env.DEV && to.name === 'dev-gallery') return
      const site = useSiteStore()
      if (!(await site.load())) return false
      return routeRedirect(
        {
          setupDone: site.setupDone,
          user: useAuthStore().user,
          access: site.access,
          canBrowse: site.canBrowse,
        },
        to.path,
        to.fullPath,
        to.query.next,
      )
    })
  return router
}

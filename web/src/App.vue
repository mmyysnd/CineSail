<script setup lang="ts">
import ToastHost from '@/components/base/ToastHost.vue'
import FrontShell from '@/components/shell/FrontShell.vue'
import { computed } from 'vue'
import { RouterView, useRoute, useRouter } from 'vue-router'
import Logo from '@/components/base/Logo.vue'
import ErrorState from '@/components/media/ErrorState.vue'
import { useSiteStore } from '@/stores/site'
import { t } from '@/i18n'

const site = useSiteStore()
const route = useRoute()
const router = useRouter()
// 组件陈列页不依赖站点状态；这个判断只在开发模式下存在，正式构建里整句被去掉。
const standalone = computed(() => import.meta.env.DEV && route.name === 'dev-gallery')
async function retry() {
  if (await site.load(true)) await router.replace(window.location.pathname + window.location.search)
}
</script>

<template>
  <div v-if="!site.ready && !standalone" class="boot-screen">
    <ErrorState v-if="site.error" @retry="retry" />
    <div v-else class="boot-mark" role="status" :aria-label="t('state.loading')">
      <Logo /><span class="boot-pulse" />
    </div>
  </div>
  <RouterView v-else-if="route.meta.bare" />
  <FrontShell v-else />
  <ToastHost />
</template>

<style>
/* 读取站点状态时的启动画面：标志下面一条呼吸的短线。 */
.boot-screen {
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: var(--gutter);
}
.boot-mark {
  display: grid;
  justify-items: center;
  gap: 18px;
}
.boot-pulse {
  width: 48px;
  height: 4px;
  border-radius: var(--r-pill);
  background: var(--accent);
  animation: boot-pulse 1.2s var(--ease) infinite alternate;
}
@keyframes boot-pulse {
  to {
    opacity: 0.2;
    transform: scaleX(0.5);
  }
}
@media (prefers-reduced-motion: reduce) {
  .boot-pulse {
    animation: none;
  }
}
</style>

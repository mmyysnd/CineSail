<script setup lang="ts">
import ToastHost from '@/components/base/ToastHost.vue'
import FrontShell from '@/components/shell/FrontShell.vue'
import { RouterView, useRoute, useRouter } from 'vue-router'
import Logo from '@/components/base/Logo.vue'
import ErrorState from '@/components/media/ErrorState.vue'
import { useSiteStore } from '@/stores/site'
import { t } from '@/i18n'

const site = useSiteStore()
const route = useRoute()
const router = useRouter()
const dev = import.meta.env.DEV
async function retry() {
  if (await site.load(true)) await router.replace(window.location.pathname + window.location.search)
}
</script>

<template>
  <div v-if="!site.ready && !(dev && route.name === 'dev-gallery')" class="boot-screen">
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
.boot-screen {
  min-height: var(--auth-page-height);
  display: grid;
  place-items: center;
  padding: var(--gutter);
}
.boot-mark {
  display: grid;
  justify-items: center;
  gap: var(--auth-gap);
}
.boot-pulse {
  width: var(--auth-boot-width);
  height: var(--auth-meter-height);
  border-radius: var(--r-pill);
  background: var(--accent);
  animation: boot-pulse var(--auth-boot-time) var(--ease) infinite alternate;
}
@keyframes boot-pulse {
  to {
    opacity: var(--auth-boot-final-opacity);
    transform: scaleX(var(--auth-boot-final-scale));
  }
}
</style>

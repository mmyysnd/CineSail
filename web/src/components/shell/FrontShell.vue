<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { onBeforeUnmount, onMounted, watch } from 'vue'
import { RouterView, useRoute } from 'vue-router'
import Banner from '@/components/base/Banner.vue'
import { useOnline } from '@/composables/useOnline'
import { t } from '@/i18n'
import { useShellStore } from '@/stores/shell'
import { useSiteStore } from '@/stores/site'
import MobileSheet from './MobileSheet.vue'
import NavBar from './NavBar.vue'
import SearchLayer from './SearchLayer.vue'

const route = useRoute()
const site = useSiteStore()
const { menuOpen, searchOpen } = storeToRefs(useShellStore())
const online = useOnline()

// 换页后收起手机菜单和搜索层。
watch(
  () => route.fullPath,
  () => {
    menuOpen.value = false
    searchOpen.value = false
  },
)

// 菜单展开时锁住页面滚动；样式挂在根元素的 menu-open 类上。
watch(menuOpen, (open) => document.documentElement.classList.toggle('menu-open', open))

// 窗口变宽、回到桌面布局时，手机菜单和搜索层不再存在，状态一并收起。
const desktop = matchMedia('(min-width: 821px)')
function onWiden(e: MediaQueryListEvent) {
  if (!e.matches) return
  menuOpen.value = false
  searchOpen.value = false
}
onMounted(() => desktop.addEventListener('change', onWiden))
onBeforeUnmount(() => {
  desktop.removeEventListener('change', onWiden)
  document.documentElement.classList.remove('menu-open')
  menuOpen.value = false
  searchOpen.value = false
})
</script>

<template>
  <NavBar />
  <MobileSheet />
  <SearchLayer v-if="site.features.search" />
  <Transition name="banner-pop">
    <Banner v-if="!online" float tone="warn">{{ t('state.offline') }}</Banner>
  </Transition>
  <RouterView v-slot="{ Component, route: current }">
    <!-- 每换一个页面，主体重新淡入上移一次。 -->
    <main id="view" :key="current.path" class="view" :inert="menuOpen">
      <component :is="Component" />
    </main>
  </RouterView>
</template>

<style>
.view {
  min-height: 100vh;
  animation:
    view-fade 0.42s var(--ease) backwards,
    view-rise 0.5s var(--ease-out) backwards;
}
@keyframes view-fade {
  from {
    opacity: 0;
  }
}
@keyframes view-rise {
  from {
    transform: translateY(8px);
  }
}
</style>

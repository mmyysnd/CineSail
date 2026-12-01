<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router'
import Icon from '@/components/base/Icon.vue'
import IconBtn from '@/components/base/IconBtn.vue'
import Logo from '@/components/base/Logo.vue'
import type { IconName } from '@/components/base/icons'
import { t, type MessageKey } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { initial, nameHue } from '@/utils/format'

// 导航里只放已经做好的页面。
const pages: { name: string; to: string; icon: IconName; label: MessageKey }[] = [
  { name: 'console-overview', to: '/console', icon: 'pulse', label: 'c.nav.overview' },
  { name: 'console-libraries', to: '/console/libraries', icon: 'folder', label: 'c.nav.libraries' },
  { name: 'console-users', to: '/console/users', icon: 'users', label: 'c.nav.users' },
  { name: 'console-playback', to: '/console/playback', icon: 'playCircle', label: 'c.nav.playback' },
  { name: 'console-plugins', to: '/console/plugins', icon: 'blocks', label: 'c.nav.plugins' },
  { name: 'console-settings', to: '/console/settings', icon: 'sliders', label: 'c.nav.settings' },
]

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const tabs = ref<HTMLElement | null>(null)

async function signOut() {
  if (await auth.signOut()) await router.replace('/console/login')
}

// 手机上的标签栏可以横向滑动：换页后把当前那一项带进视野。
async function showCurrentTab() {
  await nextTick()
  const current = tabs.value?.querySelector<HTMLElement>('a.on')
  if (current?.offsetParent) current.scrollIntoView({ block: 'nearest', inline: 'center' })
}
watch(() => route.name, showCurrentTab)

// 后台的页面底色比前台略深，换到 <html> 上，离开后台时还原。
onMounted(() => {
  document.documentElement.classList.add('in-console')
  void showCurrentTab()
})
onBeforeUnmount(() => document.documentElement.classList.remove('in-console'))
</script>

<template>
  <div class="console">
    <aside class="side">
      <RouterLink class="side-logo" to="/console">
        <Logo :size="22" /><em>{{ t('c.badge') }}</em>
      </RouterLink>
      <nav class="side-nav" :aria-label="t('c.navLabel')">
        <RouterLink
          v-for="page in pages"
          :key="page.name"
          :to="page.to"
          :class="{ on: route.name === page.name }"
          :aria-current="route.name === page.name ? 'page' : undefined"
          :title="t(page.label)"
        >
          <Icon :name="page.icon" :size="20" /><span>{{ t(page.label) }}</span>
        </RouterLink>
      </nav>
      <div class="side-foot">
        <RouterLink class="side-link" to="/" :title="t('c.backToSite')">
          <Icon name="back" :size="18" /><span>{{ t('c.backToSite') }}</span>
        </RouterLink>
        <div v-if="auth.user" class="side-user">
          <span class="pa" :style="{ '--h': nameHue(auth.user.username), '--sz': '34px' }">{{
            initial(auth.user.displayName)
          }}</span>
          <span class="side-user-tx">
            <b>{{ auth.user.displayName }}</b><small>{{ t('c.role.admin') }}</small>
          </span>
          <IconBtn
            icon="logout"
            :icon-size="18"
            :label="t('nav.logout')"
            :disabled="auth.signingOut"
            @click="signOut"
          />
        </div>
      </div>
    </aside>

    <main class="main"><RouterView /></main>

    <nav ref="tabs" class="c-tabbar glass" :aria-label="t('c.navLabel')">
      <RouterLink class="c-home" to="/" :title="t('c.backToSite')" :aria-label="t('c.backToSite')">
        <Icon name="sail" :size="22" />
      </RouterLink>
      <RouterLink
        v-for="page in pages"
        :key="page.name"
        :to="page.to"
        :class="{ on: route.name === page.name }"
        :aria-current="route.name === page.name ? 'page' : undefined"
      >
        <Icon :name="page.icon" :size="22" /><span>{{ t(page.label) }}</span>
      </RouterLink>
    </nav>
  </div>
</template>

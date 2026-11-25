<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { computed } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import Btn from '@/components/base/Btn.vue'
import Icon from '@/components/base/Icon.vue'
import Seg from '@/components/base/Seg.vue'
import { lang, languages, setLang, t, type LangId } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useShellStore } from '@/stores/shell'
import { useSiteStore } from '@/stores/site'
import { setTheme, theme, themes, type ThemeId } from '@/theme'
import { handle, initial } from '@/utils/format'

const site = useSiteStore()
const router = useRouter()
const auth = useAuthStore()
const { user } = storeToRefs(auth)
const { menuOpen, activeLibrary } = storeToRefs(useShellStore())

async function signOut() {
  if (await auth.signOut()) await router.replace(site.access.guest ? '/' : '/login')
}

const langOptions = languages.map((l) => ({ value: l.id, label: l.name }))
const themeOptions = computed(() => themes.map((x) => ({ value: x.id, label: t(x.label), icon: x.icon })))

function pickLang(id: LangId) {
  void setLang(id)
}
function pickTheme(id: ThemeId, event?: MouseEvent) {
  setTheme(id, event)
}
</script>

<template>
  <!-- 手机端的全屏菜单。收起时整块不可聚焦、不被读屏读到。 -->
  <div id="msheet" class="msheet" :inert="!menuOpen">
    <div class="msheet-in">
      <nav class="msheet-nav" :aria-label="t('nav.main')">
        <RouterLink to="/" :style="{ '--i': 0 }" active-class="" exact-active-class="on">
          {{ t('nav.home') }}
        </RouterLink>
        <RouterLink
          v-for="(l, i) in site.features.library ? site.libraries : []"
          :key="l.id"
          :to="`/lib/${l.id}`"
          :style="{ '--i': i + 1 }"
          :class="{ on: activeLibrary === l.id }"
          active-class="on"
          exact-active-class="on"
        >
          {{ l.name }}
        </RouterLink>
      </nav>
      <div v-if="user" class="msheet-links">
        <RouterLink v-if="site.features.personal" to="/me/favorites"
          ><Icon name="heart" :size="20" />{{ t('me.favs') }}</RouterLink
        >
        <RouterLink v-if="site.features.personal" to="/me/history"
          ><Icon name="clock" :size="20" />{{ t('me.history') }}</RouterLink
        >
        <RouterLink to="/me/password"><Icon name="key" :size="20" />{{ t('nav.changePassword') }}</RouterLink>
      </div>
      <div class="msheet-foot">
        <div class="msheet-row">
          <span>{{ t('nav.language') }}</span>
          <Seg :options="langOptions" :label="t('nav.language')" :model-value="lang" @pick="pickLang" />
        </div>
        <div class="msheet-row">
          <span>{{ t('nav.appearance') }}</span>
          <Seg :options="themeOptions" :label="t('nav.appearance')" :model-value="theme" @pick="pickTheme" />
        </div>
        <template v-if="site.features.account">
          <div v-if="user" class="msheet-user">
            <span class="avatar" aria-hidden="true">{{ initial(user.displayName) }}</span>
            <div>
              <b>{{ user.displayName }}</b>
              <small>{{ handle(user.username) }}</small>
            </div>
            <Btn size="sm" :busy="auth.signingOut" @click="signOut">{{ t('nav.logout') }}</Btn>
          </div>
          <Btn v-else variant="solid" block to="/login">{{ t('nav.login') }}</Btn>
        </template>
      </div>
    </div>
  </div>
</template>

<style>
.msheet {
  display: none;
}
@media (max-width: 820px) {
  .menu-open,
  .menu-open body {
    overflow: hidden;
  }
  .msheet {
    display: block;
    position: fixed;
    inset: 0;
    z-index: 49;
    overflow-y: auto;
    overscroll-behavior: contain;
    padding: calc(var(--nav-h) + 20px) 26px max(26px, env(safe-area-inset-bottom));
    background: var(--glass-strong);
    -webkit-backdrop-filter: blur(34px) saturate(180%);
    backdrop-filter: blur(34px) saturate(180%);
    opacity: 0;
    visibility: hidden;
    transition:
      opacity var(--t-mid) var(--ease),
      visibility 0s var(--t-mid);
  }
  .menu-open .msheet {
    opacity: 1;
    visibility: visible;
    transition-delay: 0s;
  }
  .msheet-in {
    min-height: 100%;
    display: flex;
    flex-direction: column;
  }
  .msheet-nav {
    display: grid;
  }
  .msheet-nav a {
    padding: 9px 0;
    font-size: 30px;
    font-weight: 700;
    line-height: 1.2;
    letter-spacing: 0.01em;
    opacity: 0;
    transform: translateY(-10px);
    transition:
      opacity 0.2s,
      transform 0.2s;
  }
  .msheet-nav a.on {
    color: var(--accent);
  }
  .menu-open .msheet-nav a {
    opacity: 1;
    transform: none;
    transition:
      opacity 0.45s var(--ease) calc(var(--i) * 34ms + 60ms),
      transform 0.6s var(--ease-out) calc(var(--i) * 34ms + 60ms);
  }
  .msheet-links {
    display: grid;
    margin-top: 20px;
    padding-top: 12px;
    border-top: 0.5px solid var(--hairline-strong);
  }
  .msheet-links a {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 11px 0;
    font-size: var(--fs-17);
    font-weight: 600;
  }
  .msheet-links svg {
    color: var(--text-3);
  }
  .msheet-foot {
    margin-top: auto;
    padding-top: 30px;
    display: grid;
    gap: 12px;
  }
  .msheet-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    font-size: var(--fs-15);
    font-weight: 550;
    color: var(--text-2);
  }
  .msheet-user {
    display: flex;
    align-items: center;
    gap: 12px;
    margin-top: 8px;
    padding: 12px 12px 12px 14px;
    border-radius: var(--r-l);
    background: var(--fill);
  }
  .msheet-user .avatar {
    margin: 0;
    width: 38px;
    height: 38px;
  }
  .msheet-user > div {
    flex: 1;
    min-width: 0;
    display: grid;
  }
  .msheet-user b {
    font-size: var(--fs-15);
  }
  .msheet-user small {
    font-size: var(--fs-12);
    color: var(--text-3);
  }
  .msheet-foot > .btn {
    margin-top: 8px;
  }
}
</style>

<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { ref } from 'vue'
import { RouterLink } from 'vue-router'
import IconBtn from '@/components/base/IconBtn.vue'
import Logo from '@/components/base/Logo.vue'
import { useHotkeys } from '@/composables/useHotkeys'
import { useScrollNav } from '@/composables/useScrollNav'
import { t } from '@/i18n'
import { useShellStore } from '@/stores/shell'
import { useSiteStore } from '@/stores/site'
import LangMenu from './LangMenu.vue'
import SearchBox from './SearchBox.vue'
import ThemeToggle from './ThemeToggle.vue'
import UserMenu from './UserMenu.vue'

const site = useSiteStore()
const { overImage, menuOpen, searchOpen, activeLibrary } = storeToRefs(useShellStore())
const { solid, away } = useScrollNav(overImage, menuOpen)

const menuBtn = ref<HTMLButtonElement | null>(null)

/** 手机上的搜索图标：打开全屏搜索层（菜单开着的话先收起）。 */
function openSearch() {
  menuOpen.value = false
  searchOpen.value = true
}
useHotkeys({
  Escape: () => {
    if (!menuOpen.value) return
    menuOpen.value = false
    menuBtn.value?.focus()
  },
})
</script>

<template>
  <header class="nav" :class="{ solid, away }">
    <div class="nav-in">
      <RouterLink to="/" class="nav-logo" aria-label="CineSail"><Logo /></RouterLink>
      <nav class="nav-tabs" :aria-label="t('nav.main')">
        <RouterLink to="/" active-class="" exact-active-class="on">{{ t('nav.home') }}</RouterLink>
        <RouterLink
          v-for="l in site.features.library ? site.libraries : []"
          :key="l.id"
          :to="`/lib/${l.id}`"
          :class="{ on: activeLibrary === l.id }"
          active-class="on"
          exact-active-class="on"
        >
          {{ l.name }}
        </RouterLink>
      </nav>
      <div class="nav-tools">
        <template v-if="site.features.search">
          <SearchBox />
          <IconBtn class="m-only" icon="search" :label="t('nav.search')" @click="openSearch" />
        </template>
        <LangMenu />
        <ThemeToggle />
        <UserMenu v-if="site.features.account" />
        <button
          ref="menuBtn"
          type="button"
          class="ibtn m-only mbtn"
          aria-controls="msheet"
          :aria-expanded="menuOpen"
          :aria-label="t('nav.menu')"
          @click="menuOpen = !menuOpen"
        >
          <i /><i />
        </button>
      </div>
    </div>
  </header>
</template>

<style>
.nav {
  position: fixed;
  inset: 0 0 auto 0;
  z-index: 50;
  height: var(--nav-h);
  transition:
    background var(--t-mid),
    color var(--t-mid);
}
.nav::before {
  content: '';
  position: absolute;
  inset: 0;
  z-index: -1;
  opacity: 0;
  background: var(--glass);
  -webkit-backdrop-filter: saturate(180%) blur(26px);
  backdrop-filter: saturate(180%) blur(26px);
  border-bottom: 0.5px solid var(--hairline);
  transition: opacity var(--t-mid);
}
.nav.solid::before {
  opacity: 1;
}
.nav:not(.solid) {
  background: var(--nav-shade);
}
.nav-in {
  height: 100%;
  padding: 0 var(--gutter);
  display: flex;
  align-items: center;
  gap: 28px;
}
.nav-tabs {
  display: flex;
  gap: 2px;
  overflow-x: auto;
  scrollbar-width: none;
  flex: 1;
  min-width: 0;
  -webkit-mask-image: linear-gradient(90deg, #000 calc(100% - 28px), transparent);
  mask-image: linear-gradient(90deg, #000 calc(100% - 28px), transparent);
}
.nav-tabs::-webkit-scrollbar {
  display: none;
}
.nav-tabs a {
  padding: 8px 15px;
  border-radius: var(--r-pill);
  font-size: var(--fs-15);
  font-weight: 550;
  color: var(--text-2);
  white-space: nowrap;
  transition:
    color var(--t-fast),
    background var(--t-fast);
}
.nav-tabs a:hover {
  color: var(--text);
}
.nav-tabs a.on {
  color: var(--text);
  background: var(--fill);
}
/* 分类栏会裁掉溢出的内容，聚焦环画在里面才看得全。 */
.nav-tabs a:focus-visible {
  outline-offset: -2px;
  border-radius: var(--r-pill);
}
.nav-tools {
  display: flex;
  align-items: center;
  gap: 4px;
}
.nav-login {
  margin-left: 8px;
}
.m-only {
  display: none;
}
@media (max-width: 1100px) {
  .nav-in {
    gap: 16px;
  }
}
@media (max-width: 820px) {
  .nav-tabs,
  .nav .search,
  .nav .nav-tools > .pop,
  .nav .nav-tools > [data-theme-toggle] {
    display: none;
  }
  .nav-in {
    justify-content: space-between;
    gap: 8px;
  }
  .m-only {
    display: inline-grid;
  }
  .nav {
    transition:
      background var(--t-mid),
      color var(--t-mid),
      transform 0.38s var(--ease);
  }
  .nav.away {
    transform: translateY(-100%);
  }
  .mbtn {
    align-content: center;
    justify-items: center;
    gap: 6px;
  }
  .mbtn i {
    width: 19px;
    height: 1.8px;
    border-radius: 2px;
    background: currentColor;
    transition: transform var(--t-mid) var(--ease-out);
  }
  .mbtn[aria-expanded='true'] i:first-child {
    transform: translateY(3.9px) rotate(45deg);
  }
  .mbtn[aria-expanded='true'] i:last-child {
    transform: translateY(-3.9px) rotate(-45deg);
  }
  .menu-open .nav {
    background: none;
  }
  .menu-open .nav::before {
    opacity: 0;
  }
}
</style>

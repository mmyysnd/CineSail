<script setup lang="ts">
import IconBtn from '@/components/base/IconBtn.vue'
import { t } from '@/i18n'
import { setTheme, theme } from '@/theme'
</script>

<template>
  <!-- 一键在深色与浅色之间切换；图标表示点了之后会变成什么。 -->
  <IconBtn
    data-theme-toggle
    :icon="theme === 'dark' ? 'sun' : 'moon'"
    :label="t(theme === 'dark' ? 'nav.toLight' : 'nav.toDark')"
    @click="setTheme(theme === 'dark' ? 'light' : 'dark', $event)"
  />
</template>

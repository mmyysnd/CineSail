<script setup lang="ts">
import LangMenu from '@/components/shell/LangMenu.vue'
import ThemeToggle from '@/components/shell/ThemeToggle.vue'

/** 后台每一页的框架：吸顶的页头（标题、副标题、右侧的主操作与语言、主题）+ 12 列看板。 */
defineProps<{
  title: string
  subtitle?: string
}>()
</script>

<template>
  <header class="top">
    <div class="top-t">
      <h1>{{ title }}</h1>
      <p v-if="subtitle">{{ subtitle }}</p>
    </div>
    <div class="top-a"><slot name="actions" /><LangMenu /><ThemeToggle /></div>
  </header>
  <slot />
</template>

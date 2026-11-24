<script setup lang="ts">
import { RouterLink } from 'vue-router'
import Logo from '@/components/base/Logo.vue'
import LangMenu from '@/components/shell/LangMenu.vue'
import ThemeToggle from '@/components/shell/ThemeToggle.vue'

defineProps<{ wide?: boolean }>()
</script>

<template>
  <main class="auth">
    <div class="wall" aria-hidden="true">
      <div
        v-for="column in 9"
        :key="column"
        class="wall-col"
        :style="{ '--d': `${58 + (column - 1) * 9}s`, '--o': column % 2 ? 1 : -1 }"
      >
        <span v-for="tile in 12" :key="tile" class="wall-tile" :class="`wall-tone-${(column + tile) % 4}`" />
      </div>
    </div>
    <div class="wall-scrim" aria-hidden="true" />
    <header class="auth-top">
      <RouterLink to="/" aria-label="CineSail"><Logo :size="24" /></RouterLink>
      <div class="auth-tools"><LangMenu /><ThemeToggle /></div>
    </header>
    <div class="auth-card glass" :class="{ wide }"><slot /></div>
  </main>
</template>

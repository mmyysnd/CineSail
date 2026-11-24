<script setup lang="ts">
import Logo from '@/components/base/Logo.vue'
</script>

<template>
  <main class="stage">
    <Logo :size="30" class="stage-logo" />
  </main>
</template>

<style scoped>
.stage {
  min-height: 100vh;
  min-height: 100dvh;
  display: grid;
  place-items: center;
  padding: var(--gutter);
}
.stage-logo {
  font-size: var(--fs-24);
}
</style>

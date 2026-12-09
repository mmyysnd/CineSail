<script setup lang="ts">
import Icon from './Icon.vue'

withDefaults(defineProps<{ size?: number }>(), { size: 22 })
</script>

<template>
  <span class="logo">
    <span class="logo-mark">
      <Icon name="sail" :size="size" />
    </span>
    <span class="logo-word">CineSail<i>影帆</i></span>
  </span>
</template>

<style scoped>
.logo {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  font-weight: 700;
  letter-spacing: -0.01em;
  font-size: 18px;
}
.logo-mark {
  color: var(--accent);
  display: grid;
}
.logo-word {
  display: inline-flex;
  align-items: baseline;
  gap: 7px;
}
.logo-word i {
  font-style: normal;
  font-size: 0.72em;
  font-weight: 500;
  letter-spacing: 0.14em;
  color: var(--text-3);
}
@media (max-width: 420px) {
  .logo-word i {
    display: none;
  }
}
</style>

<script setup lang="ts">
withDefaults(defineProps<{ size?: number }>(), { size: 22 })
</script>

<template>
  <span class="logo">
    <span class="logo-mark">
      <svg :width="size" :height="size" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
        <path
          transform="scale(.75)"
          d="M8.5 4.2C15.6 5.1 23 9.7 26.6 15.6C20.6 16.4 14.3 20.1 8.5 27.8Z"
          stroke="currentColor"
          stroke-width="2.4"
          stroke-linejoin="round"
        />
      </svg>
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

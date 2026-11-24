<script setup lang="ts">
defineProps<{ wide?: boolean }>()
</script>

<template>
  <!-- 与真实卡片同尺寸的占位，内容到达后原位替换，不引起页面跳动。 -->
  <div class="card" :class="{ wide }" aria-hidden="true">
    <div class="sk" :class="wide ? 'wide' : 'poster'" />
    <div class="sk sk-line" />
    <div class="sk sk-line short" />
  </div>
</template>

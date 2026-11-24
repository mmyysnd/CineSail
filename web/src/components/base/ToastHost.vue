<script setup lang="ts">
import Icon from './Icon.vue'
import { toastState } from './toast'
</script>

<template>
  <div id="toast" class="toast" :class="{ show: toastState.show }" role="status" aria-live="polite">
    <Icon :name="toastState.icon" :size="16" />
    <span>{{ toastState.text }}</span>
  </div>
</template>

<style>
.toast {
  position: fixed;
  left: 50%;
  bottom: 34px;
  z-index: 300;
  transform: translate(-50%, 24px);
  opacity: 0;
  pointer-events: none;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 20px;
  border-radius: var(--r-pill);
  font-size: var(--fs-13);
  font-weight: 600;
  white-space: nowrap;
  background: var(--glass-strong);
  box-shadow: var(--shadow-pop);
  -webkit-backdrop-filter: blur(24px) saturate(180%);
  backdrop-filter: blur(24px) saturate(180%);
  transition:
    opacity var(--t-mid),
    transform var(--t-mid) var(--ease-out);
}
.toast.show {
  opacity: 1;
  transform: translate(-50%, 0);
}
.toast svg {
  color: var(--accent);
}
</style>

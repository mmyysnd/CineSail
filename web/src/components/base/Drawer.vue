<script setup lang="ts">
import { ref, useId } from 'vue'
import { useModal } from '@/composables/useModal'
import { t } from '@/i18n'
import IconBtn from './IconBtn.vue'

defineProps<{
  title: string
  subtitle?: string
}>()

const open = defineModel<boolean>('open', { default: false })

const panel = ref<HTMLElement | null>(null)
const titleId = useId()

function close() {
  open.value = false
}

useModal(open, panel, close)
</script>

<template>
  <Teleport to="body">
    <div class="scrim" :class="{ open }" @click="close" />
    <!-- 宽屏从右侧滑入；窄屏（760px 以下）变成从底部升起的面板。 -->
    <aside
      ref="panel"
      class="drawer"
      :class="{ open }"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="titleId"
      :inert="!open"
      tabindex="-1"
    >
      <header class="dr-h">
        <div>
          <h2 :id="titleId">{{ title }}</h2>
          <p v-if="subtitle">{{ subtitle }}</p>
        </div>
        <IconBtn icon="x" filled :label="t('act.close')" @click="close" />
      </header>
      <div class="dr-b"><slot /></div>
      <footer v-if="$slots.footer" class="dr-f"><slot name="footer" :close="close" /></footer>
    </aside>
  </Teleport>
</template>

<style>
.drawer {
  position: fixed;
  top: 12px;
  right: 12px;
  bottom: 12px;
  z-index: 90;
  width: min(520px, calc(100vw - 24px));
  border-radius: var(--r-xl);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  outline: none;
  background: var(--glass-strong);
  -webkit-backdrop-filter: blur(40px) saturate(180%);
  backdrop-filter: blur(40px) saturate(180%);
  box-shadow: var(--shadow-pop);
  transform: translateX(calc(100% + 40px));
  visibility: hidden;
  /* 收起时等滑出动画结束再隐藏。 */
  transition:
    transform var(--t-slow) var(--ease-out),
    visibility 0s var(--t-slow);
}
@media (prefers-reduced-motion: reduce) {
  .drawer {
    transition-delay: 0s;
  }
}
.drawer.open {
  transform: none;
  visibility: visible;
  transition-delay: 0s;
}
.dr-h {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  padding: 26px 22px 16px 28px;
}
.dr-h h2 {
  font-size: var(--fs-24);
  font-weight: 700;
}
.dr-h p {
  margin-top: 3px;
  font-size: var(--fs-13);
  color: var(--text-3);
}
.dr-b {
  flex: 1;
  overflow-y: auto;
  padding: 4px 28px 24px;
  display: grid;
  /* 列宽不随内容撑开：很长的路径在组内自己截断，不把整个抽屉撑出横向滚动。 */
  grid-template-columns: minmax(0, 1fr);
  gap: 14px;
  align-content: start;
}
/* 抽屉里的一组表单项 */
.dr-g {
  padding: 18px;
  border-radius: var(--r-l);
  background: var(--fill);
}
.dr-g h3 {
  font-size: var(--fs-12);
  font-weight: 650;
  color: var(--text-3);
  margin-bottom: 10px;
}
.dr-g .field + .field {
  margin-top: 16px;
}
.dr-g .input {
  background-color: var(--well);
}
.dr-g .input:focus {
  background-color: transparent;
}
.dr-f {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  padding: 16px 28px 22px;
  border-top: 0.5px solid var(--hairline);
}
@media (max-width: 760px) {
  .drawer {
    top: auto;
    left: 0;
    right: 0;
    bottom: 0;
    width: auto;
    max-height: 92vh;
    border-radius: var(--r-xl) var(--r-xl) 0 0;
    transform: translateY(105%);
  }
  .drawer::before {
    content: '';
    position: absolute;
    top: 8px;
    left: 50%;
    width: 38px;
    height: 5px;
    margin-left: -19px;
    border-radius: 5px;
    background: var(--hairline-strong);
  }
  .dr-h {
    padding: 28px 16px 12px 20px;
  }
  .dr-b {
    padding: 4px 16px 20px;
  }
  .dr-f {
    padding: 14px 16px calc(14px + env(safe-area-inset-bottom));
  }
  .dr-f .btn {
    flex: 1;
  }
}
</style>

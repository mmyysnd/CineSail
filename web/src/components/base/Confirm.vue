<script setup lang="ts">
import { ref, useId } from 'vue'
import { useModal } from '@/composables/useModal'
import { t } from '@/i18n'
import Btn from './Btn.vue'

withDefaults(
  defineProps<{
    title: string
    /** 说明这个操作的后果。 */
    message?: string
    confirmLabel?: string
    cancelLabel?: string
    /** 危险操作（删除等）：确认按钮用警示色。 */
    danger?: boolean
    /** 确认后正在处理：按钮转圈，暂时不能关闭。 */
    busy?: boolean
  }>(),
  {},
)

const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ confirm: []; cancel: [] }>()

const panel = ref<HTMLElement | null>(null)
const titleId = useId()
const textId = useId()

function cancel() {
  open.value = false
  emit('cancel')
}

useModal(open, panel, cancel)
</script>

<template>
  <Teleport to="body">
    <div class="scrim top" :class="{ open }" @click="cancel" />
    <div class="dialog-wrap">
      <div
        ref="panel"
        class="dialog"
        :class="{ open }"
        role="alertdialog"
        aria-modal="true"
        :aria-labelledby="titleId"
        :aria-describedby="message ? textId : undefined"
        :inert="!open"
        tabindex="-1"
      >
        <h2 :id="titleId">{{ title }}</h2>
        <p v-if="message" :id="textId">{{ message }}</p>
        <div class="dialog-f">
          <Btn data-autofocus :disabled="busy" @click="cancel">{{ cancelLabel ?? t('act.cancel') }}</Btn>
          <Btn :variant="danger ? 'danger' : 'solid'" :busy="busy" @click="emit('confirm')">
            {{ confirmLabel ?? t('act.confirm') }}
          </Btn>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style>
.dialog-wrap {
  position: fixed;
  inset: 0;
  z-index: 110;
  display: grid;
  place-items: center;
  padding: 12px;
  pointer-events: none;
}
.dialog {
  width: min(420px, calc(100vw - 24px));
  padding: 30px 28px 22px;
  border-radius: var(--r-xl);
  background: var(--glass-strong);
  -webkit-backdrop-filter: blur(40px) saturate(180%);
  backdrop-filter: blur(40px) saturate(180%);
  box-shadow: var(--shadow-pop);
  outline: none;
  opacity: 0;
  visibility: hidden;
  transform: translateY(10px) scale(0.97);
  transition:
    opacity var(--t-mid),
    transform var(--t-mid) var(--ease-out),
    visibility 0s var(--t-mid);
}
.dialog.open {
  opacity: 1;
  visibility: visible;
  transform: none;
  pointer-events: auto;
  transition-delay: 0s;
}
.dialog h2 {
  font-size: var(--fs-24);
  font-weight: 700;
  line-height: 1.25;
}
.dialog p {
  margin-top: 8px;
  font-size: var(--fs-15);
  line-height: 1.6;
  color: var(--text-2);
}
.dialog-f {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  margin-top: 24px;
}
@media (max-width: 760px) {
  .dialog-f .btn {
    flex: 1;
  }
}
</style>

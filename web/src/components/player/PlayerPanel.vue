<script setup lang="ts">
import { ref, toRef } from 'vue'
import IconBtn from '@/components/base/IconBtn.vue'
import { useModal } from '@/composables/useModal'
import { t } from '@/i18n'

const props = defineProps<{ open: boolean; title: string; settings?: boolean; nested?: boolean }>()
const emit = defineEmits<{ close: []; back: [] }>()
const panel = ref<HTMLElement | null>(null)

useModal(toRef(props, 'open'), panel, () => (props.nested ? emit('back') : emit('close')), {
  restoreFocus: false,
})
</script>

<template>
  <aside
    ref="panel"
    class="pl-panel glass"
    :class="{ open, 'pl-settings': settings }"
    :aria-hidden="!open"
    :inert="!open"
    :aria-label="title"
    role="dialog"
    aria-modal="true"
    tabindex="-1"
  >
    <header>
      <IconBtn v-if="nested" icon="chevL" :label="t('act.back')" @click="emit('back')" />
      <b>{{ title }}</b>
      <IconBtn icon="x" :label="t('act.close')" @click="emit('close')" />
    </header>
    <slot />
  </aside>
</template>

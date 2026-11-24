<script setup lang="ts">
import Btn from '@/components/base/Btn.vue'
import { t } from '@/i18n'
import EmptyState from './EmptyState.vue'

defineProps<{
  /** 不传时使用通用的"加载失败"文案。 */
  title?: string
  text?: string
  /** 正在重试：按钮转圈。 */
  busy?: boolean
}>()

const emit = defineEmits<{ retry: [] }>()
</script>

<template>
  <EmptyState
    icon="warn"
    bad
    :title="title ?? t('state.errorT')"
    :text="text ?? t('state.errorD')"
    role="alert"
  >
    <Btn variant="solid" icon="refresh" :busy="busy" @click="emit('retry')">{{ t('act.retry') }}</Btn>
  </EmptyState>
</template>

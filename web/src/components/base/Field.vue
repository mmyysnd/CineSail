<script setup lang="ts">
import { useId } from 'vue'

defineProps<{
  label: string
  /** 说明文字。 */
  hint?: string
  /** 出错信息：出现时替换说明文字。 */
  error?: string
}>()

const noteId = useId()
</script>

<template>
  <label class="field">
    <span>{{ label }}</span>
    <!-- 把 describedby 绑到控件上，读屏会在读出控件后接着读说明或出错信息。 -->
    <slot :describedby="error || hint ? noteId : undefined" :invalid="!!error" />
    <em v-if="error" :id="noteId" class="err" role="alert">{{ error }}</em>
    <em v-else-if="hint" :id="noteId">{{ hint }}</em>
  </label>
</template>

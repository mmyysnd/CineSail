<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import Btn from '@/components/base/Btn.vue'
import { toast } from '@/components/base/toast'
import { useModal } from '@/composables/useModal'
import { t } from '@/i18n'

/**
 * 只显示一次的秘密（临时密码）。内容由调用方握在内存里，关掉这个框就清除；
 * 不写进地址、本地存储或任何记录。点遮罩不会关闭，免得还没记下就没了。
 */
const props = defineProps<{
  /** 要显示的内容；为空时不显示这个框。 */
  secret: string
  title: string
  message?: string
}>()
const emit = defineEmits<{ close: [] }>()

const open = computed(() => props.secret !== '')
const panel = ref<HTMLElement | null>(null)
const titleId = useId()
const textId = useId()
const copied = ref(false)

watch(open, () => (copied.value = false))

function close() {
  emit('close')
}

useModal(open, panel, close)

async function copy() {
  try {
    await navigator.clipboard.writeText(props.secret)
    copied.value = true
    toast(t('c.secret.copied'))
  } catch {
    // 不是安全连接（http）时浏览器不让写剪贴板：请管理员手动选中复制。
    toast(t('c.secret.copyFailed'), 'warn')
  }
}
</script>

<template>
  <Teleport to="body">
    <div class="scrim top" :class="{ open }" />
    <div class="dialog-wrap">
      <div
        ref="panel"
        class="dialog"
        :class="{ open }"
        role="alertdialog"
        aria-modal="true"
        :aria-labelledby="titleId"
        :aria-describedby="textId"
        :inert="!open"
        tabindex="-1"
      >
        <h2 :id="titleId">{{ title }}</h2>
        <p v-if="message" :id="textId">{{ message }}</p>
        <code class="secret">{{ secret }}</code>
        <p class="secret-note">{{ t('c.secret.once') }}</p>
        <div class="dialog-f">
          <Btn :icon="copied ? 'check' : undefined" @click="copy">{{ t('c.secret.copy') }}</Btn>
          <Btn variant="solid" data-autofocus @click="close">{{ t('c.secret.done') }}</Btn>
        </div>
      </div>
    </div>
  </Teleport>
</template>

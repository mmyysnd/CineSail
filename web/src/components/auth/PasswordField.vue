<script setup lang="ts">
import { computed } from 'vue'
import Field from '@/components/base/Field.vue'
import TextInput from '@/components/base/TextInput.vue'
import { t, type MessageKey } from '@/i18n'
import { passwordStrength } from '@/utils/account'

defineProps<{
  label: string
  error?: string
  disabled?: boolean
}>()
const emit = defineEmits<{ blur: [] }>()
const model = defineModel<string>({ default: '' })

const strength = computed(() => passwordStrength(model.value))
</script>

<template>
  <!-- 新密码：输入框下面是 4 段强度条，再下面一行说明当前强度；出错时这一行换成出错原因。 -->
  <Field :label="label" :error="error" :hint="t(`setup.pw${strength}` as MessageKey)">
    <template #default="attrs">
      <TextInput
        v-model="model"
        v-bind="attrs"
        type="password"
        autocomplete="new-password"
        :placeholder="t('setup.pwPh')"
        maxlength="256"
        :disabled="disabled"
        @blur="emit('blur')"
      />
      <div class="meter" :data-s="strength" aria-hidden="true"><i /><i /><i /><i /></div>
    </template>
  </Field>
</template>

<style>
.meter {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 5px;
  margin-top: 10px;
}
.meter i {
  height: 4px;
  border-radius: 4px;
  background: var(--fill-hover);
  transition: background var(--t-mid);
}
.meter[data-s='1'] i:nth-child(-n + 1) {
  background: var(--bad);
}
.meter[data-s='2'] i:nth-child(-n + 2) {
  background: var(--warn);
}
.meter[data-s='3'] i:nth-child(-n + 3) {
  background: var(--good);
}
.meter[data-s='4'] i {
  background: var(--good);
}
</style>

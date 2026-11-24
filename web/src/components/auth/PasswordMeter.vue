<script setup lang="ts">
import { computed } from 'vue'
import { t, type MessageKey } from '@/i18n'
import { passwordStrength } from '@/utils/account'

const props = defineProps<{ password: string }>()
const strength = computed(() => passwordStrength(props.password))
</script>

<template>
  <div class="password-meter">
    <div class="meter" :data-s="strength" aria-hidden="true"><i /><i /><i /><i /></div>
    <p>{{ t(`setup.pw${strength}` as MessageKey) }}</p>
  </div>
</template>

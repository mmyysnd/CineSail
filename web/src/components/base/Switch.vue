<script setup lang="ts">
defineProps<{
  /** 开关控制的是什么（读屏名称）。旁边已有可见文字时也要传。 */
  label: string
  disabled?: boolean
}>()

const model = defineModel<boolean>({ default: false })
</script>

<template>
  <button
    type="button"
    class="switch"
    role="switch"
    :aria-checked="model"
    :aria-label="label"
    :disabled="disabled"
    @click="model = !model"
  />
</template>

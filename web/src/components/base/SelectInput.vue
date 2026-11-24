<script setup lang="ts" generic="T extends string">
defineProps<{
  options: readonly { value: T; label: string }[]
  invalid?: boolean
  disabled?: boolean
  describedby?: string
}>()

const model = defineModel<T>({ required: true })
</script>

<template>
  <select
    v-model="model"
    class="input"
    :disabled="disabled"
    :aria-invalid="invalid || undefined"
    :aria-describedby="describedby"
  >
    <option v-for="o in options" :key="o.value" :value="o.value">{{ o.label }}</option>
  </select>
</template>

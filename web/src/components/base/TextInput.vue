<script setup lang="ts">
withDefaults(
  defineProps<{
    type?: 'text' | 'password' | 'search' | 'email' | 'url' | 'number'
    placeholder?: string
    invalid?: boolean
    disabled?: boolean
    autocomplete?: string
    describedby?: string
  }>(),
  { type: 'text' },
)

const model = defineModel<string>({ default: '' })
</script>

<template>
  <input
    v-model="model"
    class="input"
    :type="type"
    :placeholder="placeholder"
    :disabled="disabled"
    :autocomplete="autocomplete"
    :aria-invalid="invalid || undefined"
    :aria-describedby="describedby"
    spellcheck="false"
  />
</template>

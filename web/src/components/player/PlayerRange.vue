<script setup lang="ts">
import { computed } from 'vue'
import { clamp } from './media'

const props = defineProps<{
  min: number
  max: number
  step: number
  value: number
  label: string
  valueText: string
}>()
const emit = defineEmits<{ input: [value: number] }>()
const position = computed(() => clamp((props.value - props.min) / (props.max - props.min)))
</script>

<template>
  <div class="pl-range">
    <input
      type="range"
      :min="min"
      :max="max"
      :step="step"
      :value="value"
      :aria-label="label"
      :aria-valuetext="valueText"
      @input="emit('input', ($event.target as HTMLInputElement).valueAsNumber)"
    />
    <div class="pl-rail" aria-hidden="true">
      <div class="pl-track">
        <i class="pl-played" :style="{ transform: 'scaleX(' + position + ')' }" />
      </div>
      <span class="pl-knob" :style="{ left: position * 100 + '%' }" />
    </div>
  </div>
</template>

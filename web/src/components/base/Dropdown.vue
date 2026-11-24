<script setup lang="ts" generic="T extends string">
import { computed } from 'vue'
import Icon from './Icon.vue'
import type { IconName } from './icons'
import MenuItem from './MenuItem.vue'
import Popover from './Popover.vue'

const props = withDefaults(
  defineProps<{
    options: readonly { value: T; label: string }[]
    /** 这个下拉是用来选什么的（读屏名称）。 */
    label: string
    icon?: IconName
    align?: 'right' | 'left'
    disabled?: boolean
  }>(),
  { align: 'right' },
)

const model = defineModel<T>({ required: true })
const current = computed(() => props.options.find((o) => o.value === model.value)?.label ?? '')
</script>

<template>
  <Popover :label="label" :align="align">
    <template #trigger="{ attrs }">
      <button type="button" class="chip" :disabled="disabled" v-bind="attrs">
        <Icon v-if="icon" :name="icon" :size="16" />
        <span class="sr">{{ label }}</span>
        {{ current }}
      </button>
    </template>
    <MenuItem v-for="o in options" :key="o.value" :checked="o.value === model" @click="model = o.value">
      {{ o.label }}
    </MenuItem>
  </Popover>
</template>

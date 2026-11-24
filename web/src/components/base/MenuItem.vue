<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink, type RouteLocationRaw } from 'vue-router'
import Icon from './Icon.vue'
import type { IconName } from './icons'

const props = withDefaults(
  defineProps<{
    icon?: IconName
    /** 第二行的小字说明。 */
    hint?: string
    /** 传入后成为单选项：选中的一项在右侧打勾。 */
    checked?: boolean
    disabled?: boolean
    to?: RouteLocationRaw
  }>(),
  { checked: undefined },
)

const radio = computed(() => props.checked !== undefined)
</script>

<template>
  <component
    :is="to ? RouterLink : 'button'"
    class="menu-item"
    :class="{ on: checked }"
    v-bind="to ? { to } : { type: 'button', disabled }"
    :role="radio ? 'menuitemradio' : 'menuitem'"
    :aria-checked="radio ? checked : undefined"
  >
    <Icon v-if="icon" :name="icon" :size="17" />
    <span v-if="hint"
      ><slot /><br /><small>{{ hint }}</small></span
    >
    <slot v-else />
    <Icon v-if="radio" name="check" :size="16" class="tick" />
  </component>
</template>

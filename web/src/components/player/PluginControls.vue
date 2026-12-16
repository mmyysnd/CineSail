<script setup lang="ts">
import type { PluginControl } from '@/plugins-host'

defineProps<{ items: [string, PluginControl][]; menu?: boolean }>()
const emit = defineEmits<{ select: [] }>()

function select(control: PluginControl) {
  emit('select')
  control.onClick()
}

// 插件图标作为单色遮罩图片使用，不把外部 SVG 插到页面 DOM。
function iconMask(icon: string) {
  const svg = /\sxmlns\s*=/.test(icon)
    ? icon
    : icon.replace('<svg', '<svg xmlns="http://www.w3.org/2000/svg"')
  const mask = `url("data:image/svg+xml,${encodeURIComponent(svg)}")`
  return { maskImage: mask, WebkitMaskImage: mask }
}
</script>

<template>
  <div v-if="items.length" class="pl-extensions">
    <button
      v-for="[key, control] in items"
      :key="key"
      :class="menu ? 'pl-row' : 'ibtn'"
      type="button"
      :title="control.label"
      :aria-label="control.label"
      @click="select(control)"
    >
      <i v-if="control.icon" :style="iconMask(control.icon)" />
      <span v-if="menu || !control.icon">{{ menu ? control.label : (control.text ?? control.label) }}</span>
    </button>
  </div>
</template>

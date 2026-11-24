<script setup lang="ts">
import { ref } from 'vue'
import { usePopover } from '@/composables/usePopover'

withDefaults(
  defineProps<{
    /** 菜单的读屏名称。 */
    label?: string
    /** 菜单与触发按钮对齐的一侧。 */
    align?: 'right' | 'left'
    /** 向上弹出。 */
    up?: boolean
  }>(),
  { align: 'right' },
)

const root = ref<HTMLElement | null>(null)
const { open, close, toggle, onKeydown, onFocusout } = usePopover(root)

function onMenuClick(e: MouseEvent) {
  if (e.target instanceof Element && e.target.closest('.menu-item')) close()
}

defineExpose({ open, close })
</script>

<template>
  <div ref="root" class="pop" :class="{ open }" @keydown="onKeydown" @focusout="onFocusout">
    <!-- 触发按钮由使用方提供，把 attrs 绑到按钮上即可。 -->
    <slot
      name="trigger"
      :open="open"
      :attrs="{ 'aria-haspopup': 'menu' as const, 'aria-expanded': open, onClick: toggle }"
    />
    <div
      class="menu"
      :class="{ left: align === 'left', up }"
      role="menu"
      :aria-label="label"
      :inert="!open"
      @click="onMenuClick"
    >
      <slot :close="close" />
    </div>
  </div>
</template>

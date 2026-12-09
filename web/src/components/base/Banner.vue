<script setup lang="ts">
import { computed } from 'vue'
import Icon from './Icon.vue'
import type { IconName } from './icons'

type Tone = 'info' | 'good' | 'warn' | 'bad'

const props = withDefaults(
  defineProps<{
    /** 语义：info 信息、good 成功、warn 提醒、bad 出错。 */
    tone?: Tone
    icon?: IconName
    /** 浮在导航栏下方的全局提示。 */
    float?: boolean
  }>(),
  { tone: 'info' },
)

const defaults: Record<Tone, IconName> = { info: 'info', good: 'check', warn: 'warn', bad: 'warn' }
const shownIcon = computed<IconName>(() => props.icon ?? defaults[props.tone])
// 出错与提醒要立刻读给读屏用户，其余等空闲时再读。
const urgent = computed(() => props.tone === 'warn' || props.tone === 'bad')
</script>

<template>
  <div class="banner" :class="[tone, { float }]" :role="urgent ? 'alert' : 'status'">
    <Icon :name="shownIcon" :size="16" />
    <span><slot /></span>
    <span v-if="$slots.action" class="banner-act"><slot name="action" /></span>
  </div>
</template>

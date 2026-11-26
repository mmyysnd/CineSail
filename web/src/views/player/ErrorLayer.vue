<script setup lang="ts">
import { computed } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import Btn from '@/components/base/Btn.vue'
import Icon from '@/components/base/Icon.vue'
import IconBtn from '@/components/base/IconBtn.vue'
import { t } from '@/i18n'
import { sized } from '@/utils/image'
import { playErrorKey } from '@/utils/playback'

const props = defineProps<{
  /** 错误代码：服务端的，或播放器自己的 media_error、network。 */
  code: string
  backdrop?: string
  /** "返回详情"去哪里；条目已经不存在时不传，按钮改为回到首页。 */
  detail?: RouteLocationRaw
  busy: boolean
}>()
defineEmits<{ retry: []; back: [] }>()

const reason = computed(() => t(playErrorKey(props.code)))
</script>

<template>
  <div class="pl-error" role="alert">
    <img v-if="backdrop" alt="" :src="sized(backdrop, 480)" />
    <div class="pl-error-top">
      <IconBtn icon="back" :icon-size="22" :label="t('act.back')" glassy @click="$emit('back')" />
    </div>
    <div class="pl-error-in">
      <div class="empty-ic bad"><Icon name="warn" :size="30" /></div>
      <h2>{{ t('pl.errT') }}</h2>
      <p>{{ reason }}</p>
      <code>{{ code }}</code>
      <div class="hero-act">
        <Btn variant="solid" icon="refresh" :icon-size="17" :busy="busy" @click="$emit('retry')">
          {{ t('pl.retry') }}
        </Btn>
        <Btn class="glassy" :to="detail ?? '/'">{{ t(detail ? 'pl.backDetail' : 'act.backHome') }}</Btn>
      </div>
    </div>
  </div>
</template>

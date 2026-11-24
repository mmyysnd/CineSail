<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import Icon from '@/components/base/Icon.vue'

const props = withDefaults(
  defineProps<{
    /** 图片地址；没有图时不传。 */
    src?: string
    /** 缺图时写在占位图上的标题。 */
    title: string
    /** 缺图时写在标题下的小字（通常是年份）。 */
    sub?: string | number
    shape?: 'poster' | 'wide'
  }>(),
  { shape: 'poster' },
)

const img = ref<HTMLImageElement | null>(null)
const loaded = ref(false)
const failed = ref(false)
const fallback = computed(() => !props.src || failed.value)

watch(
  () => props.src,
  () => {
    loaded.value = false
    failed.value = false
  },
)

// 图片已在缓存里时，load 事件可能早于监听绑定就触发了。
onMounted(() => {
  if (img.value?.complete && img.value.naturalWidth > 0) loaded.value = true
})
</script>

<template>
  <!-- 加载中显示骨架扫光；加载完成后淡入；没有图或加载失败时显示带标题的占位图。 -->
  <div class="ph" :class="[shape, { loaded, fallback }]">
    <img
      v-if="!fallback"
      ref="img"
      :src="src"
      alt=""
      loading="lazy"
      decoding="async"
      @load="loaded = true"
      @error="failed = true"
    />
    <div v-else class="noart" :class="{ wide: shape === 'wide' }">
      <Icon name="sail" :size="40" />
      <b>
        {{ title }}
        <small v-if="sub !== undefined && sub !== ''">{{ sub }}</small>
      </b>
    </div>
  </div>
</template>

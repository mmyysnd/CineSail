<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Icon from '@/components/base/Icon.vue'
import { imageSet, SIZES, sized } from '@/utils/image'

const DEFAULT_SIZES = {
  poster: SIZES.posterRow,
  wide: SIZES.wideRow,
  fill: '100vw',
} as const

const props = withDefaults(
  defineProps<{
    /** 图片地址；没有图时不传。 */
    src?: string
    /** 缺图时写在占位图上的标题。 */
    title: string
    /** 缺图时写在标题下的小字（通常是年份）。 */
    sub?: string | number
    /** poster 是 2:3，wide 是 16:9，fill 铺满外层容器（大幅背景）。 */
    shape?: 'poster' | 'wide' | 'fill'
    /** 这个位置最多用得到多宽的图（像素，已经把高分屏算进去）。 */
    max?: number
    /** 图片在页面上占多宽（img 的 sizes 写法），浏览器据此从各档宽度里挑一张。 */
    sizes?: string
    /** 一进页面就要看到的图：不延迟加载。 */
    eager?: boolean
    /** 缺图时只留底色，不放图标和标题（大幅背景用）。 */
    bare?: boolean
  }>(),
  { shape: 'poster', max: 480 },
)

const img = ref<HTMLImageElement | null>(null)
const loaded = ref(false)
const failed = ref(false)
const fallback = computed(() => !props.src || failed.value)
const set = computed(() => (props.src ? imageSet(props.src, props.max) : undefined))
const url = computed(() => (props.src ? sized(props.src, props.max) : undefined))
const width = computed(() => props.sizes ?? DEFAULT_SIZES[props.shape])

watch(
  () => props.src,
  () => {
    loaded.value = false
    failed.value = false
  },
)

// 图片已在缓存里时，load 事件可能早于监听绑定就触发了（包括首次挂载与从无图切到有图）。
watch(img, (el) => {
  if (el?.complete && el.naturalWidth > 0) loaded.value = true
})
</script>

<template>
  <!-- 加载中显示骨架扫光；加载完成后淡入；没有图或加载失败时显示带标题的占位图。 -->
  <div class="ph" :class="[shape === 'fill' ? '' : shape, { loaded, fallback }]">
    <img
      v-if="!fallback"
      ref="img"
      :src="url"
      :srcset="set"
      :sizes="set ? width : undefined"
      alt=""
      :loading="eager ? 'eager' : 'lazy'"
      decoding="async"
      @load="loaded = true"
      @error="failed = true"
    />
    <div v-else class="noart" :class="{ wide: shape !== 'poster' }">
      <template v-if="!bare">
        <Icon name="sail" :size="40" />
        <b>
          {{ title }}
          <small v-if="sub !== undefined && sub !== ''">{{ sub }}</small>
        </b>
      </template>
    </div>
  </div>
</template>

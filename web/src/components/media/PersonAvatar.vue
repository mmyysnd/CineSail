<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { nameHue, personInitial } from '@/utils/format'
import { imageSet, sized } from '@/utils/image'

const props = withDefaults(
  defineProps<{
    name: string
    /** 头像图片地址；没有时显示从姓名里取的字。 */
    src?: string
    /** 直径，像素。 */
    size?: number
  }>(),
  { size: 44 },
)

const img = ref<HTMLImageElement | null>(null)
const loaded = ref(false)
const failed = ref(false)
const hue = computed(() => nameHue(props.name))
// 按两倍像素密度取图，够用又不浪费。
const url = computed(() => (props.src ? sized(props.src, 320) : undefined))
const set = computed(() => (props.src ? imageSet(props.src, 320) : undefined))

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
  <!-- 名字里的字和底色一直在；照片加载完成后盖在上面淡入，加载失败就停在字上。 -->
  <span class="pa" :class="{ loaded }" :style="{ '--h': hue, '--sz': `${size}px` }" aria-hidden="true">
    {{ personInitial(name) }}
    <img
      v-if="url && !failed"
      ref="img"
      :src="url"
      :srcset="set"
      :sizes="set ? `${size}px` : undefined"
      alt=""
      loading="lazy"
      decoding="async"
      @load="loaded = true"
      @error="failed = true"
    />
  </span>
</template>

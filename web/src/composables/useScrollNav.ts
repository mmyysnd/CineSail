import { onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue'

/**
 * 导航栏随滚动的两种状态：
 * solid —— 显示毛玻璃底。菜单展开、滚过 24px、或页面顶部不是大图时为真。
 * away  —— 窄屏下向下滚动时收起、向上滚动时回来（样式只在 820px 以下生效）。靠近页面顶部时始终显示。
 */
export function useScrollNav(overImage: Ref<boolean>, menuOpen: Ref<boolean>) {
  const solid = ref(true)
  const away = ref(false)
  let lastY = 0

  function update() {
    const y = window.scrollY
    solid.value = menuOpen.value || y > 24 || !overImage.value
    if (menuOpen.value || y < 120) away.value = false
    else if (y > lastY + 6) away.value = true
    else if (y < lastY - 6) away.value = false
    lastY = y
  }

  onMounted(() => {
    window.addEventListener('scroll', update, { passive: true })
    update()
  })
  onBeforeUnmount(() => window.removeEventListener('scroll', update))
  watch([overImage, menuOpen], update)

  return { solid, away }
}

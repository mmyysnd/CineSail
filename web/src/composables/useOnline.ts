import { onBeforeUnmount, onMounted, ref } from 'vue'

/** 浏览器当前是否联网。 */
export function useOnline() {
  const online = ref(typeof navigator === 'undefined' ? true : navigator.onLine)
  const sync = () => {
    online.value = navigator.onLine
  }
  onMounted(() => {
    sync()
    window.addEventListener('online', sync)
    window.addEventListener('offline', sync)
  })
  onBeforeUnmount(() => {
    window.removeEventListener('online', sync)
    window.removeEventListener('offline', sync)
  })
  return online
}

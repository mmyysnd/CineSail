import { onBeforeUnmount, ref, shallowRef } from 'vue'

/** 每次重试取消上一次请求，离开页面时同时取消，避免旧响应覆盖新状态。 */
export function useAsync<T>(fn: (signal: AbortSignal) => Promise<T>) {
  const data = shallowRef<T>()
  const loading = ref(false)
  const error = shallowRef<unknown>(null)
  let controller: AbortController | undefined
  async function reload() {
    controller?.abort()
    const current = new AbortController()
    controller = current
    loading.value = true
    error.value = null
    try {
      const result = await fn(current.signal)
      if (controller === current && !current.signal.aborted) data.value = result
    } catch (reason) {
      if (!current.signal.aborted) error.value = reason
    } finally {
      if (controller === current) loading.value = false
    }
  }
  onBeforeUnmount(() => controller?.abort())
  return { data, loading, error, reload }
}

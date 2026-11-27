export function watchForSource(
  probe: (signal: AbortSignal) => Promise<boolean>,
  recovered: () => void,
  failed: (error: unknown) => boolean,
): () => void {
  const controller = new AbortController()
  let delay = 5000
  let timer = setTimeout(check, delay)

  async function check() {
    try {
      const ready = await probe(controller.signal)
      if (controller.signal.aborted) return
      if (ready) return recovered()
    } catch (error) {
      if (controller.signal.aborted || failed(error)) return
    }
    delay = Math.min(delay * 2, 30000)
    timer = setTimeout(check, delay)
  }

  return () => {
    controller.abort()
    clearTimeout(timer)
  }
}

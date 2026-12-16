export function mountCaptions(
  video: HTMLVideoElement,
  layer: HTMLElement,
  url: string,
  offset: number,
  onLoad: (ok: boolean) => void,
) {
  const controller = new AbortController()
  const { signal } = controller
  const element = document.createElement('track')
  const original = new WeakMap<VTTCue, [number, number]>()
  let objectURL: string | undefined
  let seconds = offset

  function render() {
    const cues = Array.from(element.track.activeCues ?? []) as VTTCue[]
    layer.replaceChildren(
      ...cues.map((cue) => {
        const line = document.createElement('div')
        line.textContent = cue.getCueAsHTML().textContent
        return line
      }),
    )
  }

  function setOffset(value: number) {
    seconds = value
    for (const cue of Array.from(element.track.cues ?? []) as VTTCue[]) {
      if (!original.has(cue)) original.set(cue, [cue.startTime, cue.endTime])
      const [start, end] = original.get(cue)!
      cue.startTime = Math.max(0, start + value)
      cue.endTime = Math.max(0, end + value)
    }
    render()
  }

  element.kind = 'subtitles'
  element.addEventListener(
    'load',
    () => {
      setOffset(seconds)
      onLoad(true)
    },
    { signal },
  )
  element.addEventListener('error', () => onLoad(false), { signal })
  element.track.addEventListener('cuechange', render, { signal })
  const safari = video as HTMLVideoElement & {
    webkitDisplayingFullscreen?: boolean
    webkitPresentationMode?: string
  }
  let native = !!safari.webkitDisplayingFullscreen || safari.webkitPresentationMode === 'picture-in-picture'
  function nativeCaptions(show: boolean) {
    native = show
    element.track.mode = native ? 'showing' : 'hidden'
  }
  video.addEventListener('webkitbeginfullscreen', () => nativeCaptions(true), { signal })
  video.addEventListener('webkitendfullscreen', () => nativeCaptions(false), { signal })
  video.addEventListener('enterpictureinpicture', () => nativeCaptions(true), { signal })
  video.addEventListener('leavepictureinpicture', () => nativeCaptions(false), { signal })
  video.addEventListener(
    'webkitpresentationmodechanged',
    () =>
      nativeCaptions(
        safari.webkitPresentationMode === 'picture-in-picture' ||
          safari.webkitPresentationMode === 'fullscreen',
      ),
    { signal },
  )
  void fetch(url, { credentials: 'same-origin', signal })
    .then(async (response) => {
      if (!response.ok) throw new Error('subtitle')
      const text = await response.text()
      if (signal.aborted) return
      if (!/^\uFEFF?WEBVTT\b/.test(text)) throw new Error('subtitle')
      objectURL = URL.createObjectURL(new Blob([text], { type: 'text/vtt' }))
      element.src = objectURL
      video.appendChild(element)
      nativeCaptions(native || document.pictureInPictureElement === video)
    })
    .catch(() => {
      if (!signal.aborted) onLoad(false)
    })
  return {
    setOffset,
    close() {
      controller.abort()
      element.track.mode = 'disabled'
      element.remove()
      layer.replaceChildren()
      if (objectURL) URL.revokeObjectURL(objectURL)
    },
  }
}

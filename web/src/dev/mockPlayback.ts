// 模拟播放：只在开发时存在。片源是浏览器现场录下的一小段画面，足够看播放器的各层界面。
let clip: Promise<string> | undefined

/** 录一段几秒钟的画面，给出它的地址。只录一次。 */
export function mockClip(): Promise<string> {
  clip ??= new Promise<string>((resolve, reject) => {
    const canvas = document.createElement('canvas')
    canvas.width = 640
    canvas.height = 360
    const pen = canvas.getContext('2d')
    if (!pen || typeof MediaRecorder !== 'function') return reject(new Error('no recorder'))
    const recorder = new MediaRecorder(canvas.captureStream(24), { mimeType: 'video/webm' })
    const parts: Blob[] = []
    let frame = 0
    const paint = () => {
      const tone = pen.createLinearGradient(0, 0, canvas.width, canvas.height)
      tone.addColorStop(0, `hsl(${(210 + frame * 2) % 360} 45% 22%)`)
      tone.addColorStop(1, `hsl(${(260 + frame * 2) % 360} 50% 12%)`)
      pen.fillStyle = tone
      pen.fillRect(0, 0, canvas.width, canvas.height)
      pen.fillStyle = 'hsl(36 78% 74%)'
      pen.beginPath()
      pen.arc(80 + ((frame * 6) % 480), 180, 26, 0, Math.PI * 2)
      pen.fill()
      frame++
    }
    paint()
    const timer = window.setInterval(paint, 40)
    recorder.ondataavailable = (event) => parts.push(event.data)
    recorder.onstop = () => {
      window.clearInterval(timer)
      resolve(URL.createObjectURL(new Blob(parts, { type: 'video/webm' })))
    }
    recorder.onerror = () => reject(new Error('record failed'))
    recorder.start()
    window.setTimeout(() => recorder.stop(), 3000)
  })
  return clip
}

/** 一条现成的中文字幕。 */
export function mockSubtitle(): string {
  const text =
    'WEBVTT\n\n00:00:00.000 --> 00:00:02.000\n风从海上来\n\n00:00:02.000 --> 00:00:04.000\n我们该启程了\n'
  return URL.createObjectURL(new Blob([text], { type: 'text/vtt' }))
}

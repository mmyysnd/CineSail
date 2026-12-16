import { defineStore } from 'pinia'
import { reactive, watch } from 'vue'
import { readPref, writePref } from '@/utils/storage'

/** 点播的快进、快退步长，统一以秒存储。 */
export const SEEK_STEPS = [5, 10, 15, 30, 60, 300] as const
export type SeekStep = (typeof SEEK_STEPS)[number]

/** 播放器记在本机的偏好。只是偏好，不含任何账户信息。 */
export interface PlayerPrefs {
  volume: number
  muted: boolean
  rate: number
  seekStep: SeekStep
  /** 字幕语言；off 表示默认不开字幕，空表示没有选过。 */
  subtitleLang: string
  audioLang: string
  quality: string
}

const STORE_KEY = 'cs_player'

/** 读出保存的偏好；内容不对的项目退回默认值。 */
export function parsePrefs(raw: string | null): PlayerPrefs {
  const prefs: PlayerPrefs = {
    volume: 0.7,
    muted: false,
    rate: 1,
    seekStep: 10,
    subtitleLang: '',
    audioLang: '',
    quality: '',
  }
  if (!raw) return prefs
  try {
    const saved = JSON.parse(raw) as Partial<Record<keyof PlayerPrefs, unknown>>
    if (typeof saved.volume === 'number' && saved.volume >= 0 && saved.volume <= 1)
      prefs.volume = saved.volume
    if (typeof saved.muted === 'boolean') prefs.muted = saved.muted
    if (typeof saved.rate === 'number' && saved.rate >= 0.25 && saved.rate <= 4) prefs.rate = saved.rate
    prefs.seekStep = SEEK_STEPS.find((step) => step === saved.seekStep) ?? prefs.seekStep
    if (typeof saved.subtitleLang === 'string') prefs.subtitleLang = saved.subtitleLang.slice(0, 16)
    if (typeof saved.audioLang === 'string') prefs.audioLang = saved.audioLang.slice(0, 16)
    if (
      typeof saved.quality === 'string' &&
      ['auto', 'original', '1080p', '720p', '480p'].includes(saved.quality)
    )
      prefs.quality = saved.quality
  } catch {
    // 存的内容读不出来：用默认值。
  }
  return prefs
}

export const usePrefsStore = defineStore('prefs', () => {
  const player = reactive(parsePrefs(readPref(STORE_KEY)))
  watch(player, (now) => writePref(STORE_KEY, JSON.stringify(now)), { deep: true })
  return { player }
})

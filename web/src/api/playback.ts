import type { PlaybackInfo, PlaybackProgress, PlaybackStart, PlaybackSwitch } from './types'
import { post, request } from './client'

export function startPlayback(body: PlaybackStart, signal?: AbortSignal): Promise<PlaybackInfo> {
  return post<PlaybackInfo>('/api/playback/start', body, signal)
}

export function switchPlayback(
  sessionId: string,
  body: PlaybackSwitch,
  signal?: AbortSignal,
): Promise<PlaybackInfo> {
  return post<PlaybackInfo>(`/api/playback/${sessionId}/switch`, body, signal)
}

export function streamStatus(sessionId: string): Promise<{ error?: string }> {
  return request(`/api/stream/${sessionId}/status`)
}

export function localSourceStatus(
  itemId: number,
  versionId: number | undefined,
  signal: AbortSignal,
): Promise<{ ready: boolean }> {
  const query = versionId ? `?versionId=${versionId}` : ''
  return request(`/api/items/${itemId}/source-status${query}`, { signal })
}

export function reportProgress(sessionId: string, body: PlaybackProgress): Promise<void> {
  return post<void>(`/api/playback/${sessionId}/progress`, body)
}

/**
 * 结束播放。离开页面时浏览器不等普通请求发完，所以用 sendBeacon：它不能带自定义请求头，
 * 内容类型是 text/plain，服务端对这两个地址单独放行（仍核对会话归属）。
 */
export function stopPlayback(sessionId: string, positionMs: number): void {
  const url = `/api/playback/${sessionId}/stop`
  try {
    if (navigator.sendBeacon?.(url, JSON.stringify({ positionMs }))) return
  } catch {
    // 退回普通请求。
  }
  void post<void>(url, { positionMs }).catch(() => undefined)
}

/** 页面被切到后台那一刻的进度上报（播放会话还在）。 */
export function beaconProgress(sessionId: string, body: PlaybackProgress): void {
  try {
    navigator.sendBeacon?.(`/api/playback/${sessionId}/progress`, JSON.stringify(body))
  } catch {
    // 发不出去不要紧：下一次心跳会补上。
  }
}

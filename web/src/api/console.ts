import type {
  ConsoleLive,
  ConsoleOverview,
  DirectoryListing,
  Library,
  LibraryInput,
  LibraryList,
  LibraryScanState,
  PathCheck,
  TaskName,
  TaskState,
} from './types'
import { post, request } from './client'

export function fetchOverview(signal?: AbortSignal): Promise<ConsoleOverview> {
  return request<ConsoleOverview>('/api/console/overview', { signal })
}

/** 概览的实时部分。请求它的同时也让服务器继续采样系统状态。 */
export function fetchLive(signal?: AbortSignal): Promise<ConsoleLive> {
  return request<ConsoleLive>('/api/console/overview/live', { signal })
}

export function endPlayback(sessionId: string): Promise<void> {
  return request<void>(`/api/console/playback/${encodeURIComponent(sessionId)}`, { method: 'DELETE' })
}

export function runTask(name: TaskName): Promise<TaskState> {
  return request<TaskState>(`/api/console/tasks/${name}/run`, { method: 'POST' })
}

export function fetchLibraries(signal?: AbortSignal): Promise<LibraryList> {
  return request<LibraryList>('/api/console/libraries', { signal })
}

export function createLibrary(input: LibraryInput): Promise<Library> {
  return post<Library>('/api/console/libraries', input)
}

export function updateLibrary(id: number, input: LibraryInput): Promise<Library> {
  return request<Library>(`/api/console/libraries/${id}`, { method: 'PUT', body: JSON.stringify(input) })
}

export function removeLibrary(id: number): Promise<void> {
  return request<void>(`/api/console/libraries/${id}`, { method: 'DELETE' })
}

export function orderLibraries(ids: number[]): Promise<void> {
  return request<void>('/api/console/libraries/order', { method: 'PUT', body: JSON.stringify({ ids }) })
}

/** 触发一个分类的扫描；full 为真时忽略缓存，重新读取全部信息。重复触发会合并，不报错。 */
export function scanLibrary(id: number, full = false): Promise<LibraryScanState> {
  return post<LibraryScanState>(`/api/console/libraries/${id}/scan`, { full })
}

export function fetchScanState(id: number, signal?: AbortSignal): Promise<LibraryScanState> {
  return request<LibraryScanState>(`/api/console/libraries/${id}/scan`, { signal })
}

export function scanAll(): Promise<void> {
  return post<void>('/api/console/scan', {})
}

/** 浏览服务器上的文件夹（只列出子文件夹）。 */
export function browseFolders(path: string, signal?: AbortSignal): Promise<DirectoryListing> {
  return request<DirectoryListing>(`/api/console/fs?path=${encodeURIComponent(path)}`, { signal })
}

export function checkFolder(path: string): Promise<PathCheck> {
  return post<PathCheck>('/api/console/fs/check', { path })
}

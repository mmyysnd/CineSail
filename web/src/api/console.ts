import type {
  AboutInfo,
  Account,
  AccountInput,
  AccountList,
  AccountPatch,
  BackupList,
  ConsoleLive,
  ConsoleOverview,
  DirectoryListing,
  GuestState,
  Library,
  LibraryInput,
  LibraryList,
  LibraryScanState,
  PathCheck,
  SettingsState,
  SettingValues,
  TaskName,
  TaskState,
  UpdateResult,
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

// ── 用户与访客

export function fetchUsers(signal?: AbortSignal): Promise<AccountList> {
  return request<AccountList>('/api/console/users', { signal })
}

export function createUser(input: AccountInput): Promise<Account> {
  return post<Account>('/api/console/users', input)
}

export function updateUser(id: number, patch: AccountPatch): Promise<Account> {
  return request<Account>(`/api/console/users/${id}`, { method: 'PUT', body: JSON.stringify(patch) })
}

export function removeUser(id: number): Promise<void> {
  return request<void>(`/api/console/users/${id}`, { method: 'DELETE' })
}

/** 生成临时密码。密码只在这一次响应里出现，服务器不会再给第二次。 */
export function resetUserPassword(id: number): Promise<{ password: string }> {
  return request<{ password: string }>(`/api/console/users/${id}/reset-password`, { method: 'POST' })
}

export function fetchGuest(signal?: AbortSignal): Promise<GuestState> {
  return request<GuestState>('/api/console/guest', { signal })
}

export function updateGuest(patch: Partial<GuestState>): Promise<GuestState> {
  return request<GuestState>('/api/console/guest', { method: 'PUT', body: JSON.stringify(patch) })
}

// ── 设置

export function fetchSettings(signal?: AbortSignal): Promise<SettingsState> {
  return request<SettingsState>('/api/console/settings', { signal })
}

/** 保存一组设置：要么全部生效，要么一项都不改。 */
export function saveSettings(values: Partial<SettingValues>): Promise<SettingsState> {
  return request<SettingsState>('/api/console/settings', { method: 'PATCH', body: JSON.stringify(values) })
}

export function fetchAbout(signal?: AbortSignal): Promise<AboutInfo> {
  return request<AboutInfo>('/api/console/about', { signal })
}

/** 检查更新。整个网站只有这一个操作会让服务器访问外部网络。 */
export function checkUpdate(): Promise<UpdateResult> {
  return request<UpdateResult>('/api/console/update-check', { method: 'POST' })
}

export function fetchBackups(signal?: AbortSignal): Promise<BackupList> {
  return request<BackupList>('/api/console/backups', { signal })
}

export function createBackup(): Promise<BackupList> {
  return request<BackupList>('/api/console/backups', { method: 'POST' })
}

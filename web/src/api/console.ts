import type {
  AboutInfo,
  Account,
  AccountInput,
  AccountList,
  AccountPatch,
  ActivityPage,
  BackupList,
  ConsoleLive,
  ConsoleOverview,
  GuestState,
  Library,
  LibraryInput,
  LibraryList,
  LibraryScanState,
  PathCheck,
  PluginFull,
  PluginInfo,
  PluginList,
  PluginValidation,
  SettingsState,
  SettingValues,
  TaskName,
  TaskState,
  UpdateResult,
} from './types'
import { ApiError, post, request } from './client'

function put<T>(path: string, body: unknown): Promise<T> {
  return request<T>(path, { method: 'PUT', body: JSON.stringify(body) })
}

function del(path: string): Promise<void> {
  return request<void>(path, { method: 'DELETE' })
}

export function fetchOverview(signal?: AbortSignal): Promise<ConsoleOverview> {
  return request<ConsoleOverview>('/api/console/overview', { signal })
}

/** 概览的实时部分。请求它的同时也让服务器继续采样系统状态。 */
export function fetchLive(signal?: AbortSignal): Promise<ConsoleLive> {
  return request<ConsoleLive>('/api/console/overview/live', { signal })
}

export function endPlayback(sessionId: string): Promise<void> {
  return del(`/api/console/playback/${encodeURIComponent(sessionId)}`)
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
  return put<Library>(`/api/console/libraries/${id}`, input)
}

export function removeLibrary(id: number): Promise<void> {
  return del(`/api/console/libraries/${id}`)
}

export function orderLibraries(ids: number[]): Promise<void> {
  return put<void>('/api/console/libraries/order', { ids })
}

/**
 * 触发一个分类的扫描。full 为真时是"重新读取全部信息"：忽略缓存重读每个文件，
 * 并清掉插件此前刮削的资料、海报与缓存，再按这个分类选用的插件重新刮削。重复触发会合并，不报错。
 */
export function scanLibrary(id: number, full = false): Promise<LibraryScanState> {
  return post<LibraryScanState>(`/api/console/libraries/${id}/scan`, { full })
}

export function scanAll(): Promise<void> {
  return post<void>('/api/console/scan', {})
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
  return put<Account>(`/api/console/users/${id}`, patch)
}

export function removeUser(id: number): Promise<void> {
  return del(`/api/console/users/${id}`)
}

/** 生成临时密码。密码只在这一次响应里出现，服务器不会再给第二次。 */
export function resetUserPassword(id: number): Promise<{ password: string }> {
  return request<{ password: string }>(`/api/console/users/${id}/reset-password`, { method: 'POST' })
}

export function fetchGuest(signal?: AbortSignal): Promise<GuestState> {
  return request<GuestState>('/api/console/guest', { signal })
}

export function updateGuest(patch: Partial<GuestState>): Promise<GuestState> {
  return put<GuestState>('/api/console/guest', patch)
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

// ── 活动

export function fetchActivity(offset: number, limit: number, signal?: AbortSignal): Promise<ActivityPage> {
  return request<ActivityPage>(`/api/console/activity?offset=${offset}&limit=${limit}`, { signal })
}

// ── 插件

function pluginPath(id: string, rest = ''): string {
  return `/api/console/plugins/${encodeURIComponent(id)}${rest}`
}

export function fetchPlugins(signal?: AbortSignal): Promise<PluginList> {
  return request<PluginList>('/api/console/plugins', { signal })
}

export function fetchPlugin(id: string, signal?: AbortSignal): Promise<PluginFull> {
  return request<PluginFull>(pluginPath(id), { signal })
}

/**
 * 上传一个插件包。同标识的插件已经装着时服务器回答 plugin_exists，确认后带 replace 再传一次。
 * 这里不走 request：文件要按表单发送，由浏览器自己写 Content-Type。
 */
export async function uploadPlugin(file: File, replace = false): Promise<PluginInfo> {
  const body = new FormData()
  body.append('file', file)
  let response: Response
  try {
    response = await fetch(`/api/console/plugins${replace ? '?replace=1' : ''}`, {
      method: 'POST',
      body,
      credentials: 'same-origin',
      headers: { 'X-Requested-With': 'CineSail' },
    })
  } catch {
    throw new ApiError('network')
  }
  if (!response.ok) {
    const failure = (await response.json().catch(() => null)) as {
      error?: { code?: string; message?: string; detail?: Record<string, unknown> }
    } | null
    const detail = { ...failure?.error?.detail }
    // 包为什么不能安装：原因是写给插件作者的一句英文，界面原样附在说明后面。
    if (failure?.error?.code === 'plugin_invalid') detail.reason = failure.error.message
    throw new ApiError(failure?.error?.code ?? 'internal', response.status, {}, detail)
  }
  return response.json() as Promise<PluginInfo>
}

export function setPluginEnabled(id: string, enabled: boolean): Promise<PluginInfo> {
  return put<PluginInfo>(pluginPath(id, '/enabled'), { enabled })
}

/** 保存配置。机密项传 null 表示不修改，传空字符串表示清除。校验没通过时不保存。 */
export function savePluginConfig(
  id: string,
  values: Record<string, unknown>,
): Promise<{ result: PluginValidation; plugin?: PluginFull }> {
  return put(pluginPath(id, '/config'), { values })
}

/** 用还没保存的值试一次。 */
export function testPluginConfig(id: string, values: Record<string, unknown>): Promise<PluginValidation> {
  return post<PluginValidation>(pluginPath(id, '/test'), { values })
}

export function runPluginTask(id: string, task: string): Promise<void> {
  return request<void>(pluginPath(id, `/tasks/${encodeURIComponent(task)}/run`), { method: 'POST' })
}

export function orderPlugins(ids: string[]): Promise<PluginList> {
  return put<PluginList>('/api/console/plugins/order', { ids })
}

export function removePlugin(id: string): Promise<void> {
  return del(pluginPath(id))
}

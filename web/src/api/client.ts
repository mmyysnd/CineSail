import { translate, t } from '@/i18n'

/** 服务端错误的稳定代码；message 只用于排查，不展示给使用者。 */
export class ApiError extends Error {
  constructor(
    public readonly code: string,
    public readonly status = 0,
    public readonly fields: Record<string, string> = {},
    public readonly detail: Record<string, unknown> = {},
    public readonly retryAfter = 0,
  ) {
    super(code)
  }
}

type ErrorListener = (error: ApiError, path: string) => void
let errorListener: ErrorListener | undefined

export function onApiError(listener: ErrorListener): void {
  errorListener = listener
}

export function errorText(error: unknown): string {
  const key = `errors.${error instanceof ApiError ? error.code : 'internal'}`
  const text = translate(key)
  return text === key ? t('errors.internal') : text
}

/** Cookie 身份凭据始终由浏览器管理，前端不读取、不存储令牌。 */
export async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
  const method = (options.method ?? 'GET').toUpperCase()
  const repeatable =
    ['GET', 'HEAD', 'PUT', 'DELETE', 'PATCH'].includes(method) &&
    (!options.body || typeof options.body === 'string')
  return send<T>(path, options, repeatable)
}

async function send<T>(path: string, options: RequestInit, retry: boolean): Promise<T> {
  let response: Response
  try {
    response = await fetch(path, {
      ...options,
      credentials: 'same-origin',
      headers: {
        'X-Requested-With': 'CineSail',
        ...(options.body ? { 'Content-Type': 'application/json' } : {}),
        ...options.headers,
      },
    })
  } catch (error) {
    if (error instanceof Error && error.name === 'AbortError') throw error
    throw new ApiError('network')
  }
  if (!response.ok) {
    const body = (await response.json().catch(() => null)) as {
      error?: { code?: string; fields?: Record<string, string>; detail?: Record<string, unknown> }
    } | null
    const error = new ApiError(
      body?.error?.code ?? 'internal',
      response.status,
      body?.error?.fields,
      body?.error?.detail,
      Number(response.headers.get('Retry-After')) || 0,
    )
    if (
      retry &&
      response.status === 503 &&
      error.code === 'busy' &&
      error.detail.reason === 'database_busy' &&
      !options.signal?.aborted
    ) {
      return send<T>(path, options, false)
    }
    // 输入错误不触发全局登出，避免把登录失败当作会话过期。
    // 后台接口返回"无权执行"说明这个账户已经不是管理员了，同样交给全局处理。
    if (
      error.code === 'unauthorized' ||
      error.code === 'account_disabled' ||
      error.detail.reason === 'must_change_password' ||
      (error.code === 'forbidden' && path.startsWith('/api/console/'))
    ) {
      errorListener?.(error, path)
    }
    throw error
  }
  if (response.status === 204) return undefined as T
  return response.json() as Promise<T>
}

export function post<T>(path: string, body: unknown, signal?: AbortSignal): Promise<T> {
  return request<T>(path, { method: 'POST', body: JSON.stringify(body), signal })
}

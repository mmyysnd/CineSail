import { t } from '@/i18n'

/** 拒绝协议相对地址、反斜线与控制字符，只允许本网站中的路径。 */
export function safeNext(raw: unknown): string {
  if (
    typeof raw !== 'string' ||
    !raw.startsWith('/') ||
    raw.startsWith('//') ||
    /[\\\u0000-\u001f\u007f]/.test(raw)
  )
    return '/'
  let decoded: string
  try {
    decoded = decodeURIComponent(raw)
  } catch {
    return '/'
  }
  if (decoded.startsWith('//') || /[\\\u0000-\u001f\u007f]/.test(decoded)) return '/'
  if (/^\/(?:login|register|setup)(?:[/?#]|$)/.test(raw)) return '/'
  return raw
}

export function passwordStrength(password: string): number {
  let score = 0
  if ([...password].length >= 8) score++
  if (/[A-Z]/.test(password) && /[a-z]/.test(password)) score++
  if (/\d/.test(password)) score++
  if (/[^\w]/.test(password) || [...password].length >= 14) score++
  return score
}

export function usernameError(value: string): string {
  return /^[A-Za-z0-9._-]{3,32}$/.test(value.trim()) ? '' : t('fields.username')
}

export function passwordError(value: string): string {
  const length = [...value].length
  return length >= 8 && length <= 128 ? '' : t('fields.password')
}

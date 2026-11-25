import { ApiError, errorText } from '@/api/client'
import { saveFavorite, savePlayed } from '@/api/me'
import type { UserState } from '@/api/types'
import { toast } from '@/components/base/toast'
import { t } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useHomeStore } from '@/stores/home'

/** 带有个人状态的条目；必须是响应式对象，界面才会跟着变。 */
interface Stateful {
  id: number
  user?: UserState
}

// 同一个条目的请求还没回来时，再点一次不重复提交。
const busy = new Set<string>()

/** 登录过期由全局统一处理并提示，这里不再重复提示。 */
function report(error: unknown): void {
  if (error instanceof ApiError && (error.code === 'unauthorized' || error.code === 'account_disabled'))
    return
  toast(errorText(error), 'warn')
}

/** 收藏与已看：先改界面再提交（乐观更新），失败时改回去并提示。 */
export function useItemActions() {
  const auth = useAuthStore()
  const home = useHomeStore()

  /** 返回 true 表示已经提交成功。 */
  async function change(
    item: Stateful,
    field: 'favorite' | 'played',
    value: boolean,
    save: (id: number, value: boolean) => Promise<void>,
  ): Promise<boolean> {
    const key = `${field}:${item.id}`
    if (!item.user || busy.has(key)) return false
    busy.add(key)
    const before = item.user[field]
    item.user[field] = value
    home.patch(item.id, { [field]: value })
    try {
      await save(item.id, value)
      return true
    } catch (error) {
      item.user[field] = before
      home.patch(item.id, { [field]: before })
      report(error)
      return false
    } finally {
      busy.delete(key)
    }
  }

  /** 切换收藏。按钮只给登录的人看；万一登录状态已经没了（比如刚过期），提示先登录。 */
  async function toggleFavorite(item: Stateful): Promise<void> {
    if (!auth.user || !item.user) {
      toast(t('toast.needLogin'), 'user')
      return
    }
    const value = !item.user.favorite
    if (await change(item, 'favorite', value, saveFavorite)) {
      toast(t(value ? 'toast.faved' : 'toast.unfaved'), 'heart')
    }
  }

  /** 切换已看。返回提交后的状态；没有变化时返回 null。 */
  async function togglePlayed(item: Stateful): Promise<boolean | null> {
    if (!auth.user || !item.user) return null
    const value = !item.user.played
    if (!(await change(item, 'played', value, savePlayed))) return null
    toast(t(value ? 'toast.seen' : 'toast.unseen'))
    return value
  }

  return { toggleFavorite, togglePlayed }
}

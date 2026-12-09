import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import type { SessionUser } from '@/api/types'
import { toast } from '@/components/base/toast'
import { t } from '@/i18n'
import { errorText, post } from '@/api/client'
import { useSiteStore } from './site'

/** 当前登录的用户。登录状态本身只存在于服务端的会话里，这里只是界面用的一份副本。 */
export const useAuthStore = defineStore('auth', () => {
  const user = ref<SessionUser | null>(null)
  const isAdmin = computed(() => user.value?.role === 'admin')
  const signingOut = ref(false)

  /** 清掉本地的用户状态与可见分类，退回访客权限。 */
  function clearSession() {
    user.value = null
    const site = useSiteStore()
    site.canBrowse = site.access.guest
    site.libraries = []
  }

  /** 退出登录：清掉界面上的用户状态并给出提示。 */
  async function signOut(): Promise<boolean> {
    if (signingOut.value) return false
    signingOut.value = true
    try {
      await post<void>('/api/auth/logout', {})
      clearSession()
      await useSiteStore().load(true)
      toast(t('toast.bye'))
      return true
    } catch (error) {
      toast(errorText(error), 'warn')
      return false
    } finally {
      signingOut.value = false
    }
  }

  return { user, isAdmin, signingOut, clearSession, signOut }
})

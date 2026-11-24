import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import type { SessionUser } from '@/api/types'
import { toast } from '@/components/base/toast'
import { t } from '@/i18n'

/** 当前登录的用户。登录状态本身只存在于服务端的会话里，这里只是界面用的一份副本。 */
export const useAuthStore = defineStore('auth', () => {
  const user = ref<SessionUser | null>(null)
  const isAdmin = computed(() => user.value?.role === 'admin')

  /** 退出登录：清掉界面上的用户状态并给出提示。 */
  function signOut() {
    user.value = null
    toast(t('toast.bye'))
  }

  return { user, isAdmin, signOut }
})

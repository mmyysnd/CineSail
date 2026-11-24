<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { useRouter } from 'vue-router'
import Btn from '@/components/base/Btn.vue'
import MenuItem from '@/components/base/MenuItem.vue'
import Popover from '@/components/base/Popover.vue'
import { t } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useSiteStore } from '@/stores/site'
import { handle, initial } from '@/utils/format'

const auth = useAuthStore()
const { user } = storeToRefs(auth)
const site = useSiteStore()
const router = useRouter()
async function signOut() {
  if (await auth.signOut()) await router.replace(site.access.guest ? '/' : '/login')
}
</script>

<template>
  <Popover v-if="user" :label="t('nav.account')">
    <template #trigger="{ attrs }">
      <button
        type="button"
        class="avatar"
        :aria-label="t('nav.account')"
        :title="t('nav.account')"
        v-bind="attrs"
      >
        {{ initial(user.displayName) }}
      </button>
    </template>
    <div class="menu-head">
      <b>{{ user.displayName }}</b>
      <span>{{ handle(user.username) }}</span>
    </div>
    <div class="menu-sep" role="separator" />
    <MenuItem v-if="site.features.personal" icon="heart" to="/me/favorites">{{ t('me.favs') }}</MenuItem>
    <MenuItem v-if="site.features.personal" icon="clock" to="/me/history">{{ t('me.history') }}</MenuItem>
    <MenuItem icon="key" to="/me/password">{{ t('nav.changePassword') }}</MenuItem>
    <div class="menu-sep" role="separator" />
    <MenuItem icon="logout" :disabled="auth.signingOut" @click="signOut">{{ t('nav.logout') }}</MenuItem>
  </Popover>
  <div v-else class="pop">
    <Btn size="sm" class="nav-login" to="/login">{{ t('nav.login') }}</Btn>
  </div>
</template>

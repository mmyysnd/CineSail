<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { ApiError, errorText, post } from '@/api/client'
import type { SessionUser } from '@/api/types'
import Banner from '@/components/base/Banner.vue'
import Btn from '@/components/base/Btn.vue'
import Field from '@/components/base/Field.vue'
import Icon from '@/components/base/Icon.vue'
import Logo from '@/components/base/Logo.vue'
import TextInput from '@/components/base/TextInput.vue'
import { toast } from '@/components/base/toast'
import LangMenu from '@/components/shell/LangMenu.vue'
import ThemeToggle from '@/components/shell/ThemeToggle.vue'
import { t, tn } from '@/i18n'
import { consoleNext } from '@/router'
import { useAuthStore } from '@/stores/auth'
import { useSiteStore } from '@/stores/site'

const route = useRoute()
const router = useRouter()
const site = useSiteStore()
const auth = useAuthStore()

const values = reactive({ username: '', password: '' })
const fields = reactive<{ username?: string; password?: string }>({})
const form = ref<HTMLFormElement | null>(null)
const busy = ref(false)
const error = ref('')
const controller = new AbortController()

// 已经登录、但不是管理员：说明原因，请对方换一个账户。
const outsider = computed(() => (auth.user && auth.user.role !== 'admin' ? auth.user : null))

onMounted(() => document.documentElement.classList.add('in-console'))
onBeforeUnmount(() => {
  controller.abort()
  document.documentElement.classList.remove('in-console')
})

async function submit() {
  if (busy.value) return
  fields.username = values.username.trim() ? '' : t('fields.required')
  fields.password = values.password ? '' : t('fields.required')
  if (fields.username || fields.password) {
    await nextTick()
    form.value?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
    return
  }
  error.value = ''
  busy.value = true
  try {
    // 控制台登录不提供"保持登录"：关掉浏览器后需要重新登录。
    const result = await post<{ user: SessionUser }>(
      '/api/auth/login',
      { username: values.username.trim(), password: values.password, remember: false },
      controller.signal,
    )
    auth.user = result.user
    values.password = ''
    if (!(await site.load(true))) {
      error.value = t('account.refreshFailed')
      return
    }
    if (auth.user?.role !== 'admin') return
    toast(t('toast.welcome', { n: auth.user.displayName }))
    await router.replace(auth.user.mustChangePassword ? '/me/password' : consoleNext(route.query.next))
  } catch (reason) {
    if (controller.signal.aborted) return
    error.value = errorText(reason)
    if (reason instanceof ApiError && reason.retryAfter)
      error.value = tn('errors.wait', Math.ceil(reason.retryAfter / 60))
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="c-login">
    <div class="c-login-top"><LangMenu /><ThemeToggle /></div>
    <form ref="form" class="c-login-card" novalidate @submit.prevent="submit">
      <Logo :size="30" />
      <h1>{{ t('c.login.title') }}</h1>
      <p>{{ t('c.login.sub') }}</p>
      <Banner v-if="error" tone="bad">{{ error }}</Banner>
      <Banner v-else-if="outsider" tone="warn">{{
        t('c.login.notAdmin', { name: outsider.displayName })
      }}</Banner>
      <Field v-slot="attrs" :label="t('f.username')" :error="fields.username">
        <TextInput
          v-model="values.username"
          v-bind="attrs"
          autocomplete="username"
          autocapitalize="none"
          maxlength="32"
          :disabled="busy"
          @input="fields.username = ''"
        />
      </Field>
      <Field v-slot="attrs" :label="t('f.password')" :error="fields.password">
        <TextInput
          v-model="values.password"
          v-bind="attrs"
          type="password"
          autocomplete="current-password"
          maxlength="256"
          :disabled="busy"
          @input="fields.password = ''"
        />
      </Field>
      <Btn type="submit" variant="solid" size="lg" block :busy="busy">{{ t('c.login.submit') }}</Btn>
      <RouterLink class="auth-alt" to="/">{{ t('c.backToSite') }}<Icon name="chevR" :size="15" /></RouterLink>
    </form>
  </div>
</template>

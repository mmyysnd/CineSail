<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { ApiError, errorText, post } from '@/api/client'
import type { SessionUser } from '@/api/types'
import Banner from '@/components/base/Banner.vue'
import Btn from '@/components/base/Btn.vue'
import Field from '@/components/base/Field.vue'
import Icon from '@/components/base/Icon.vue'
import TextInput from '@/components/base/TextInput.vue'
import { toast } from '@/components/base/toast'
import { t } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useSiteStore } from '@/stores/site'
import { passwordError, safeNext, usernameError } from '@/utils/account'
import AuthFrame from './AuthFrame.vue'
import PasswordMeter from './PasswordMeter.vue'

const props = defineProps<{ mode: 'login' | 'register' | 'password' }>()
const route = useRoute()
const router = useRouter()
const site = useSiteStore()
const auth = useAuthStore()
const values = reactive({
  username: '',
  displayName: '',
  password: '',
  confirm: '',
  current: '',
  remember: true,
})
const fields = reactive<Record<string, string>>({})
const busy = ref(false)
const error = ref('')
const operationDone = ref(false)
const controller = new AbortController()
onBeforeUnmount(() => controller.abort())
const title = computed(() =>
  props.mode === 'login'
    ? t('login.title')
    : props.mode === 'register'
      ? t('register.title')
      : t('nav.changePassword'),
)
const subtitle = computed(() =>
  props.mode === 'login'
    ? t('login.sub')
    : props.mode === 'register'
      ? t('register.sub')
      : auth.user?.mustChangePassword
        ? t('password.required')
        : t('password.sub'),
)

function validate(): boolean {
  Object.keys(fields).forEach((key) => delete fields[key])
  if (props.mode !== 'password') fields.username = usernameError(values.username)
  if (
    props.mode === 'register' &&
    (![...values.displayName.trim()].length || [...values.displayName.trim()].length > 40)
  )
    fields.displayName = t('fields.displayName')
  if (props.mode === 'password' && !values.current) fields.current = t('fields.required')
  fields.password =
    props.mode === 'login' ? (values.password ? '' : t('fields.required')) : passwordError(values.password)
  if (props.mode !== 'login' && values.confirm !== values.password) fields.confirm = t('fields.mismatch')
  return !Object.values(fields).some(Boolean)
}

async function submit() {
  if (busy.value || (!operationDone.value && !validate())) return
  error.value = ''
  busy.value = true
  try {
    if (!operationDone.value && props.mode === 'password') {
      await post<void>(
        '/api/auth/password',
        { current: values.current, next: values.password },
        controller.signal,
      )
      if (auth.user) auth.user.mustChangePassword = false
      toast(t('password.saved'))
    } else if (!operationDone.value) {
      const result = await post<{ user: SessionUser }>(
        `/api/auth/${props.mode}`,
        props.mode === 'login'
          ? { username: values.username.trim(), password: values.password, remember: values.remember }
          : {
              username: values.username.trim(),
              displayName: values.displayName.trim(),
              password: values.password,
            },
        controller.signal,
      )
      auth.user = result.user
      toast(t('toast.welcome', { n: result.user.displayName }))
    }
    operationDone.value = true
    values.password = ''
    values.confirm = ''
    values.current = ''
    // 刷新可见分类与访客开关，登录后的状态完全来自服务端。
    if (!(await site.load(true))) {
      error.value = t('account.refreshFailed')
      return
    }
    await router.replace(auth.user?.mustChangePassword ? '/me/password' : safeNext(route.query.next))
  } catch (reason) {
    if (controller.signal.aborted) return
    error.value = errorText(reason)
    if (reason instanceof ApiError) {
      for (const [key, code] of Object.entries(reason.fields)) {
        const target = key === 'next' ? 'password' : key
        fields[target] =
          code === 'too_short' || code === 'too_long'
            ? t('fields.password')
            : code === 'invalid' && key === 'username'
              ? t('fields.username')
              : errorText(reason)
      }
      if (reason.retryAfter) error.value = t('errors.wait', { n: Math.ceil(reason.retryAfter / 60) })
    }
  } finally {
    busy.value = false
  }
}

async function signOut() {
  if (await auth.signOut()) await router.replace('/login')
}
</script>

<template>
  <AuthFrame>
    <form class="auth-form" novalidate @submit.prevent="submit">
      <h1>{{ title }}</h1>
      <p>{{ subtitle }}</p>
      <Banner v-if="error" tone="bad">{{ error }}</Banner>
      <template v-if="mode !== 'password'">
        <Field
          v-slot="attrs"
          :label="t('f.username')"
          :error="fields.username"
          :hint="mode === 'register' ? t('fields.usernameHint') : undefined"
        >
          <TextInput
            v-model="values.username"
            v-bind="attrs"
            autocomplete="username"
            maxlength="32"
            :disabled="busy || operationDone"
          />
        </Field>
        <Field
          v-if="mode === 'register'"
          v-slot="attrs"
          :label="t('f.displayName')"
          :error="fields.displayName"
        >
          <TextInput
            v-model="values.displayName"
            v-bind="attrs"
            autocomplete="nickname"
            maxlength="40"
            :disabled="busy || operationDone"
          />
        </Field>
      </template>
      <Field v-else v-slot="attrs" :label="t('f.currentPassword')" :error="fields.current">
        <TextInput
          v-model="values.current"
          v-bind="attrs"
          type="password"
          autocomplete="current-password"
          maxlength="256"
          :disabled="busy || operationDone"
        />
      </Field>
      <div>
        <Field
          v-slot="attrs"
          :label="mode === 'password' ? t('f.newPassword') : t('f.password')"
          :error="fields.password"
        >
          <TextInput
            v-model="values.password"
            v-bind="attrs"
            type="password"
            :autocomplete="mode === 'login' ? 'current-password' : 'new-password'"
            :placeholder="mode === 'login' ? undefined : t('setup.pwPh')"
            maxlength="256"
            :disabled="busy || operationDone"
          />
        </Field>
        <PasswordMeter v-if="mode !== 'login'" :password="values.password" />
      </div>
      <Field v-if="mode !== 'login'" v-slot="attrs" :label="t('f.password2')" :error="fields.confirm">
        <TextInput
          v-model="values.confirm"
          v-bind="attrs"
          type="password"
          autocomplete="new-password"
          maxlength="256"
          :disabled="busy || operationDone"
        />
      </Field>
      <label v-if="mode === 'login'" class="check">
        <input v-model="values.remember" type="checkbox" :disabled="busy || operationDone" /><i
          ><Icon name="check" :size="13" /></i
        >{{ t('login.keep') }}
      </label>
      <Btn type="submit" variant="solid" size="lg" block :busy="busy">{{
        operationDone ? t('act.retry') : mode === 'password' ? t('act.save') : title
      }}</Btn>
      <template v-if="mode === 'login'">
        <RouterLink v-if="site.access.guest" class="auth-alt" :to="safeNext(route.query.next)"
          >{{ t('login.guest') }}<Icon name="chevR" :size="15"
        /></RouterLink>
        <RouterLink v-if="site.access.registration" class="auth-alt" to="/register">{{
          t('register.title')
        }}</RouterLink>
      </template>
      <RouterLink v-else-if="mode === 'register'" class="auth-alt" to="/login">{{
        t('register.signIn')
      }}</RouterLink>
      <template v-else>
        <Btn
          v-if="auth.user?.mustChangePassword"
          :busy="auth.signingOut"
          :disabled="busy || operationDone"
          @click="signOut"
          >{{ t('nav.logout') }}</Btn
        >
        <Btn v-else variant="ghost" to="/">{{ t('act.backHome') }}</Btn>
      </template>
    </form>
  </AuthFrame>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { ApiError, errorText, post } from '@/api/client'
import type { SessionUser } from '@/api/types'
import Banner from '@/components/base/Banner.vue'
import Btn from '@/components/base/Btn.vue'
import Field from '@/components/base/Field.vue'
import Icon from '@/components/base/Icon.vue'
import TextInput from '@/components/base/TextInput.vue'
import { toast } from '@/components/base/toast'
import { t, tn } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useSiteStore } from '@/stores/site'
import { passwordError, safeNext, usernameError } from '@/utils/account'
import AuthFrame from './AuthFrame.vue'
import PasswordField from './PasswordField.vue'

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
type FieldName = 'username' | 'displayName' | 'current' | 'password' | 'confirm'
const fieldNames: FieldName[] = ['username', 'displayName', 'current', 'password', 'confirm']
const fields = reactive<Partial<Record<FieldName, string>>>({})
const form = ref<HTMLFormElement | null>(null)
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

/** 某一项当前的出错原因；没有问题时为空。 */
function fieldError(name: FieldName): string {
  const { mode } = props
  if (name === 'username') {
    if (mode === 'password') return ''
    // 登录时只要求填了；用户名的格式规则只在注册时提示。
    if (mode === 'login') return values.username.trim() ? '' : t('fields.required')
    return usernameError(values.username)
  }
  if (name === 'displayName') {
    const length = [...values.displayName.trim()].length
    return mode !== 'register' || (length >= 1 && length <= 40) ? '' : t('fields.displayName')
  }
  if (name === 'current') return mode !== 'password' || values.current ? '' : t('fields.required')
  if (name === 'password')
    return mode === 'login' ? (values.password ? '' : t('fields.required')) : passwordError(values.password)
  return mode === 'login' || values.confirm === values.password ? '' : t('fields.mismatch')
}

/** 离开一项时就地检查；还没填的留到提交时再提示。 */
function touch(name: FieldName) {
  if (values[name]) fields[name] = fieldError(name)
  if (name === 'password' && values.confirm) fields.confirm = fieldError('confirm')
}
// 已经提示出错的一项，改对了就立刻收起提示。
for (const name of fieldNames)
  watch(
    () => values[name],
    () => {
      if (fields[name]) fields[name] = fieldError(name)
    },
  )

function validate(): boolean {
  for (const name of fieldNames) fields[name] = fieldError(name)
  return !Object.values(fields).some(Boolean)
}

/** 把焦点放到第一个出错的输入框上。 */
async function focusInvalid() {
  await nextTick()
  form.value?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
}

async function submit() {
  if (busy.value) return
  if (!operationDone.value && !validate()) {
    void focusInvalid()
    return
  }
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
      // 能对应到某一项的原因写在那一项下面，不再重复一条总的提示。
      if (reason.code === 'username_taken') fields.username = errorText(reason)
      for (const key of Object.keys(reason.fields)) {
        if (key === 'current') fields.current = t('fields.currentWrong')
        else if (key === 'username') fields.username = t('fields.username')
        else if (key === 'displayName') fields.displayName = t('fields.displayName')
        else if (key === 'password' || key === 'next') fields.password = t('fields.password')
      }
      if (Object.values(fields).some(Boolean)) {
        error.value = ''
        void focusInvalid()
      }
      if (reason.retryAfter) error.value = tn('errors.wait', Math.ceil(reason.retryAfter / 60))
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
    <form ref="form" class="auth-form" novalidate @submit.prevent="submit">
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
            autocapitalize="none"
            maxlength="32"
            :disabled="busy || operationDone"
            @blur="touch('username')"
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
            @blur="touch('displayName')"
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
      <Field v-if="mode === 'login'" v-slot="attrs" :label="t('f.password')" :error="fields.password">
        <TextInput
          v-model="values.password"
          v-bind="attrs"
          type="password"
          autocomplete="current-password"
          maxlength="256"
          :disabled="busy || operationDone"
        />
      </Field>
      <template v-else>
        <PasswordField
          v-model="values.password"
          :label="mode === 'password' ? t('f.newPassword') : t('f.password')"
          :error="fields.password"
          :disabled="busy || operationDone"
          @blur="touch('password')"
        />
        <Field v-slot="attrs" :label="t('f.password2')" :error="fields.confirm">
          <TextInput
            v-model="values.confirm"
            v-bind="attrs"
            type="password"
            autocomplete="new-password"
            :placeholder="t('setup.pw2Ph')"
            maxlength="256"
            :disabled="busy || operationDone"
            @blur="touch('confirm')"
          />
        </Field>
      </template>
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
      <!-- 临时密码必须先改掉：这时唯一的另一条路是退出登录。 -->
      <button
        v-else-if="auth.user?.mustChangePassword"
        type="button"
        class="auth-alt"
        :disabled="busy || operationDone || auth.signingOut"
        @click="signOut"
      >
        {{ t('nav.logout') }}
      </button>
      <RouterLink v-else class="auth-alt" to="/">{{ t('act.backHome') }}</RouterLink>
    </form>
  </AuthFrame>
</template>

<style>
/* "保持登录"勾选框：数值取自原型。 */
.check {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: var(--fs-13);
  color: var(--text-2);
  cursor: pointer;
}
.check input {
  position: absolute;
  opacity: 0;
}
.check i {
  width: 20px;
  height: 20px;
  border-radius: 6px;
  background: var(--fill);
  display: grid;
  place-items: center;
  color: transparent;
  transition: background var(--t-fast);
}
.check input:checked + i {
  background: var(--accent);
  color: var(--accent-ink);
}
.check input:focus-visible + i {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.check:has(input:disabled) {
  opacity: 0.4;
  cursor: default;
}
</style>

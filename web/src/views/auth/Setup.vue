<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, errorText, post } from '@/api/client'
import type { Kind, PathCheck, SessionUser, SetupRequest } from '@/api/types'
import AuthFrame from '@/components/auth/AuthFrame.vue'
import FolderBrowser from '@/components/auth/FolderBrowser.vue'
import PasswordField from '@/components/auth/PasswordField.vue'
import Banner from '@/components/base/Banner.vue'
import Btn from '@/components/base/Btn.vue'
import Field from '@/components/base/Field.vue'
import Icon from '@/components/base/Icon.vue'
import Seg from '@/components/base/Seg.vue'
import Switch from '@/components/base/Switch.vue'
import TextInput from '@/components/base/TextInput.vue'
import { lang, languages, setLang, t, type LangId } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useSiteStore } from '@/stores/site'
import { setTheme, themeChoice, type ThemeChoice } from '@/theme'
import { passwordError, usernameError } from '@/utils/account'

const router = useRouter()
const site = useSiteStore()
const auth = useAuthStore()
const step = ref(0)
const busy = ref(false)
const error = ref('')
const browserOpen = ref(false)
const skipped = ref(false)
const setupCreated = ref(false)
const locked = computed(() => busy.value || setupCreated.value)
const submitLabel = computed(() => {
  if (setupCreated.value) return t('act.retry')
  if (step.value === 3) return t('setup.finish')
  return t('act.next')
})
const values = reactive({
  username: 'admin',
  password: '',
  confirm: '',
  name: t('setup.libName.movie'),
  kind: 'movie' as Kind,
  path: '',
  guest: false,
})
// 分类名称的默认值跟着语言和内容形态走；主人自己改过名称之后就不再替换。
const defaultName = computed(() => t(`setup.libName.${values.kind}`))
watch(defaultName, (next, previous) => {
  if (values.name === previous) values.name = next
})
type FieldName = 'username' | 'password' | 'confirm' | 'name' | 'path'
const fieldNames: FieldName[] = ['username', 'password', 'confirm', 'name', 'path']
const fields = reactive<Partial<Record<FieldName, string>>>({})
const pane = ref<HTMLElement | null>(null)
const controller = new AbortController()
onBeforeUnmount(() => controller.abort())
const steps = computed(() => [t('setup.s.lang'), t('setup.s.admin'), t('setup.s.lib'), t('setup.s.guest')])
const themeOptions = computed(() => [
  { value: 'auto' as const, label: t('theme.auto') },
  { value: 'dark' as const, label: t('theme.dark'), icon: 'moon' as const },
  { value: 'light' as const, label: t('theme.light'), icon: 'sun' as const },
])
const kindOptions = computed(() => [
  { value: 'movie' as const, label: t('kind.movie'), icon: 'film' as const },
  { value: 'series' as const, label: t('kind.series'), icon: 'tv' as const },
  { value: 'video' as const, label: t('kind.video'), icon: 'video' as const },
])

function pickLanguage(id: LangId) {
  void setLang(id)
}
function pickTheme(id: ThemeChoice, event?: MouseEvent) {
  setTheme(id, event)
}
async function go(next: number) {
  if (busy.value || setupCreated.value) return
  step.value = next
  error.value = ''
  await nextTick()
  // 焦点落在新一步的标题上，读屏接着往下读。
  pane.value?.querySelector('h1')?.focus()
}

/** 某一项当前的出错原因；没有问题时为空。 */
function fieldError(name: FieldName): string {
  if (name === 'username') return usernameError(values.username)
  if (name === 'password') return passwordError(values.password)
  if (name === 'confirm') return values.confirm === values.password ? '' : t('fields.mismatch')
  if (name === 'name') {
    const length = [...values.name.trim()].length
    return length >= 1 && length <= 80 ? '' : t('fields.libraryName')
  }
  return values.path.trim() ? '' : t('fields.required')
}
/** 离开一项时就地检查；还没填的留到点"继续"时再提示。 */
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
function focusInvalid() {
  void nextTick(() => pane.value?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus())
}
function validate(names: FieldName[]): boolean {
  for (const name of names) fields[name] = fieldError(name)
  if (!names.some((name) => fields[name])) return true
  focusInvalid()
  return false
}

function selectFolder(path: string) {
  values.path = path
  fields.path = ''
}

async function checkLibraryPath(): Promise<boolean> {
  busy.value = true
  try {
    const checked = await post<PathCheck>(
      '/api/setup/check-path',
      { path: values.path.trim() },
      controller.signal,
    )
    if (!checked.exists || !checked.isDir || !checked.readable) {
      fields.path = t('fields.path')
      focusInvalid()
      return false
    }
    skipped.value = false
    return true
  } catch (reason) {
    if (!controller.signal.aborted) error.value = errorText(reason)
    return false
  } finally {
    busy.value = false
  }
}

async function submit() {
  if (busy.value) return
  error.value = ''
  for (const name of fieldNames) fields[name] = ''
  if (step.value === 1 && !validate(['username', 'password', 'confirm'])) return
  if (step.value === 2) {
    if (!validate(['name', 'path'])) return
    if (!(await checkLibraryPath())) return
  }
  if (step.value < 3) {
    await go(step.value + 1)
    return
  }
  busy.value = true
  const body: SetupRequest = {
    language: lang.value,
    theme: themeChoice.value,
    admin: { username: values.username.trim(), password: values.password },
    guest: values.guest,
    ...(!skipped.value
      ? { library: { name: values.name.trim(), kind: values.kind, folders: [values.path.trim()] } }
      : {}),
  }
  try {
    if (!setupCreated.value) {
      const result = await post<{ user: SessionUser }>('/api/setup', body, controller.signal)
      auth.user = result.user
      setupCreated.value = true
      values.password = ''
      values.confirm = ''
    }
    if (!(await site.load(true))) {
      error.value = t('setup.refreshFailed')
      return
    }
    step.value = 4
    await nextTick()
    pane.value?.querySelector('h1')?.focus()
  } catch (reason) {
    if (controller.signal.aborted) return
    error.value = errorText(reason)
    if (reason instanceof ApiError) {
      if (reason.code === 'setup_closed') {
        await site.load(true)
        await router.replace('/')
        return
      }
      for (const [key, code] of Object.entries(reason.fields)) {
        if (key === 'admin.username') {
          step.value = 1
          fields.username = t('fields.username')
        } else if (key === 'admin.password') {
          step.value = 1
          fields.password = t('fields.password')
        } else if (key === 'library.name') {
          step.value = 2
          fields.name = t('fields.libraryName')
        } else if (key.startsWith('library.')) {
          step.value = 2
          fields.path = code === 'overlaps_data' ? t('fields.overlapsData') : t('fields.path')
        }
      }
    }
  } finally {
    busy.value = false
  }
}

async function skip() {
  skipped.value = true
  await go(3)
}
</script>

<template>
  <AuthFrame wide plain>
    <form class="auth-form" novalidate @submit.prevent="submit">
      <div v-if="step < 4" class="steps" role="list" :aria-label="t('setup.steps')">
        <span
          v-for="(label, index) in steps"
          :key="index"
          role="listitem"
          :class="{ on: step === index, done: step > index }"
          :aria-current="step === index ? 'step' : undefined"
          ><i
            ><Icon v-if="step > index" name="check" :size="12" /><template v-else>{{
              index + 1
            }}</template></i
          >{{ label }}</span
        >
      </div>
      <Banner v-if="error" tone="bad">{{ error }}</Banner>
      <div :key="step" ref="pane" class="pane">
        <template v-if="step === 0">
          <h1 tabindex="-1">{{ t('setup.langT') }}</h1>
          <p>{{ t('setup.langD') }}</p>
          <div class="opt-list" role="group" :aria-label="t('nav.language')">
            <button
              v-for="language in languages"
              :key="language.id"
              type="button"
              class="opt"
              :class="{ on: lang === language.id }"
              :aria-pressed="lang === language.id"
              @click="pickLanguage(language.id)"
            >
              <span
                ><b>{{ language.name }}</b
                ><small>{{ language.hint }}</small></span
              ><i><Icon name="check" :size="14" /></i>
            </button>
          </div>
          <div class="field">
            <span>{{ t('setup.theme') }}</span><Seg
              :model-value="themeChoice"
              :options="themeOptions"
              :label="t('setup.theme')"
              @pick="pickTheme"
            />
          </div>
        </template>
        <template v-else-if="step === 1">
          <h1 tabindex="-1">{{ t('setup.adminT') }}</h1>
          <p>{{ t('setup.adminD') }}</p>
          <Field
            v-slot="attrs"
            :label="t('f.username')"
            :error="fields.username"
            :hint="t('fields.usernameHint')"
            ><TextInput
              v-model="values.username"
              v-bind="attrs"
              autocomplete="username"
              autocapitalize="none"
              maxlength="32"
              :disabled="locked"
              @blur="touch('username')"
          /></Field>
          <PasswordField
            v-model="values.password"
            :label="t('f.password')"
            :error="fields.password"
            :disabled="locked"
            @blur="touch('password')"
          />
          <Field v-slot="attrs" :label="t('f.password2')" :error="fields.confirm"
            ><TextInput
              v-model="values.confirm"
              v-bind="attrs"
              type="password"
              autocomplete="new-password"
              :placeholder="t('setup.pw2Ph')"
              maxlength="256"
              :disabled="locked"
              @blur="touch('confirm')"
          /></Field>
        </template>
        <template v-else-if="step === 2">
          <h1 tabindex="-1">{{ t('setup.libT') }}</h1>
          <p>{{ t('setup.libD') }}</p>
          <Field v-slot="attrs" :label="t('f.libName')" :error="fields.name"
            ><TextInput
              v-model="values.name"
              v-bind="attrs"
              maxlength="80"
              :disabled="locked"
              @blur="touch('name')"
          /></Field>
          <div class="field">
            <span>{{ t('f.kind') }}</span><Seg
              v-model="values.kind"
              :label="t('f.kind')"
              :options="kindOptions"
              :disabled="locked"
            />
          </div>
          <Field v-slot="attrs" :label="t('f.folder')" :hint="t('setup.pathHint')" :error="fields.path">
            <!-- 路径可以直接填，也可以点旁边的按钮在服务器上挑一个文件夹。 -->
            <div class="path-row">
              <TextInput
                v-model="values.path"
                v-bind="attrs"
                class="mono"
                autocomplete="off"
                maxlength="4096"
                :disabled="locked"
              /><Btn
                icon="folder"
                :aria-label="t('setup.browse')"
                :disabled="locked"
                @click="browserOpen = true"
                >{{ t('setup.pick') }}</Btn
              >
            </div>
          </Field>
        </template>
        <template v-else-if="step === 3">
          <h1 tabindex="-1">{{ t('setup.guestT') }}</h1>
          <p>{{ t('setup.guestD') }}</p>
          <div class="set-row">
            <div>
              <b>{{ t('setup.guestSw') }}</b><span>{{
                t(values.guest ? 'setup.guestSwD' : 'setup.guestOff')
              }}</span>
            </div>
            <Switch v-model="values.guest" :label="t('setup.guestSw')" :disabled="locked" />
          </div>
          <div class="sum">
            <div>
              <span>{{ t('setup.sumAdmin') }}</span><b>{{ values.username }}</b>
            </div>
            <div>
              <span>{{ t('setup.sumLang') }}</span><b>{{
                languages.find((item) => item.id === lang)?.name
              }}</b>
            </div>
            <div>
              <span>{{ t('setup.sumLib') }}</span><b
                >{{ skipped ? t('setup.skip') : values.name
                }}<code v-if="!skipped">{{ values.path }}</code></b
              >
            </div>
          </div>
        </template>
        <div v-else class="done">
          <div class="done-ic" aria-hidden="true"><Icon name="check" :size="34" /></div>
          <h1 tabindex="-1">{{ t('setup.doneT') }}</h1>
          <p>{{ t(skipped ? 'setup.doneSkip' : 'setup.doneD') }}</p>
          <Btn variant="solid" size="lg" block to="/">{{ t('setup.enter') }}</Btn>
          <Btn size="lg" block to="/console">{{ t('setup.console') }}</Btn>
        </div>
      </div>
      <div v-if="step < 4" class="auth-foot">
        <Btn v-if="step && !setupCreated" :disabled="locked" @click="go(step - 1)">{{
          t('act.back')
        }}</Btn><span class="grow" /><Btn
          v-if="step === 2"
          variant="ghost"
          :disabled="locked"
          @click="skip"
          >{{ t('setup.skip') }}</Btn
        ><Btn type="submit" variant="solid" :busy="busy">{{ submitLabel }}</Btn>
      </div>
    </form>
    <FolderBrowser v-model:open="browserOpen" @select="selectFolder" />
  </AuthFrame>
</template>

<style>
/* 初始化向导：数值逐项取自原型 app.css 的「登录 / 初始化」一段。 */
.steps {
  display: flex;
  gap: 6px;
  margin-bottom: 6px;
}
.steps span {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: var(--fs-12);
  font-weight: 600;
  color: var(--text-3);
  padding-bottom: 12px;
  border-bottom: 2px solid var(--hairline-strong);
  transition:
    color var(--t-mid),
    border-color var(--t-mid);
}
.steps i {
  font-style: normal;
  width: 20px;
  height: 20px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: var(--fill);
  font-size: 11px;
}
.steps .on {
  color: var(--text);
  border-color: var(--accent);
}
.steps .on i {
  background: var(--accent);
  color: var(--accent-ink);
}
.steps .done {
  color: var(--text-2);
  border-color: var(--accent);
}
.steps .done i {
  background: var(--accent-soft);
  color: var(--accent);
}
/* 每一步的内容：换步骤时沿用全局的 rise 上移淡入。 */
.pane {
  display: grid;
  gap: 18px;
  animation: rise 0.5s var(--ease-out) both;
  min-height: 300px;
  align-content: start;
}
.pane h1 + p {
  margin-top: -10px;
}
.opt-list {
  display: grid;
  gap: 10px;
}
.opt {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 18px;
  border-radius: var(--r-m);
  background: var(--fill);
  border: 1.5px solid transparent;
  text-align: left;
  transition:
    border-color var(--t-fast),
    background var(--t-fast);
}
.opt:focus-visible {
  border-radius: var(--r-m);
}
.opt b {
  display: block;
  font-size: var(--fs-17);
  font-weight: 600;
}
.opt small {
  color: var(--text-3);
  font-size: var(--fs-12);
}
.opt i {
  width: 24px;
  height: 24px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  border: 1.5px solid var(--hairline-strong);
  color: transparent;
}
.opt.on {
  border-color: var(--accent);
  background: var(--accent-soft);
}
.opt.on i {
  background: var(--accent);
  border-color: var(--accent);
  color: var(--accent-ink);
}
/* 路径输入框与"浏览"按钮并排，按钮与输入框等高、同圆角。 */
.path-row {
  display: flex;
  gap: 8px;
}
.path-row .input {
  flex: 1;
  min-width: 0;
}
.path-row .btn {
  flex: none;
  height: 46px;
  padding: 0 16px;
  border-radius: var(--r-s);
}
.set-row {
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 14px 0;
}
.set-row > div {
  flex: 1;
  min-width: 0;
  display: grid;
  gap: 3px;
}
.set-row b {
  font-size: var(--fs-15);
  font-weight: 600;
}
.set-row span {
  font-size: var(--fs-13);
  color: var(--text-3);
  line-height: 1.5;
}
.sum {
  display: grid;
  gap: 0;
  border-radius: var(--r-m);
  background: var(--fill);
  padding: 4px 18px;
}
.sum div {
  display: flex;
  justify-content: space-between;
  gap: 16px;
  padding: 13px 0;
  font-size: var(--fs-13);
}
.sum div + div {
  border-top: 0.5px solid var(--hairline-strong);
}
.sum span {
  flex: none;
  color: var(--text-3);
}
.sum b {
  min-width: 0;
  font-weight: 550;
  text-align: right;
}
/* 真实的文件夹路径可能很长：单独占一行，放不下时在任意位置折行。 */
.sum code {
  display: block;
  margin-top: 2px;
  color: var(--text-2);
  font-weight: 400;
  overflow-wrap: anywhere;
}
.auth-foot {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 8px;
}
.auth-foot .grow {
  flex: 1;
}
@media (max-width: 480px) {
  /* 手机上"返回 / 稍后再说 / 继续"三个按钮要排进一行：收窄按钮的左右留白。 */
  .auth-foot {
    gap: 6px;
    flex-wrap: wrap;
    row-gap: 8px;
  }
  .auth-foot .btn {
    padding: 0 16px;
  }
  .auth-foot .btn.ghost {
    padding: 0 8px;
  }
}
/* 完成页。选择器带上 .pane，免得和步骤指示里"已完成"的 .done 互相影响。 */
.pane > .done {
  display: grid;
  justify-items: center;
  text-align: center;
  gap: 14px;
  padding: 18px 0 6px;
}
.pane > .done p {
  color: var(--text-2);
  margin-bottom: 12px;
  max-width: 26em;
}
.done-ic {
  width: 84px;
  height: 84px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: var(--accent);
  color: var(--accent-ink);
  animation: pop 0.7s var(--ease-out) both;
  box-shadow: 0 0 0 12px var(--accent-soft);
}
@keyframes pop {
  from {
    transform: scale(0.4);
    opacity: 0;
  }
}
@media (max-width: 820px) {
  /* 窄屏只留步骤序号。 */
  .steps span {
    font-size: 0;
    gap: 0;
    justify-content: center;
  }
  .steps i {
    font-size: 11px;
  }
}
</style>

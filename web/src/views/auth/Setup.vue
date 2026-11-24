<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, errorText, post } from '@/api/client'
import type { Kind, PathCheck, SessionUser, SetupRequest } from '@/api/types'
import AuthFrame from '@/components/auth/AuthFrame.vue'
import FolderBrowser from '@/components/auth/FolderBrowser.vue'
import PasswordMeter from '@/components/auth/PasswordMeter.vue'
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
const values = reactive({
  username: 'admin',
  password: '',
  confirm: '',
  name: t('kind.movie'),
  kind: 'movie' as Kind,
  path: '',
  guest: false,
})
const fields = reactive<Record<string, string>>({})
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
  ;(pane.value?.querySelector('input, button, h1') as HTMLElement | null)?.focus()
}
function selectFolder(path: string) {
  values.path = path
  delete fields.path
}
async function submit() {
  if (busy.value) return
  error.value = ''
  Object.keys(fields).forEach((key) => delete fields[key])
  if (step.value === 1) {
    fields.username = usernameError(values.username)
    fields.password = passwordError(values.password)
    if (values.password !== values.confirm) fields.confirm = t('fields.mismatch')
    if (Object.values(fields).some(Boolean)) return
  }
  if (step.value === 2) {
    if (!values.name.trim() || [...values.name.trim()].length > 80) fields.name = t('fields.libraryName')
    if (!values.path.trim()) fields.path = t('fields.required')
    if (Object.values(fields).some(Boolean)) return
    busy.value = true
    try {
      const checked = await post<PathCheck>(
        '/api/setup/check-path',
        { path: values.path.trim() },
        controller.signal,
      )
      if (!checked.exists || !checked.isDir || !checked.readable) {
        fields.path = t('fields.path')
        return
      }
      skipped.value = false
    } catch (reason) {
      if (!controller.signal.aborted) error.value = errorText(reason)
      return
    } finally {
      busy.value = false
    }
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
        if (key.startsWith('admin.')) {
          step.value = 1
          fields[key.slice(6)] = code === 'invalid' ? t('fields.username') : t('fields.password')
        } else if (key.startsWith('library.')) {
          step.value = 2
          fields[key.endsWith('name') ? 'name' : 'path'] =
            code === 'overlaps_data' ? t('fields.overlapsData') : t('fields.path')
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
  <AuthFrame wide>
    <form class="auth-form" novalidate @submit.prevent="submit">
      <div v-if="step < 4" class="steps" :aria-label="t('setup.steps')">
        <span
          v-for="(label, index) in steps"
          :key="index"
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
      <div :key="step" ref="pane" class="pane" :class="{ done: step === 4 }">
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
              maxlength="32"
              :disabled="busy || setupCreated"
          /></Field>
          <div>
            <Field v-slot="attrs" :label="t('f.password')" :error="fields.password"
              ><TextInput
                v-model="values.password"
                v-bind="attrs"
                type="password"
                autocomplete="new-password"
                :placeholder="t('setup.pwPh')"
                maxlength="256"
                :disabled="busy || setupCreated" /></Field
            ><PasswordMeter :password="values.password" />
          </div>
          <Field v-slot="attrs" :label="t('f.password2')" :error="fields.confirm"
            ><TextInput
              v-model="values.confirm"
              v-bind="attrs"
              type="password"
              autocomplete="new-password"
              :placeholder="t('setup.pw2Ph')"
              maxlength="256"
              :disabled="busy || setupCreated"
          /></Field>
        </template>
        <template v-else-if="step === 2">
          <h1 tabindex="-1">{{ t('setup.libT') }}</h1>
          <p>{{ t('setup.libD') }}</p>
          <Field v-slot="attrs" :label="t('f.libName')" :error="fields.name"
            ><TextInput v-model="values.name" v-bind="attrs" maxlength="80" :disabled="busy || setupCreated"
          /></Field>
          <div class="field">
            <span>{{ t('f.kind') }}</span><Seg
              v-model="values.kind"
              :label="t('f.kind')"
              :options="kindOptions"
              :disabled="busy || setupCreated"
            />
          </div>
          <Field v-slot="attrs" :label="t('f.folder')" :hint="t('setup.pathHint')" :error="fields.path"
            ><TextInput
              v-model="values.path"
              v-bind="attrs"
              class="mono"
              autocomplete="off"
              maxlength="4096"
              :disabled="busy || setupCreated"
          /></Field>
          <Btn icon="folder" :disabled="busy || setupCreated" @click="browserOpen = true">{{
            t('setup.browse')
          }}</Btn>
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
            <Switch v-model="values.guest" :label="t('setup.guestSw')" :disabled="busy || setupCreated" />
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
        <template v-else>
          <div class="done-ic" aria-hidden="true"><Icon name="check" :size="34" /></div>
          <h1 tabindex="-1">{{ t('setup.doneT') }}</h1>
          <p>{{ t('setup.doneD') }}</p>
          <Btn variant="solid" size="lg" block to="/">{{ t('setup.enter') }}</Btn>
        </template>
      </div>
      <div v-if="step < 4" class="auth-foot">
        <Btn v-if="step && !setupCreated" :disabled="busy || setupCreated" @click="go(step - 1)">{{
          t('act.back')
        }}</Btn><span class="grow" /><Btn
          v-if="step === 2"
          variant="ghost"
          :disabled="busy || setupCreated"
          @click="skip"
          >{{ t('setup.skip') }}</Btn
        ><Btn type="submit" variant="solid" :busy="busy">{{
          setupCreated ? t('act.retry') : step === 3 ? t('setup.finish') : t('act.next')
        }}</Btn>
      </div>
    </form>
    <FolderBrowser v-model:open="browserOpen" @select="selectFolder" />
  </AuthFrame>
</template>

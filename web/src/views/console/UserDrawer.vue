<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { ApiError, errorText } from '@/api/client'
import { createUser, removeUser, resetUserPassword, updateGuest, updateUser } from '@/api/console'
import type { Account, AccountPatch, GuestState, LibraryRef, PlaybackPolicy } from '@/api/types'
import Banner from '@/components/base/Banner.vue'
import Btn from '@/components/base/Btn.vue'
import Chip from '@/components/base/Chip.vue'
import Confirm from '@/components/base/Confirm.vue'
import Drawer from '@/components/base/Drawer.vue'
import Field from '@/components/base/Field.vue'
import Icon from '@/components/base/Icon.vue'
import Seg from '@/components/base/Seg.vue'
import SelectInput from '@/components/base/SelectInput.vue'
import Switch from '@/components/base/Switch.vue'
import TextInput from '@/components/base/TextInput.vue'
import { toast } from '@/components/base/toast'
import { t } from '@/i18n'
import SecretDialog from './SecretDialog.vue'
import { kindIcons, newUserPolicy, policySwitches, togglePolicy, type PolicySwitch } from './text'

/** 码率上限的可选值（kbps）；0 是不限制。 */
const BITRATES = [0, 40_000, 20_000, 8_000, 4_000]
/** 同时播放设备数的可选值；0 是不限制。 */
const STREAMS = [1, 2, 3, 0]

const props = defineProps<{
  /** new 新建用户，edit 编辑用户，guest 访客的播放设置。 */
  mode: 'new' | 'edit' | 'guest'
  account?: Account
  guest?: GuestState
  /** 全部分类，按前台导航的顺序。 */
  libraries: LibraryRef[]
  /** 当前登录的管理员：自己的账户不能停用、删除、降级或在这里重置密码。 */
  selfId?: number
}>()
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{
  saved: []
  removed: []
  guest: [state: GuestState]
}>()

interface Form {
  displayName: string
  username: string
  password: string
  role: 'admin' | 'user'
  disabled: boolean
  policy: PlaybackPolicy
  /** 可见分类是"全部"还是"指定的几个"。 */
  scope: 'all' | 'some'
  libraries: number[]
}

const blank: PlaybackPolicy = { ...newUserPolicy }

const form = reactive<Form>({
  displayName: '',
  username: '',
  password: '',
  role: 'user',
  disabled: false,
  policy: { ...blank },
  scope: 'all',
  libraries: [],
})
/** 这次打开时的模式与账户：编辑过程中页面的定时刷新不会改写表单。 */
const shown = ref<'new' | 'edit' | 'guest'>('new')
const target = ref<Account>()
let initial = ''
const errors = reactive({ displayName: '', username: '', password: '', libraries: '' })
const failure = ref('')
const busy = ref(false)
const discardOpen = ref(false)
const removeOpen = ref(false)
const removing = ref(false)
const resetOpen = ref(false)
const resetting = ref(false)
/** 刚生成的临时密码：只在提示框开着的时候留在内存里。 */
const secret = ref('')
const body = ref<HTMLElement | null>(null)

const isSelf = computed(() => shown.value === 'edit' && target.value?.id === props.selfId)
/** 管理员不受播放设置与可见分类的限制，这两组对管理员没有意义。 */
const limited = computed(() => shown.value === 'guest' || form.role === 'user')

function snapshot(): string {
  return JSON.stringify([
    form.displayName.trim(),
    form.username.trim(),
    form.password,
    form.role,
    form.disabled,
    form.policy,
    form.scope,
    [...form.libraries].sort((a, b) => a - b),
  ])
}
const dirty = computed(() => snapshot() !== initial)

watch(open, (now) => {
  if (!now) return
  shown.value = props.mode
  const account = props.mode === 'edit' ? props.account : undefined
  target.value = account
  const policy = props.mode === 'guest' ? props.guest?.policy : account?.policy
  form.displayName = account?.displayName ?? ''
  form.username = account?.username ?? ''
  form.password = ''
  form.role = account?.role ?? 'user'
  form.disabled = account?.disabled ?? false
  form.policy = { ...(policy ?? blank), libraries: 'all' }
  const known = new Set(props.libraries.map((library) => library.id))
  const visible = policy?.libraries ?? 'all'
  form.scope = visible === 'all' ? 'all' : 'some'
  // 已经移除的分类不再出现在选择里。
  form.libraries = visible === 'all' ? [] : visible.filter((id) => known.has(id))
  errors.displayName = errors.username = errors.password = errors.libraries = ''
  failure.value = ''
  initial = snapshot()
  void nextTick(() => body.value?.parentElement?.scrollTo({ top: 0 }))
})

// ── 标题

const title = computed(() => {
  if (shown.value === 'guest') return t('c.guest.settings')
  return shown.value === 'new' ? t('c.user.new') : (target.value?.displayName ?? '')
})
const subtitle = computed(() => {
  if (shown.value === 'guest') return t('c.guest.settingsSub')
  return shown.value === 'new'
    ? t('c.user.newSub')
    : t('c.user.handle', { username: target.value?.username ?? '' })
})

// ── 播放设置

const roles = computed(() => [
  { value: 'user' as const, label: t('c.user.role.user') },
  { value: 'admin' as const, label: t('c.user.role.adminFull') },
])
const scopes = computed(() => [
  { value: 'all' as const, label: t('c.user.libsAllOpt') },
  { value: 'some' as const, label: t('c.user.libsSomeOpt') },
])

function setSwitch(key: PolicySwitch, on: boolean) {
  form.policy = togglePolicy(form.policy, key, on)
}

function numberOptions(values: number[], current: number, label: (n: number) => string) {
  // 用别的办法（恢复的备份、以后的版本）存进来的数值也要能显示出来，不被悄悄改掉。
  const all = values.includes(current) ? values : [...values, current]
  return all.map((value) => ({ value: String(value), label: label(value) }))
}

const bitrateOptions = computed(() =>
  numberOptions(BITRATES, form.policy.maxBitrateKbps, (n) =>
    n ? t('c.user.mbps', { n: Number((n / 1000).toFixed(1)) }) : t('c.user.noLimit'),
  ),
)
const streamOptions = computed(() =>
  numberOptions(STREAMS, form.policy.maxStreams, (n) => (n ? String(n) : t('c.user.noLimit'))),
)
const bitrate = computed({
  get: () => String(form.policy.maxBitrateKbps),
  set: (value: string) => (form.policy.maxBitrateKbps = Number(value)),
})
const streams = computed({
  get: () => String(form.policy.maxStreams),
  set: (value: string) => (form.policy.maxStreams = Number(value)),
})

function toggleLibrary(id: number) {
  const at = form.libraries.indexOf(id)
  if (at >= 0) form.libraries.splice(at, 1)
  else form.libraries.push(id)
  errors.libraries = ''
}

function policyToSave(): PlaybackPolicy {
  const order = props.libraries.map((library) => library.id)
  return {
    ...form.policy,
    libraries: form.scope === 'all' ? 'all' : order.filter((id) => form.libraries.includes(id)),
  }
}

// ── 关闭

function requestClose(next: boolean) {
  if (next) {
    open.value = true
    return
  }
  if (busy.value || removing.value || resetting.value) return
  if (dirty.value) discardOpen.value = true
  else open.value = false
}

function discard() {
  discardOpen.value = false
  open.value = false
}

// ── 保存

async function focusInvalid() {
  await nextTick()
  body.value?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
}

function validate(): boolean {
  errors.displayName = errors.username = errors.password = errors.libraries = ''
  if (shown.value !== 'guest') {
    const display = [...form.displayName.trim()].length
    // 新建时显示名称可以留空，留空就用用户名。
    if (display > 40 || (shown.value === 'edit' && display < 1)) errors.displayName = t('fields.displayName')
    if (!/^[A-Za-z0-9._-]{3,32}$/.test(form.username.trim())) errors.username = t('fields.username')
    if (shown.value === 'new' && (form.password.length < 8 || form.password.length > 128))
      errors.password = t('fields.password')
  }
  if (limited.value && form.scope === 'some' && !form.libraries.length)
    errors.libraries = t('c.user.libsNone')
  return !errors.displayName && !errors.username && !errors.password && !errors.libraries
}

function applyServerErrors(reason: unknown): boolean {
  if (!(reason instanceof ApiError)) return false
  if (reason.code === 'username_taken') errors.username = t('errors.username_taken')
  if (reason.fields.username) errors.username = t('fields.username')
  if (reason.fields.displayName) errors.displayName = t('fields.displayName')
  if (reason.fields.password) errors.password = t('fields.password')
  return !!(errors.username || errors.displayName || errors.password)
}

async function save() {
  if (busy.value) return
  failure.value = ''
  if (!validate()) {
    void focusInvalid()
    return
  }
  busy.value = true
  try {
    if (shown.value === 'guest') {
      emit('guest', await updateGuest({ policy: policyToSave() }))
      toast(t('c.guest.saved'))
    } else if (shown.value === 'new') {
      const created = await createUser({
        username: form.username.trim(),
        displayName: form.displayName.trim(),
        password: form.password,
        role: form.role,
        policy: policyToSave(),
      })
      toast(t('c.user.created', { name: created.displayName }))
      emit('saved')
    } else if (target.value) {
      const patch: AccountPatch = { username: form.username.trim(), displayName: form.displayName.trim() }
      // 自己的角色与停用状态不能改，也就不提交。
      if (!isSelf.value) {
        patch.role = form.role
        patch.disabled = form.disabled
      }
      // 管理员的播放设置不生效，保持原样：以后改回普通用户时还是原来的设置。
      if (form.role === 'user') patch.policy = policyToSave()
      await updateUser(target.value.id, patch)
      toast(t('c.user.saved'))
      emit('saved')
    }
    form.password = ''
    open.value = false
  } catch (reason) {
    if (applyServerErrors(reason)) void focusInvalid()
    else failure.value = errorText(reason)
  } finally {
    busy.value = false
  }
}

// ── 重置密码

async function resetPassword() {
  const account = target.value
  if (!account || resetting.value) return
  resetting.value = true
  try {
    const result = await resetUserPassword(account.id)
    resetOpen.value = false
    secret.value = result.password
    emit('saved')
  } catch (reason) {
    resetOpen.value = false
    failure.value = errorText(reason)
  } finally {
    resetting.value = false
  }
}

// ── 删除

async function remove() {
  const account = target.value
  if (!account || removing.value) return
  removing.value = true
  try {
    await removeUser(account.id)
    toast(t('c.user.removed'))
    removeOpen.value = false
    emit('removed')
    open.value = false
  } catch (reason) {
    removeOpen.value = false
    failure.value = errorText(reason)
  } finally {
    removing.value = false
  }
}
</script>

<template>
  <Drawer :open="open" :title="title" :subtitle="subtitle" @update:open="requestClose">
    <div ref="body" class="dr-body">
      <Banner v-if="failure" tone="bad">{{ failure }}</Banner>

      <section v-if="shown !== 'guest'" class="dr-g">
        <div class="two">
          <Field v-slot="attrs" :label="t('c.user.displayName')" :error="errors.displayName">
            <TextInput
              v-model="form.displayName"
              v-bind="attrs"
              maxlength="40"
              autocomplete="off"
              :disabled="busy"
              :data-autofocus="shown === 'new' ? true : undefined"
              @input="errors.displayName = ''"
            />
          </Field>
          <Field v-slot="attrs" :label="t('c.user.username')" :error="errors.username">
            <TextInput
              v-model="form.username"
              v-bind="attrs"
              maxlength="32"
              autocomplete="off"
              autocapitalize="none"
              spellcheck="false"
              :disabled="busy"
              @input="errors.username = ''"
            />
          </Field>
        </div>
        <Field
          v-if="shown === 'new'"
          v-slot="attrs"
          :label="t('c.user.password')"
          :hint="t('c.user.passwordHint')"
          :error="errors.password"
        >
          <TextInput
            v-model="form.password"
            v-bind="attrs"
            type="password"
            maxlength="128"
            autocomplete="new-password"
            :disabled="busy"
            @input="errors.password = ''"
          />
        </Field>
        <div class="field" role="group" :aria-label="t('c.user.role')">
          <span>{{ t('c.user.role') }}</span>
          <Seg v-model="form.role" :options="roles" :label="t('c.user.role')" :disabled="busy || isSelf" />
          <em v-if="isSelf">{{ t('c.user.selfRole') }}</em>
          <em v-else-if="form.role === 'admin'">{{ t('c.user.adminNote') }}</em>
        </div>
      </section>

      <template v-if="limited">
        <section class="dr-g">
          <h3>{{ t('c.user.playback') }}</h3>
          <div v-for="item in policySwitches" :key="item.key" class="set-row">
            <span class="set-ic"><Icon :name="item.icon" :size="18" /></span>
            <div>
              <b>{{ t(item.label) }}</b><span>{{ t(item.desc) }}</span>
            </div>
            <Switch
              :model-value="form.policy[item.key]"
              :label="t(item.label)"
              :disabled="busy"
              @update:model-value="setSwitch(item.key, $event)"
            />
          </div>
          <div class="two">
            <Field
              v-slot="attrs"
              :label="t('c.user.bitrate')"
              :hint="form.policy.videoTranscode ? undefined : t('c.user.bitrateOff')"
            >
              <SelectInput
                v-model="bitrate"
                v-bind="attrs"
                :options="bitrateOptions"
                :disabled="busy || !form.policy.videoTranscode"
              />
            </Field>
            <Field v-slot="attrs" :label="t('c.user.streams')">
              <SelectInput v-model="streams" v-bind="attrs" :options="streamOptions" :disabled="busy" />
            </Field>
          </div>
        </section>

        <section class="dr-g">
          <h3>{{ t('c.user.libraries') }}</h3>
          <Seg v-model="form.scope" :options="scopes" :label="t('c.user.libraries')" :disabled="busy" />
          <template v-if="form.scope === 'some'">
            <div v-if="libraries.length" class="chips wrap" role="group" :aria-label="t('c.user.libraries')">
              <Chip
                v-for="library in libraries"
                :key="library.id"
                :on="form.libraries.includes(library.id)"
                :icon="kindIcons[library.kind]"
                :disabled="busy"
                @click="toggleLibrary(library.id)"
              >
                {{ library.name }}
              </Chip>
            </div>
            <p v-if="errors.libraries" class="hint err" role="alert">{{ errors.libraries }}</p>
            <p v-else-if="!libraries.length" class="hint">{{ t('c.user.libsEmpty') }}</p>
            <p v-else class="hint">{{ t('c.user.libsHint') }}</p>
          </template>
        </section>
      </template>

      <section v-if="shown === 'edit' && !isSelf" class="dr-g">
        <h3>{{ t('c.user.account') }}</h3>
        <div class="set-row">
          <div>
            <b>{{ t('c.user.reset') }}</b><span>{{ t('c.user.resetD') }}</span>
          </div>
          <Btn size="sm" :disabled="busy" @click="resetOpen = true">{{ t('c.user.resetBtn') }}</Btn>
        </div>
        <div class="set-row">
          <div>
            <b>{{ t('c.user.disable') }}</b><span>{{ t('c.user.disableD') }}</span>
          </div>
          <Switch v-model="form.disabled" :label="t('c.user.disable')" :disabled="busy" />
        </div>
        <div class="set-row">
          <div>
            <b>{{ t('c.user.remove') }}</b><span>{{ t('c.user.removeD') }}</span>
          </div>
          <Btn size="sm" variant="danger" :disabled="busy" @click="removeOpen = true">
            {{ t('c.user.removeBtn') }}
          </Btn>
        </div>
      </section>
      <p v-else-if="isSelf" class="dr-note">{{ t('c.user.selfNote') }}</p>
    </div>

    <template #footer>
      <Btn :disabled="busy" @click="requestClose(false)">{{ t('act.cancel') }}</Btn>
      <Btn variant="solid" :busy="busy" @click="save">
        {{ shown === 'new' ? t('c.user.create') : t('act.save') }}
      </Btn>
    </template>
  </Drawer>

  <Confirm
    v-model:open="discardOpen"
    :title="t('c.unsaved.t')"
    :message="t('c.unsaved.d')"
    :confirm-label="t('c.unsaved.discard')"
    :cancel-label="t('c.unsaved.keep')"
    danger
    @confirm="discard"
  />
  <Confirm
    v-model:open="resetOpen"
    :title="target ? t('c.user.resetQ', { name: target.displayName }) : ''"
    :message="t('c.user.resetQD')"
    :confirm-label="t('c.user.resetConfirm')"
    danger
    :busy="resetting"
    @confirm="resetPassword"
  />
  <Confirm
    v-model:open="removeOpen"
    :title="target ? t('c.user.removeQ', { name: target.displayName }) : ''"
    :message="t('c.user.removeQD')"
    :confirm-label="t('c.user.removeBtn')"
    danger
    :busy="removing"
    @confirm="remove"
  />
  <SecretDialog
    :secret="secret"
    :title="t('c.user.tempT')"
    :message="target ? t('c.user.tempD', { name: target.displayName }) : ''"
    @close="secret = ''"
  />
</template>

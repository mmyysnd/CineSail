<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { errorText } from '@/api/client'
import { fetchGuest, fetchUsers, updateGuest } from '@/api/console'
import type { Account, GuestState, LibraryRef, PlaybackPolicy } from '@/api/types'
import Btn from '@/components/base/Btn.vue'
import Confirm from '@/components/base/Confirm.vue'
import Icon from '@/components/base/Icon.vue'
import Switch from '@/components/base/Switch.vue'
import Tag from '@/components/base/Tag.vue'
import { toast } from '@/components/base/toast'
import ErrorState from '@/components/media/ErrorState.vue'
import { t, tn } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useSiteStore } from '@/stores/site'
import { initial, nameHue } from '@/utils/format'
import ConsolePage from './ConsolePage.vue'
import UserDrawer from './UserDrawer.vue'
import { pastLabel, policyChips } from './text'

/** 多久刷新一次列表：只为让"当前在线"与"最近活动"跟上实际情况。 */
const POLL_MS = 30_000

const auth = useAuthStore()
const site = useSiteStore()

const users = ref<Account[]>([])
const libraries = ref<LibraryRef[]>([])
const guest = ref<GuestState>()
const loaded = ref(false)
const loading = ref(false)
const error = shallowRef<unknown>(null)
const now = ref(Date.now())
const controller = new AbortController()
let timer: ReturnType<typeof setInterval> | undefined
let polling = false

/** 每次取数的序号：晚发出的请求先回来时，不让早发出的那一次把它盖掉。 */
let latest = 0

async function refresh() {
  const ticket = ++latest
  const [list, guestState] = await Promise.all([fetchUsers(controller.signal), fetchGuest(controller.signal)])
  if (ticket !== latest) return
  now.value = Date.now()
  users.value = list.items
  libraries.value = list.libraries
  // 开关正在保存时不改写它，免得在手底下跳回去。
  if (!switching.value) guest.value = guestState
}

async function load() {
  loading.value = true
  error.value = null
  try {
    await refresh()
    loaded.value = true
  } catch (reason) {
    if (!controller.signal.aborted) error.value = reason
  } finally {
    loading.value = false
  }
}

async function poll() {
  if (polling || !loaded.value || document.visibilityState !== 'visible') return
  polling = true
  try {
    await refresh()
  } catch {
    // 一次没取到不打扰管理员；登录失效由全局处理带回登录页。
  } finally {
    polling = false
  }
}

/** 新建、修改、删除之后：立刻重取一次，不等定时刷新，也不管标签页此刻是否在前台。 */
async function changed() {
  try {
    await refresh()
  } catch {
    // 这一次没取到，定时刷新会补上。
  }
}

function onVisible() {
  if (document.visibilityState === 'visible') void poll()
}

onMounted(() => {
  timer = setInterval(() => void poll(), POLL_MS)
  document.addEventListener('visibilitychange', onVisible)
  void load()
})
onBeforeUnmount(() => {
  controller.abort()
  clearInterval(timer)
  document.removeEventListener('visibilitychange', onVisible)
})

// ── 列表里的文字

/** 管理员不受播放设置限制：四项都算开着，分类全部可见。 */
function effective(user: Account): PlaybackPolicy {
  if (user.role !== 'admin') return user.policy
  return {
    ...user.policy,
    remux: true,
    audioTranscode: true,
    videoTranscode: true,
    proxy: true,
    libraries: 'all',
  }
}

function librariesText(user: Account): string {
  const visible = effective(user).libraries
  if (visible === 'all') return t('c.user.libsAll')
  // 只数还存在的分类：分类被移除后，名单里可能还留着它的编号。
  const known = new Set(libraries.value.map((library) => library.id))
  return tn('c.user.libsCount', visible.filter((id) => known.has(id)).length)
}

function seenText(user: Account): string {
  if (user.disabled) return t('c.user.disabled')
  if (user.online) return t('c.user.online')
  return user.lastActiveAt ? pastLabel(user.lastActiveAt, now.value) : t('c.user.never')
}

// ── 访客观看

const switching = ref(false)
const guestOffOpen = ref(false)

async function setGuest(enabled: boolean) {
  if (switching.value) return
  switching.value = true
  try {
    guest.value = await updateGuest({ enabled })
    guestOffOpen.value = false
    toast(enabled ? t('c.guest.on') : t('c.guest.off'))
    // 前台的启动数据里有"访客能不能看"，跟着更新。
    void site.load(true)
  } catch (reason) {
    guestOffOpen.value = false
    toast(errorText(reason), 'warn')
  } finally {
    switching.value = false
  }
}

/** 打开直接生效；关闭会打断正在观看的访客，先问一句。 */
function toggleGuest(next: boolean) {
  if (next) void setGuest(true)
  else guestOffOpen.value = true
}

// ── 抽屉

const drawerOpen = ref(false)
const drawerMode = ref<'new' | 'edit' | 'guest'>('new')
const editingId = ref<number>()
const editing = computed(() => users.value.find((user) => user.id === editingId.value))

function create() {
  drawerMode.value = 'new'
  editingId.value = undefined
  drawerOpen.value = true
}

function edit(user: Account) {
  drawerMode.value = 'edit'
  editingId.value = user.id
  drawerOpen.value = true
}

function editGuest() {
  drawerMode.value = 'guest'
  editingId.value = undefined
  drawerOpen.value = true
}

function guestSaved(state: GuestState) {
  guest.value = state
}
</script>

<template>
  <ConsolePage :title="t('c.user.title')" :subtitle="t('c.user.sub')">
    <template #actions>
      <Btn v-if="loaded" variant="solid" size="sm" icon="plus" :icon-size="16" @click="create">
        {{ t('c.user.new') }}
      </Btn>
    </template>

    <ErrorState v-if="error && !loaded" :busy="loading" @retry="load" />

    <div v-else-if="loaded && guest" class="board reveal">
      <section class="mod s12 guestmod" :style="{ '--i': 0 }">
        <div class="guest">
          <span class="guest-ic"><Icon name="eye" :size="24" /></span>
          <div class="guest-tx">
            <h2>{{ t('c.guest.title') }}</h2>
            <p>{{ t('c.guest.desc') }}</p>
          </div>
          <div class="guest-p">
            <span
              v-for="chip in policyChips(guest.policy)"
              :key="chip.key"
              class="pc"
              :class="{ on: chip.on }"
              :title="chip.label"
            >
              <Icon :name="chip.icon" :size="15" />
            </span>
          </div>
          <Btn size="sm" @click="editGuest">{{ t('c.guest.settings') }}</Btn>
          <Switch
            :model-value="guest.enabled"
            :label="t('c.guest.title')"
            :disabled="switching"
            @update:model-value="toggleGuest"
          />
        </div>
      </section>

      <section class="mod s12" :style="{ '--i': 1 }">
        <header class="mod-h">
          <h2>{{ t('c.user.all') }}</h2>
          <span class="mod-note">{{ tn('c.user.count', users.length) }}</span>
        </header>
        <div class="utable">
          <div class="ur head" aria-hidden="true">
            <span>{{ t('c.user.col.user') }}</span>
            <span>{{ t('c.user.col.role') }}</span>
            <span>{{ t('c.user.col.playback') }}</span>
            <span>{{ t('c.user.col.libraries') }}</span>
            <span>{{ t('c.user.col.seen') }}</span>
            <span />
          </div>
          <button
            v-for="user in users"
            :key="user.id"
            type="button"
            class="ur"
            :class="{ off: user.disabled }"
            @click="edit(user)"
          >
            <span class="ur-u">
              <span class="pa" :style="{ '--h': nameHue(user.username), '--sz': '40px' }" aria-hidden="true">
                {{ initial(user.displayName) }}
              </span>
              <span>
                <b>{{ user.displayName }}</b>
                <small>{{ t('c.user.handle', { username: user.username }) }}</small>
              </span>
            </span>
            <span>
              <Tag :tone="user.role === 'admin' ? 'gold' : undefined">
                {{ user.role === 'admin' ? t('c.user.role.admin') : t('c.user.role.user') }}
              </Tag>
              <Tag v-if="user.id === auth.user?.id">{{ t('c.user.you') }}</Tag>
            </span>
            <span class="pcs">
              <span
                v-for="chip in policyChips(effective(user))"
                :key="chip.key"
                class="pc"
                :class="{ on: chip.on }"
                :title="chip.label"
              >
                <Icon :name="chip.icon" :size="15" />
                <span class="sr">{{ chip.on ? chip.label : '' }}</span>
              </span>
            </span>
            <span class="ur-l">{{ librariesText(user) }}</span>
            <span class="ur-s">
              <i v-if="user.online && !user.disabled" class="dot good" />{{ seenText(user) }}
            </span>
            <span class="ur-c"><Icon name="chevR" :size="18" /></span>
          </button>
        </div>
      </section>
    </div>

    <div v-else class="board" aria-busy="true">
      <div class="mod s12">
        <div class="sk sk-line short" />
        <div class="sk sk-line" />
      </div>
      <div class="mod s12">
        <div class="sk sk-line short" />
        <div class="sk sk-line" />
        <div class="sk sk-line" />
        <div class="sk sk-line" />
      </div>
    </div>

    <UserDrawer
      v-model:open="drawerOpen"
      :mode="drawerMode"
      :account="editing"
      :guest="guest"
      :libraries="libraries"
      :self-id="auth.user?.id"
      @saved="changed"
      @removed="changed"
      @guest="guestSaved"
    />
    <Confirm
      v-model:open="guestOffOpen"
      :title="t('c.guest.offQ')"
      :message="t('c.guest.offQD')"
      :confirm-label="t('c.guest.offConfirm')"
      danger
      :busy="switching"
      @confirm="setGuest(false)"
    />
  </ConsolePage>
</template>

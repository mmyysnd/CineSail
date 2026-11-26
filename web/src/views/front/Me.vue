<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import { ApiError, errorText } from '@/api/client'
import { clearHistory, fetchFavorites, fetchHistory, removeHistory } from '@/api/me'
import type { ItemCard } from '@/api/types'
import Btn from '@/components/base/Btn.vue'
import Confirm from '@/components/base/Confirm.vue'
import Icon from '@/components/base/Icon.vue'
import IconBtn from '@/components/base/IconBtn.vue'
import { toast } from '@/components/base/toast'
import Art from '@/components/media/Art.vue'
import EmptyState from '@/components/media/EmptyState.vue'
import ErrorState from '@/components/media/ErrorState.vue'
import MediaGrid from '@/components/media/MediaGrid.vue'
import { useAutoMore } from '@/composables/useAutoMore'
import { useInfiniteList } from '@/composables/useInfiniteList'
import { useOnline } from '@/composables/useOnline'
import { t } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useHomeStore } from '@/stores/home'
import { cardSubtitle, dayLabel, initial, progressPercent } from '@/utils/format'
import { wideImage } from '@/utils/image'

// "我的"：收藏与观看历史两个页签，各有自己的地址，共用这一个页面。
const props = defineProps<{ tab: 'favorites' | 'history' }>()

const route = useRoute()
const online = useOnline()
const home = useHomeStore()
const { user } = storeToRefs(useAuthStore())

const favorites = props.tab === 'favorites'
const list = useInfiniteList<ItemCard>((offset, signal) =>
  favorites ? fetchFavorites(offset, signal) : fetchHistory(offset, signal),
)
const { items, total, waiting, loadingMore, error, moreError, round } = list
const sentinel = ref<HTMLElement | null>(null)
const { retryMore } = useAutoMore(list, sentinel)

// ── 顶部的一行统计：当前页签的数量来自列表，另一个页签的只问一下总数。
const otherTotal = ref<number | null>(null)
let otherRequest: AbortController | undefined
async function loadOther() {
  otherRequest?.abort()
  const current = new AbortController()
  otherRequest = current
  try {
    const page = await (favorites ? fetchHistory : fetchFavorites)(0, current.signal, 1)
    if (!current.signal.aborted) otherTotal.value = page.total
  } catch {
    // 取不到时这一行先空着，不影响下面的列表。
  }
}
const statText = computed(() => {
  if (total.value === null || otherTotal.value === null) return ''
  const [f, h] = favorites ? [total.value, otherTotal.value] : [otherTotal.value, total.value]
  return t('me.stat', { f, h })
})

function load() {
  if (!user.value) return
  void list.reset()
  if (otherTotal.value === null) void loadOther()
}
onMounted(load)
// 登录状态没了（过期、被停用）就不再取；重新有了再取。
watch(
  () => user.value?.id,
  (id, before) => {
    if (id !== before) load()
  },
)
watch(online, (now) => {
  if (!now || !user.value) return
  if (otherTotal.value === null) void loadOther()
  if (error.value) void list.reset()
  else if (moreError.value) void retryMore()
})

const view = computed<'error' | 'wait' | 'empty' | 'list'>(() => {
  if (error.value) return 'error'
  if (waiting.value || total.value === null) return 'wait'
  return total.value === 0 || items.value.length === 0 ? 'empty' : 'list'
})

// ── 观看历史：按天分组
const days = computed(() => {
  const now = new Date()
  const groups: { label: string; items: ItemCard[] }[] = []
  for (const item of items.value) {
    const label = dayLabel(item.user?.lastPlayedAt ?? 0, now)
    const last = groups[groups.length - 1]
    if (last?.label === label) last.items.push(item)
    else groups.push({ label, items: [item] })
  }
  return groups
})

/** 历史里一条的标题：分集显示所属剧集的名字。 */
function titleOf(item: ItemCard): string {
  return item.series?.title ?? item.title
}
/** 标题下面一行：分集是"第几季第几集 + 集名"，其余是类别和年份。 */
function subOf(item: ItemCard): string {
  if (item.series) return cardSubtitle(item)
  const kind = item.type === 'video' ? t('kind.video') : t('kind.movie')
  return [kind, item.year].filter((part) => part !== undefined).join('　')
}
function percentOf(item: ItemCard): number {
  if (!item.user) return 0
  return item.user.played ? 100 : progressPercent(item.user)
}

/** 登录过期由全局统一处理并提示，这里不再重复提示。 */
function report(reason: unknown) {
  if (reason instanceof ApiError && (reason.code === 'unauthorized' || reason.code === 'account_disabled'))
    return
  toast(errorText(reason), 'warn')
}

// 同一条的请求还没回来时，再点一次不重复提交。
const removing = new Set<number>()
async function remove(item: ItemCard) {
  if (removing.has(item.id)) return
  removing.add(item.id)
  try {
    await removeHistory(item.id)
    items.value = items.value.filter((other) => other.id !== item.id)
    if (total.value !== null) total.value = Math.max(0, total.value - 1)
    home.drop()
    toast(t('toast.histRemoved'))
  } catch (reason) {
    report(reason)
  } finally {
    removing.delete(item.id)
  }
}

const confirming = ref(false)
const clearing = ref(false)
async function clearAll() {
  clearing.value = true
  try {
    await clearHistory()
    list.clear()
    total.value = 0
    home.drop()
    confirming.value = false
    toast(t('toast.histCleared'))
  } catch (reason) {
    report(reason)
  } finally {
    clearing.value = false
  }
}
</script>

<template>
  <!-- 没登录（访客可以浏览时会走到这里）：请先登录。 -->
  <div v-if="!user" class="page">
    <EmptyState icon="user" heading="h1" :title="t('me.guestT')" :text="t('me.guestD')">
      <Btn variant="solid" :to="{ path: '/login', query: { next: route.fullPath } }">
        {{ t('nav.login') }}
      </Btn>
    </EmptyState>
  </div>
  <div v-else class="page">
    <header class="page-h">
      <div class="me-h">
        <span class="avatar xl" aria-hidden="true">{{ initial(user.displayName) }}</span>
        <div>
          <h1>{{ user.displayName }}</h1>
          <!-- 数量没到之前这一行也占着位置，到了以后不会把下面的内容顶下去。 -->
          <p>{{ statText || ' ' }}</p>
        </div>
      </div>
      <div class="me-tools">
        <template v-if="!favorites && view === 'list'">
          <Btn class="me-clear" size="sm" variant="ghost" icon="trash" @click="confirming = true">
            {{ t('me.clear') }}
          </Btn>
          <!-- 手机上地方窄，换成只有图标的按钮，页签和它才排得进一行。 -->
          <IconBtn class="me-clear-m" icon="trash" :label="t('me.clear')" @click="confirming = true" />
        </template>
        <nav class="seg" :aria-label="t('me.tabs')">
          <RouterLink to="/me/favorites" active-class="" exact-active-class="on">
            <Icon name="heart" :size="16" />{{ t('me.favs') }}
          </RouterLink>
          <RouterLink to="/me/history" active-class="" exact-active-class="on">
            <Icon name="clock" :size="16" />{{ t('me.history') }}
          </RouterLink>
        </nav>
      </div>
    </header>

    <ErrorState v-if="view === 'error'" :busy="list.loading.value" @retry="load" />
    <template v-else-if="favorites">
      <EmptyState v-if="view === 'empty'" icon="heart" :title="t('me.noFavT')" :text="t('me.noFavD')">
        <Btn size="sm" to="/">{{ t('act.browse') }}</Btn>
      </EmptyState>
      <template v-else>
        <p v-if="view === 'wait'" class="sr" role="status">{{ t('state.loading') }}</p>
        <MediaGrid
          :key="round"
          :items="items"
          :placeholders="view === 'wait' ? 12 : 0"
          :loading-more="loadingMore"
        />
      </template>
    </template>
    <template v-else>
      <EmptyState v-if="view === 'empty'" icon="clock" :title="t('me.noHistT')" :text="t('me.noHistD')">
        <Btn size="sm" to="/">{{ t('act.browse') }}</Btn>
      </EmptyState>
      <section v-else-if="view === 'wait'" class="hist">
        <p class="sr" role="status">{{ t('state.loading') }}</p>
        <span class="sk hist-wait-h" aria-hidden="true" />
        <div class="hist-list" aria-hidden="true">
          <div v-for="n in 6" :key="n" class="hist-item">
            <div class="hist-link">
              <span class="sk wide wrap" />
              <div class="hist-tx">
                <span class="sk sk-line" />
                <span class="sk sk-line short" />
              </div>
            </div>
          </div>
        </div>
      </section>
      <template v-else>
        <section v-for="day in days" :key="day.label" class="hist">
          <h2>{{ day.label }}</h2>
          <div class="hist-list">
            <div v-for="item in day.items" :key="item.id" class="hist-item">
              <RouterLink class="hist-link" :to="`/play/${item.id}`">
                <div class="wrap">
                  <Art
                    :src="wideImage(item)"
                    :title="titleOf(item)"
                    :sub="item.year"
                    shape="wide"
                    :max="480"
                    sizes="168px"
                  />
                  <div class="prog"><i :style="{ width: `${percentOf(item)}%` }" /></div>
                </div>
                <div class="hist-tx">
                  <b>{{ titleOf(item) }}</b>
                  <span>{{ subOf(item) }}</span>
                  <em>
                    {{ item.user?.played ? t('me.finished') : t('me.watched', { n: percentOf(item) }) }}
                  </em>
                </div>
              </RouterLink>
              <IconBtn
                class="hist-x"
                icon="x"
                :icon-size="18"
                :label="t('me.remove')"
                @click="remove(item)"
              />
            </div>
          </div>
        </section>
        <div v-if="loadingMore" class="hist-list hist-more" aria-hidden="true">
          <div v-for="n in 2" :key="n" class="hist-item">
            <div class="hist-link">
              <span class="sk wide wrap" />
              <div class="hist-tx">
                <span class="sk sk-line" />
                <span class="sk sk-line short" />
              </div>
            </div>
          </div>
        </div>
      </template>
    </template>

    <div v-if="moreError" class="more-fail" role="alert">
      <span>{{ t('lib.moreFailed') }}</span>
      <Btn size="sm" icon="refresh" @click="retryMore">{{ t('act.retry') }}</Btn>
    </div>
    <div ref="sentinel" aria-hidden="true" />

    <Confirm
      v-model:open="confirming"
      :title="t('me.clearT')"
      :message="t('me.clearD')"
      :confirm-label="t('me.clear')"
      danger
      :busy="clearing"
      @confirm="clearAll"
    />
  </div>
</template>

<style>
.me-h {
  display: flex;
  align-items: center;
  gap: 20px;
  min-width: 0;
}
.me-h h1 {
  overflow-wrap: anywhere;
}
.me-tools {
  display: flex;
  align-items: center;
  gap: 10px;
}
.ibtn.me-clear-m {
  display: none;
}
.hist {
  margin-top: 38px;
}
.hist h2 {
  margin-bottom: 14px;
  font-size: var(--fs-20);
  font-weight: 650;
  letter-spacing: 0.01em;
}
.hist-list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 400px), 1fr));
  gap: 6px 28px;
}
/* 一条历史：整行是进入详情的链接，行尾另有一个"移除"按钮。 */
.hist-item {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 10px;
  margin: 0 -10px;
  border-radius: var(--r-l);
  transition: background var(--t-fast);
}
.hist-item:hover {
  background: var(--fill);
}
.hist-link {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 18px;
  border-radius: var(--r-s);
}
.hist-link .wrap {
  position: relative;
  width: 168px;
  flex: none;
  border-radius: var(--r-s);
  overflow: hidden;
}
.hist-link .ph {
  border-radius: var(--r-s);
}
.hist-link .prog {
  left: 8px;
  right: 8px;
  bottom: 7px;
}
.hist-tx {
  flex: 1;
  display: grid;
  gap: 3px;
  min-width: 0;
}
.hist-tx b {
  font-size: var(--fs-15);
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.hist-tx span {
  font-size: var(--fs-13);
  color: var(--text-2);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.hist-tx em {
  font-style: normal;
  font-size: var(--fs-12);
  color: var(--text-3);
}
/* "移除"按钮：鼠标移到这一行或键盘聚焦到它时才出现；没有悬停的设备（手机）上一直显示。 */
.hist-x {
  flex: none;
  opacity: 0;
  transition:
    opacity var(--t-fast),
    background var(--t-fast);
}
.hist-item:hover .hist-x,
.hist-item:focus-within .hist-x {
  opacity: 1;
}
/* 等内容时的骨架 */
.hist-wait-h {
  display: block;
  width: 72px;
  height: 20px;
  margin-bottom: 20px;
  border-radius: 6px;
}
.hist-tx .sk-line {
  margin-top: 0;
}
.hist-more {
  margin-top: 6px;
}
@media (hover: none) {
  .hist-x {
    opacity: 1;
  }
}
@media (max-width: 820px) {
  .me-h .avatar.xl {
    width: 60px;
    height: 60px;
    font-size: 24px;
  }
  /* 页签靠左、"清空"靠右排成一行。 */
  .me-tools {
    width: 100%;
    justify-content: space-between;
  }
  .me-tools .seg {
    order: -1;
  }
  .btn.me-clear {
    display: none;
  }
  .ibtn.me-clear-m {
    display: inline-grid;
  }
  .hist-link .wrap {
    width: 132px;
  }
}
</style>

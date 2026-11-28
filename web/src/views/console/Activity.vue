<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { errorText } from '@/api/client'
import { fetchActivity } from '@/api/console'
import type { ActivityEntry } from '@/api/types'
import Btn from '@/components/base/Btn.vue'
import Icon from '@/components/base/Icon.vue'
import { toast } from '@/components/base/toast'
import ErrorState from '@/components/media/ErrorState.vue'
import { t, tn } from '@/i18n'
import ConsolePage from './ConsolePage.vue'
import { activityIcon, activityText, pastLabel } from './text'

/** 一次取多少条。 */
const PAGE = 50

const entries = ref<ActivityEntry[]>([])
const total = ref(0)
const loaded = ref(false)
const loading = ref(false)
const more = ref(false)
const error = shallowRef<unknown>(null)
const now = ref(Date.now())
const controller = new AbortController()

const rest = computed(() => Math.max(0, total.value - entries.value.length))

async function load() {
  loading.value = true
  error.value = null
  try {
    const page = await fetchActivity(0, PAGE, controller.signal)
    now.value = Date.now()
    entries.value = page.items
    total.value = page.total
    loaded.value = true
  } catch (reason) {
    if (!controller.signal.aborted) error.value = reason
  } finally {
    loading.value = false
  }
}

async function loadMore() {
  if (more.value || !rest.value) return
  more.value = true
  try {
    const last = entries.value[entries.value.length - 1]
    const page = await fetchActivity(entries.value.length, PAGE, controller.signal)
    // 翻页的间隙可能又记了新的活动：只接上比已有的更早的那些，不出现重复。
    const older = last ? page.items.filter((entry) => entry.id < last.id) : page.items
    entries.value = [...entries.value, ...older]
    total.value = older.length ? page.total : entries.value.length
  } catch (reason) {
    if (!controller.signal.aborted) toast(errorText(reason), 'warn')
  } finally {
    more.value = false
  }
}

onMounted(() => void load())
onBeforeUnmount(() => controller.abort())
</script>

<template>
  <ConsolePage :title="t('c.act.page')" :subtitle="t('c.act.pageSub')">
    <template #actions>
      <Btn size="sm" icon="back" :icon-size="16" to="/console">{{ t('c.nav.overview') }}</Btn>
    </template>

    <ErrorState v-if="error && !loaded" :busy="loading" @retry="load" />

    <div v-else-if="loaded" class="board reveal">
      <section class="mod s12" :style="{ '--i': 0 }">
        <header class="mod-h">
          <h2>{{ t('c.act.all') }}</h2>
          <span class="mod-note">{{ tn('c.act.count', total) }}</span>
        </header>
        <div v-if="entries.length" class="list actlog">
          <div v-for="entry in entries" :key="entry.id" class="li wrap">
            <span class="li-ic" :class="{ warn: entry.level === 'warn', bad: entry.level === 'error' }">
              <Icon :name="activityIcon(entry)" :size="16" />
            </span>
            <div>
              <b>{{ activityText(entry) }}</b><span>{{ pastLabel(entry.at, now) }}</span>
            </div>
          </div>
        </div>
        <p v-else class="mod-empty">{{ t('c.act.empty') }}</p>
        <div v-if="rest" class="actlog-more">
          <Btn size="sm" :busy="more" @click="loadMore">{{ t('c.act.more') }}</Btn>
        </div>
      </section>
    </div>

    <div v-else class="board" aria-busy="true">
      <div class="mod s12">
        <div class="sk sk-line short" />
        <div class="sk sk-line" />
        <div class="sk sk-line" />
        <div class="sk sk-line" />
      </div>
    </div>
  </ConsolePage>
</template>

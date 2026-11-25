<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { ref, useId, watch } from 'vue'
import { useRoute } from 'vue-router'
import { MAX_QUERY } from '@/api/search'
import Icon from '@/components/base/Icon.vue'
import IconBtn from '@/components/base/IconBtn.vue'
import { useModal } from '@/composables/useModal'
import { useSearchSuggest } from '@/composables/useSearchSuggest'
import { t } from '@/i18n'
import { useShellStore } from '@/stores/shell'
import SearchPopover from './SearchPopover.vue'

// 手机端的全屏搜索层：导航栏的搜索图标打开它。里面是一个大号输入框，下面的内容与桌面的搜索下拉相同。
const route = useRoute()
const { searchOpen } = storeToRefs(useShellStore())
const search = useSearchSuggest()
const { text, answered, result, state, options, active, recent, trending } = search

const panel = ref<HTMLElement | null>(null)
const input = ref<HTMLInputElement | null>(null)
const listId = useId()

function close() {
  searchOpen.value = false
}

// 打开时锁住页面滚动、把焦点放进输入框并圈在层里；按 Esc 关闭，焦点回到搜索图标。
useModal(searchOpen, panel, close)

watch(searchOpen, (now) => {
  if (!now) {
    search.deactivate()
    return
  }
  // 在搜索结果页打开时带上正在看的那个词，方便接着改；其他页面从空白开始。
  const q = route.path === '/search' ? route.query.q : ''
  text.value = (Array.isArray(q) ? q[0] : q) ?? ''
  search.activate()
})

function onKeydown(e: KeyboardEvent) {
  // 输入法还在组字时，回车和方向键是给输入法用的。
  if (e.isComposing) return
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    search.move(e.key === 'ArrowDown' ? 1 : -1)
  } else if (e.key === 'Enter') {
    e.preventDefault()
    if (search.submit()) close()
  }
}

function fill(value: string) {
  search.fill(value)
  input.value?.focus()
}
</script>

<template>
  <div
    ref="panel"
    class="slayer"
    :class="{ open: searchOpen }"
    role="dialog"
    aria-modal="true"
    :aria-label="t('nav.search')"
    :inert="!searchOpen"
    tabindex="-1"
  >
    <div class="slayer-top" role="search">
      <label class="search-box big">
        <Icon name="search" :size="19" />
        <input
          ref="input"
          v-model="text"
          data-autofocus
          type="search"
          role="combobox"
          aria-autocomplete="list"
          aria-haspopup="listbox"
          :aria-expanded="options.length > 0"
          :aria-controls="options.length ? listId : undefined"
          :aria-activedescendant="active >= 0 ? `${listId}-${active}` : undefined"
          enterkeyhint="search"
          autocomplete="off"
          autocapitalize="off"
          spellcheck="false"
          :maxlength="MAX_QUERY"
          :placeholder="t('search.ph')"
          :aria-label="t('search.ph')"
          @keydown="onKeydown"
        />
      </label>
      <IconBtn icon="x" :label="t('act.close')" @click="close" />
    </div>
    <div class="slayer-body">
      <SearchPopover
        :state="state"
        :query="answered"
        :result="result"
        :options="options"
        :active="active"
        :trending="trending"
        :recent="recent"
        :list-id="listId"
        @pick="search.pick"
        @fill="fill"
        @clear-recent="search.forget"
      />
    </div>
  </div>
</template>

<style>
.slayer {
  display: none;
}
@media (max-width: 820px) {
  /* 与手机菜单同一种全屏玻璃面板，叠在导航栏之上。 */
  .slayer {
    display: flex;
    flex-direction: column;
    position: fixed;
    inset: 0;
    z-index: 60;
    background: var(--glass-strong);
    -webkit-backdrop-filter: blur(34px) saturate(180%);
    backdrop-filter: blur(34px) saturate(180%);
    outline: none;
    opacity: 0;
    visibility: hidden;
    transition:
      opacity var(--t-mid) var(--ease),
      visibility 0s var(--t-mid);
  }
  .slayer.open {
    opacity: 1;
    visibility: visible;
    transition-delay: 0s;
  }
  .slayer-top {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: max(10px, env(safe-area-inset-top)) 12px 10px var(--gutter);
  }
  .slayer-top .search-box {
    flex: 1;
    min-width: 0;
  }
  .slayer-body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overscroll-behavior: contain;
    padding: 4px calc(var(--gutter) - 10px) max(26px, env(safe-area-inset-bottom));
  }
}
</style>

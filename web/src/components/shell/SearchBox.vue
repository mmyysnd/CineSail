<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId, watch } from 'vue'
import { useRoute } from 'vue-router'
import { MAX_QUERY } from '@/api/search'
import Icon from '@/components/base/Icon.vue'
import { useHotkeys } from '@/composables/useHotkeys'
import { useSearchSuggest } from '@/composables/useSearchSuggest'
import { t } from '@/i18n'
import SearchPopover from './SearchPopover.vue'

const route = useRoute()
const search = useSearchSuggest()
const { text, answered, result, state, options, active, recent, trending } = search

const root = ref<HTMLElement | null>(null)
const input = ref<HTMLInputElement | null>(null)
const listId = useId()
/** 搜索框正在用：聚焦或输入时打开，按 Esc、点到外面、焦点离开、换页时关上。 */
const open = ref(false)
/** 没输入、也没有"最近搜索"和"大家在搜"时，不弹一个空的浮层。 */
const hasContent = computed(
  () => state.value !== 'idle' || recent.value.length > 0 || trending.value.length > 0,
)
const shown = computed(() => open.value && hasContent.value)

function onOutside(e: Event) {
  if (root.value && e.target instanceof Node && !root.value.contains(e.target)) close()
}

function show() {
  if (open.value) return
  open.value = true
  search.activate()
  document.addEventListener('pointerdown', onOutside, true)
}

function close() {
  if (!open.value) return
  open.value = false
  search.deactivate()
  document.removeEventListener('pointerdown', onOutside, true)
}

function onFocusout(e: FocusEvent) {
  const to = e.relatedTarget
  if (to instanceof Node && !root.value?.contains(to)) close()
}

function onKeydown(e: KeyboardEvent) {
  // 输入法还在组字时，回车和方向键是给输入法用的。
  if (e.isComposing) return
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    show()
    search.move(e.key === 'ArrowDown' ? 1 : -1)
  } else if (e.key === 'Enter') {
    e.preventDefault()
    if (search.submit()) leave()
  } else if (e.key === 'Escape') {
    // 浏览器默认会把搜索框清空；这里只收起，文字留着。
    e.preventDefault()
    leave()
  }
}

/** 收起浮层并让搜索框失去焦点。 */
function leave() {
  close()
  input.value?.blur()
}

function fill(value: string) {
  search.fill(value)
  input.value?.focus()
}

// 按 / 直接开始搜索。窄屏下搜索框不显示（offsetParent 为空），这时不抢焦点。
useHotkeys({
  '/': (e) => {
    const el = input.value
    if (!el || !el.offsetParent) return
    e.preventDefault()
    el.focus()
    el.select()
  },
})

// 换页后收起；到了搜索结果页，搜索框里显示正在看的那个词。
watch(
  () => route.fullPath,
  () => {
    leave()
    if (route.path !== '/search') return
    const q = route.query.q
    text.value = (Array.isArray(q) ? q[0] : q) ?? ''
  },
  { immediate: true },
)

onBeforeUnmount(() => document.removeEventListener('pointerdown', onOutside, true))
</script>

<template>
  <div ref="root" class="search" :class="{ open: shown }" role="search" @focusout="onFocusout">
    <label class="search-box">
      <Icon name="search" :size="17" />
      <input
        id="q"
        ref="input"
        v-model="text"
        type="search"
        role="combobox"
        aria-autocomplete="list"
        aria-haspopup="listbox"
        :aria-expanded="shown"
        :aria-controls="options.length ? listId : undefined"
        :aria-activedescendant="active >= 0 ? `${listId}-${active}` : undefined"
        autocomplete="off"
        spellcheck="false"
        :maxlength="MAX_QUERY"
        :placeholder="t('search.ph')"
        :aria-label="t('search.ph')"
        @focus="show"
        @input="show"
        @keydown="onKeydown"
      />
      <kbd aria-hidden="true">/</kbd>
    </label>
    <!-- 在浮层里按下鼠标不带走输入框的焦点：点筹码后可以接着打字。 -->
    <div class="search-pop glass" :inert="!shown" @mousedown.prevent>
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
.search {
  position: relative;
  margin-right: 6px;
}
.search-box {
  display: flex;
  align-items: center;
  gap: 9px;
  height: 38px;
  width: 220px;
  padding: 0 12px;
  border-radius: var(--r-pill);
  background: var(--fill);
  color: var(--text-2);
  cursor: text;
  transition:
    width var(--t-mid) var(--ease-out),
    background var(--t-fast),
    box-shadow var(--t-fast);
}
.search-box input {
  flex: 1;
  min-width: 0;
  border: 0;
  outline: 0;
  background: none;
  font-size: var(--fs-13);
  color: var(--text);
}
.search-box input::placeholder {
  color: var(--text-3);
}
.search-box input::-webkit-search-cancel-button {
  display: none;
}
.search-box kbd {
  font: 500 11px/1 var(--font);
  padding: 4px 6px;
  border-radius: 6px;
  border: 1px solid var(--hairline-strong);
  color: var(--text-3);
}
.search.open .search-box kbd,
.search-box:focus-within kbd {
  display: none;
}
.search.open .search-box,
.search-box:focus-within {
  width: 320px;
  background: var(--fill-hover);
}
/* 页面里的大号搜索框：手机上的搜索层与搜索结果页用。 */
.search-box.big {
  width: 100%;
  height: 50px;
  padding: 0 18px;
}
.search-box.big input {
  font-size: var(--fs-17);
}
.search-pop {
  position: absolute;
  top: calc(100% + 12px);
  right: 0;
  width: 420px;
  max-height: min(72vh, 620px);
  overflow: auto;
  padding: 8px;
  border-radius: var(--r-l);
  background: var(--glass-strong);
  box-shadow: var(--shadow-pop);
  color: var(--text);
  opacity: 0;
  transform: translateY(-8px) scale(0.98);
  transform-origin: top right;
  pointer-events: none;
  transition:
    opacity var(--t-fast),
    transform var(--t-mid) var(--ease-out);
}
.search.open .search-pop {
  opacity: 1;
  transform: none;
  pointer-events: auto;
}
@media (max-width: 1100px) {
  .search-box {
    width: 170px;
  }
  .search.open .search-box,
  .search-box:focus-within {
    width: 240px;
  }
  .search-box.big {
    width: 100%;
  }
}
</style>

<script setup lang="ts">
import { ref } from 'vue'
import Icon from '@/components/base/Icon.vue'
import { useHotkeys } from '@/composables/useHotkeys'
import { t } from '@/i18n'

const query = defineModel<string>({ default: '' })
const input = ref<HTMLInputElement | null>(null)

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
</script>

<template>
  <div class="search" role="search">
    <label class="search-box">
      <Icon name="search" :size="17" />
      <input
        id="q"
        ref="input"
        v-model="query"
        type="search"
        autocomplete="off"
        spellcheck="false"
        :placeholder="t('search.ph')"
        :aria-label="t('search.ph')"
      />
      <kbd aria-hidden="true">/</kbd>
    </label>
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
.search-box:focus-within kbd {
  display: none;
}
.search-box:focus-within {
  width: 320px;
  background: var(--fill-hover);
}
@media (max-width: 1100px) {
  .search-box {
    width: 170px;
  }
  .search-box:focus-within {
    width: 240px;
  }
}
</style>

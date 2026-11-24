<script setup lang="ts">
import type { HomeRow } from '@/api/types'
import EmptyState from '@/components/media/EmptyState.vue'
import Poster from '@/components/media/Poster.vue'
import Scroller from '@/components/media/Scroller.vue'
import WideCard from '@/components/media/WideCard.vue'
import { t } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useSiteStore } from '@/stores/site'

const site = useSiteStore()
const auth = useAuthStore()

function rowTitle(row: HomeRow): string {
  if (row.kind === 'resume') return t('home.continue')
  if (row.kind === 'recent') return t('home.recent')
  if (row.kind === 'top') return t('home.top')
  return row.library?.name ?? ''
}
</script>

<template>
  <div v-if="site.homeRows.length" class="home-rows">
    <Scroller
      v-for="row in site.homeRows"
      :key="row.key"
      :title="rowTitle(row)"
      :to="row.kind === 'library' && row.library ? `/lib/${row.library.id}` : undefined"
      :wide="row.style === 'wide'"
    >
      <template v-for="item in row.items" :key="item.id">
        <WideCard
          v-if="row.style === 'wide'"
          :item="item"
          :to="`/item/${item.id}`"
          :resume="row.kind === 'resume'"
        />
        <Poster v-else :item="item" :to="`/item/${item.id}`" />
      </template>
    </Scroller>
  </div>
  <div v-else class="page">
    <EmptyState icon="film" heading="h1" :title="t('home.emptyT')">
      <template #text>
        {{ t('home.emptyD') }}
        <template v-if="auth.isAdmin"><br />{{ t('home.emptyAdmin') }}</template>
      </template>
    </EmptyState>
  </div>
</template>

<style scoped>
.home-rows {
  padding: calc(var(--nav-h) + 8px) 0 80px;
}
@media (max-width: 820px) {
  .home-rows {
    padding-bottom: 72px;
  }
}
</style>

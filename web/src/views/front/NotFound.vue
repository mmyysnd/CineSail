<script setup lang="ts">
import Btn from '@/components/base/Btn.vue'
import EmptyState from '@/components/media/EmptyState.vue'
import { t } from '@/i18n'
</script>

<template>
  <div class="page">
    <EmptyState icon="film" heading="h1" :title="t('nf.t')" :text="t('nf.d')">
      <Btn variant="solid" to="/">{{ t('act.backHome') }}</Btn>
    </EmptyState>
  </div>
</template>

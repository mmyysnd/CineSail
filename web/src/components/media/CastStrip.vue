<script setup lang="ts">
import { RouterLink } from 'vue-router'
import type { Person } from '@/api/types'
import { t } from '@/i18n'
import PersonAvatar from './PersonAvatar.vue'

defineProps<{ people: Person[] }>()
</script>

<template>
  <section class="sec">
    <h2>{{ t('detail.cast') }}</h2>
    <div class="cast" role="group" :aria-label="t('detail.cast')">
      <RouterLink
        v-for="person in people"
        :key="person.id"
        class="person"
        :to="{ path: '/search', query: { q: person.name } }"
      >
        <PersonAvatar :name="person.name" :src="person.image" :size="92" />
        <b>{{ person.name }}</b>
        <span v-if="person.role">{{ t('detail.role', { role: person.role }) }}</span>
      </RouterLink>
    </div>
  </section>
</template>

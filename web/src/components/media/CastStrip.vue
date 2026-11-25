<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import type { Person } from '@/api/types'
import { t } from '@/i18n'
import { useSiteStore } from '@/stores/site'
import PersonAvatar from './PersonAvatar.vue'

defineProps<{ people: Person[] }>()

const site = useSiteStore()
/** 搜索可用之后，点一位演员就去看他出演的全部内容；在那之前只是一排名字，不做成点了没反应的链接。 */
const linked = computed(() => site.features.search)
</script>

<template>
  <section class="sec">
    <h2>{{ t('detail.cast') }}</h2>
    <!-- 人多时横向滚动。里面没有可聚焦的东西时，让这一排自己能被键盘聚焦并用方向键滚动。 -->
    <div class="cast" role="group" :aria-label="t('detail.cast')" :tabindex="linked ? undefined : 0">
      <component
        :is="linked ? RouterLink : 'div'"
        v-for="person in people"
        :key="person.id"
        class="person"
        v-bind="linked ? { to: { path: '/search', query: { q: person.name } } } : {}"
      >
        <PersonAvatar :name="person.name" :src="person.image" :size="92" />
        <b>{{ person.name }}</b>
        <span v-if="person.role">{{ t('detail.role', { role: person.role }) }}</span>
      </component>
    </div>
  </section>
</template>

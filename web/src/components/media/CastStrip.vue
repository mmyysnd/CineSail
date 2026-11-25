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

<style>
.cast {
  display: flex;
  gap: clamp(16px, 2vw, 30px);
  overflow-x: auto;
  scrollbar-width: none;
  padding: 4px var(--gutter);
  margin: -4px calc(-1 * var(--gutter));
}
.cast::-webkit-scrollbar {
  display: none;
}
/* 这一排会裁掉溢出的内容，聚焦环画在里面才看得全。 */
.cast:focus-visible {
  outline-offset: -2px;
  border-radius: var(--r-s);
}
.person {
  display: grid;
  justify-items: center;
  align-content: start;
  gap: 3px;
  text-align: center;
  width: 108px;
  flex: none;
}
.person .pa {
  margin-bottom: 9px;
  transition: transform var(--t-mid) var(--ease-out);
}
a.person:hover .pa {
  transform: scale(1.06);
}
.person b {
  font-size: var(--fs-13);
  font-weight: 600;
}
.person span {
  font-size: var(--fs-12);
  color: var(--text-3);
}
</style>

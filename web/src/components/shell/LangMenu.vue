<script setup lang="ts">
import IconBtn from '@/components/base/IconBtn.vue'
import MenuItem from '@/components/base/MenuItem.vue'
import Popover from '@/components/base/Popover.vue'
import { lang, languages, setLang, t } from '@/i18n'
</script>

<template>
  <Popover :label="t('nav.language')">
    <template #trigger="{ attrs }">
      <IconBtn icon="globe" :label="t('nav.language')" v-bind="attrs" />
    </template>
    <MenuItem
      v-for="l in languages"
      :key="l.id"
      :checked="l.id === lang"
      :hint="l.hint"
      :lang="l.id"
      @click="setLang(l.id)"
    >
      {{ l.name }}
    </MenuItem>
  </Popover>
</template>

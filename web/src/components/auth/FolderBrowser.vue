<script setup lang="ts">
import { ref, watch } from 'vue'
import { request, errorText } from '@/api/client'
import type { DirectoryListing } from '@/api/types'
import Btn from '@/components/base/Btn.vue'
import Drawer from '@/components/base/Drawer.vue'
import Icon from '@/components/base/Icon.vue'
import ErrorState from '@/components/media/ErrorState.vue'
import { useAsync } from '@/composables/useAsync'
import { t } from '@/i18n'

const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ select: [path: string] }>()
const path = ref('')
const { data, loading, error, reload } = useAsync((signal) =>
  request<DirectoryListing>(`/api/setup/browse?path=${encodeURIComponent(path.value)}`, { signal }),
)
watch(open, (value) => {
  if (value) {
    path.value = ''
    void reload()
  }
})
function visit(next: string) {
  path.value = next
  void reload()
}
function select() {
  if (!data.value?.path) return
  emit('select', data.value.path)
  open.value = false
}
</script>

<template>
  <Drawer v-model:open="open" :title="t('setup.browse')" :subtitle="t('setup.pathHint')">
    <div class="folder-browser">
      <Btn
        v-if="data?.parent !== undefined && data.parent !== data.path"
        icon="chevL"
        :disabled="loading"
        @click="visit(data?.parent ?? '')"
        >{{ t('setup.parent') }}</Btn
      >
      <p class="folder-path">{{ data?.path || t('setup.roots') }}</p>
      <p v-if="loading" role="status">{{ t('state.loading') }}</p>
      <ErrorState v-else-if="error" :text="errorText(error)" @retry="reload" />
      <template v-else>
        <p v-if="data && !data.dirs.length">{{ t('setup.noFolders') }}</p>
        <button
          v-for="dir in data?.dirs"
          :key="dir.path"
          type="button"
          class="folder-dir"
          @click="visit(dir.path)"
        >
          <Icon name="folder" :size="20" /><span>{{ dir.name }}</span
          ><Icon name="chevR" :size="16" />
        </button>
      </template>
    </div>
    <template #footer
      ><Btn variant="solid" :disabled="loading || !!error || !data?.path" @click="select">{{
        t('setup.chooseFolder')
      }}</Btn></template
    >
  </Drawer>
</template>

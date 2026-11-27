<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { ApiError, errorText, request } from '@/api/client'
import type { DirectoryListing } from '@/api/types'
import Banner from '@/components/base/Banner.vue'
import Btn from '@/components/base/Btn.vue'
import Drawer from '@/components/base/Drawer.vue'
import Icon from '@/components/base/Icon.vue'
import IconBtn from '@/components/base/IconBtn.vue'
import ErrorState from '@/components/media/ErrorState.vue'
import { useAsync } from '@/composables/useAsync'
import { t } from '@/i18n'

const props = withDefaults(
  defineProps<{
    /** 列出文件夹的接口。初始化向导用默认值；初始化完成后那个接口永久关闭，后台传自己的管理员接口。 */
    endpoint?: string
  }>(),
  { endpoint: '/api/setup/browse' },
)
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ select: [path: string] }>()

/** 正要打开的文件夹；空表示最上层（Windows 上是磁盘列表）。 */
const target = ref('')
const body = ref<HTMLElement | null>(null)
const { data, loading, error, reload } = useAsync((signal) =>
  request<DirectoryListing>(`${props.endpoint}?path=${encodeURIComponent(target.value)}`, { signal }),
)
/** 最上层没有"上一级"。 */
const canGoUp = computed(() => !!data.value?.path && data.value.path !== '/')
const failure = computed(() =>
  error.value instanceof ApiError && error.value.code === 'validation'
    ? t('setup.openFailed')
    : errorText(error.value),
)

watch(open, (value) => {
  if (!value) return
  // 每次打开都从最上层重新开始，不留上一次的内容。
  data.value = undefined
  target.value = ''
  void reload()
})

async function visit(next: string) {
  if (loading.value) return
  target.value = next
  await reload()
  await nextTick()
  // 刚点过的那一行已经换掉了：把焦点交给新列表的第一项，键盘可以接着往下走。
  const first = body.value?.querySelector<HTMLElement>('.fb-item')
  ;(first ?? body.value)?.focus()
}
function select() {
  if (!data.value?.path) return
  emit('select', data.value.path)
  open.value = false
}
</script>

<template>
  <Drawer v-model:open="open" :title="t('setup.browse')" :subtitle="t('setup.browseD')">
    <div ref="body" class="fb" tabindex="-1">
      <p class="sr" role="status">{{ loading ? t('state.loading') : '' }}</p>
      <!-- 第一次打开：整块骨架。 -->
      <div v-if="!data && loading" class="fb-list" aria-hidden="true">
        <div v-for="row in 7" :key="row" class="fb-item">
          <span class="sk fb-sk-ic" /><span class="sk fb-sk" :class="{ short: row % 3 === 0 }" />
        </div>
      </div>
      <ErrorState v-else-if="!data" :text="failure" :busy="loading" @retry="reload" />
      <template v-else>
        <div class="fb-head">
          <IconBtn
            icon="chevL"
            :label="t('setup.parent')"
            filled
            :disabled="!canGoUp || loading"
            @click="visit(data.parent)"
          />
          <span class="fb-path" :class="{ mono: !!data.path }">{{ data.path || t('setup.roots') }}</span>
        </div>
        <Banner v-if="error" tone="bad">{{ failure }}</Banner>
        <p v-if="!data.dirs.length" class="fb-empty">{{ t('setup.noFolders') }}</p>
        <!-- 换文件夹时保留原来的列表，新内容到了再替换，不闪一下空白。 -->
        <div v-else class="fb-list" :class="{ busy: loading }" :aria-busy="loading">
          <button
            v-for="dir in data.dirs"
            :key="dir.path"
            type="button"
            class="fb-item"
            @click="visit(dir.path)"
          >
            <span class="fb-ic"><Icon name="folder" :size="18" /></span
            ><span class="fb-name">{{ dir.name }}</span
            ><Icon name="chevR" :size="16" />
          </button>
        </div>
      </template>
    </div>
    <template #footer>
      <Btn @click="open = false">{{ t('act.cancel') }}</Btn>
      <Btn variant="solid" :disabled="loading || !data?.path" @click="select">{{
        t('setup.chooseFolder')
      }}</Btn>
    </template>
  </Drawer>
</template>

<style>
/* 文件夹选择器：行的尺寸沿用后台原型的列表行（34px 图标块、8px 10px 内边距、悬停底色）。 */
.fb {
  display: grid;
  gap: 12px;
  align-content: start;
  outline: none;
}
.fb-head {
  display: flex;
  align-items: center;
  gap: 12px;
}
.fb-path {
  flex: 1;
  min-width: 0;
  font-size: var(--fs-13);
  color: var(--text-2);
  overflow-wrap: anywhere;
}
.fb-list {
  display: grid;
  gap: 2px;
  margin: 0 -10px;
  transition: opacity var(--t-fast);
}
.fb-list.busy {
  opacity: 0.5;
  pointer-events: none;
}
.fb-item {
  display: flex;
  align-items: center;
  gap: 14px;
  width: 100%;
  padding: 8px 10px;
  border-radius: var(--r-s);
  text-align: left;
  color: var(--text-3);
  transition: background var(--t-fast);
}
button.fb-item:hover,
button.fb-item:focus-visible {
  background: var(--fill);
}
button.fb-item:focus-visible {
  border-radius: var(--r-s);
  outline-offset: -2px;
}
.fb-ic {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  flex: none;
  display: grid;
  place-items: center;
  background: var(--fill);
  color: var(--text-2);
}
.fb-name {
  flex: 1;
  min-width: 0;
  font-size: var(--fs-15);
  font-weight: 550;
  color: var(--text);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
/* 骨架行：与真实的一行同样高，内容到了不会跳动。 */
.sk.fb-sk-ic {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  flex: none;
}
.sk.fb-sk {
  width: 46%;
  height: 12px;
  border-radius: 6px;
}
.sk.fb-sk.short {
  width: 28%;
}
.fb-empty {
  padding: 28px 0;
  text-align: center;
  font-size: var(--fs-13);
  color: var(--text-3);
}
</style>

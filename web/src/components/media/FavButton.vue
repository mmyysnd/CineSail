<script setup lang="ts">
import { computed } from 'vue'
import type { UserState } from '@/api/types'
import IconBtn from '@/components/base/IconBtn.vue'
import { useItemActions } from '@/composables/useItemActions'
import { t } from '@/i18n'
import { useAuthStore } from '@/stores/auth'

const props = defineProps<{
  /** 要收藏的条目；必须是响应式对象，点击后心形才会跟着变。 */
  item: { id: number; user?: UserState }
}>()

const auth = useAuthStore()
const { toggleFavorite } = useItemActions()
const on = computed(() => props.item.user?.favorite === true)
</script>

<template>
  <!-- 压在大图上的收藏按钮。收藏是个人记录：没有登录的访问者（访客）看不到它。 -->
  <IconBtn
    v-if="auth.user"
    :icon="on ? 'heartFill' : 'heart'"
    :label="t(on ? 'act.unfav' : 'act.fav')"
    :class="{ faved: on }"
    glassy
    large
    @click="toggleFavorite(item)"
  />
</template>

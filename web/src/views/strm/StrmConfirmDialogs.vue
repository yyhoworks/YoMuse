<script setup lang="ts">
import type { StrmRule } from './strmTypes'
import type { PendingStrmDelete } from './useStrmWorkbench'

const props = defineProps<{
  deleteConfirmOpen: boolean
  pendingDelete: PendingStrmDelete | null
  drawerDeleting: boolean
  drawerBusy: boolean
  fullConfirmOpen: boolean
  pendingFullRule: StrmRule | null
}>()

const emit = defineEmits<{
  'update:deleteConfirmOpen': [value: boolean]
  'confirm-delete': []
  'update:fullConfirmOpen': [value: boolean]
  'switch-targeted': [rule?: StrmRule]
  'confirm-full': []
}>()

const deleteOpen = computed({
  get: () => props.deleteConfirmOpen,
  set: (v: boolean) => emit('update:deleteConfirmOpen', v),
})

const fullOpen = computed({
  get: () => props.fullConfirmOpen,
  set: (v: boolean) => emit('update:fullConfirmOpen', v),
})
</script>

<template>
  <VDialog v-model="deleteOpen" max-width="420">
    <VCard>
      <VCardTitle class="text-subtitle-1 font-weight-bold">
        {{ props.pendingDelete?.kind === 'account' ? '确认删除网盘账号？' : '确认删除 STRM 规则？' }}
      </VCardTitle>
      <VCardText class="text-body-2 text-medium-emphasis">
        <template v-if="props.pendingDelete?.kind === 'account'">
          即将删除网盘账号「{{ props.pendingDelete.name }}」。
          <span v-if="props.pendingDelete.linkedRuleCount > 0" class="text-warning font-weight-medium">
            当前有 {{ props.pendingDelete.linkedRuleCount }} 条 STRM 规则关联此账号，删除后相关 302 播放与同步将失效。
          </span>
          <span v-else>不会删除网盘中的实际文件。</span>
        </template>
        <template v-else>
          即将删除规则「{{ props.pendingDelete?.name }}」，已生成的本地 STRM 与网盘文件不受影响。
        </template>
      </VCardText>
      <VCardActions>
        <VSpacer />
        <VBtn size="small" variant="text" :disabled="props.drawerDeleting" @click="deleteOpen = false">取消</VBtn>
        <VBtn size="small" color="error" variant="flat" :loading="props.drawerDeleting" :disabled="props.drawerBusy" @click="emit('confirm-delete')">
          确认删除
        </VBtn>
      </VCardActions>
    </VCard>
  </VDialog>

  <VDialog v-model="fullOpen" max-width="420">
    <VCard>
      <VCardTitle class="text-subtitle-1 font-weight-bold">确认全量扫描？</VCardTitle>
      <VCardText class="text-body-2 text-medium-emphasis">
        将对「{{ props.pendingFullRule?.name }}」执行全盘递归扫描。若只需入库刚转存的新片，建议改用「定向目录」更快且防风控。
      </VCardText>
      <VCardActions>
        <VBtn
          size="small"
          variant="tonal"
          color="primary"
          @click="fullOpen = false; emit('switch-targeted', props.pendingFullRule || undefined)"
        >
          改用定向目录
        </VBtn>
        <VSpacer />
        <VBtn size="small" variant="text" @click="fullOpen = false">取消</VBtn>
        <VBtn size="small" color="warning" variant="flat" @click="emit('confirm-full')">确认全量</VBtn>
      </VCardActions>
    </VCard>
  </VDialog>
</template>

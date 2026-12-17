<script setup lang="ts">
import MigrationCenterPanel from './MigrationCenterPanel.vue'
import type { LinkedDeleteItem } from './strmTypes'

const props = defineProps<{
  linkedDeleteQueue: LinkedDeleteItem[]
  maintenanceOutput: string
  migrateOutputDir: string
  migrateOldPrefix: string
  migrateNewPrefix: string
}>()

const emit = defineEmits<{
  'update:migrateOutputDir': [val: string]
  'update:migrateOldPrefix': [val: string]
  'update:migrateNewPrefix': [val: string]
  'run-repair': [dryRun: boolean]
  'run-migrate-prefix': [dryRun: boolean]
  'undo-linked-delete': [id: string]
  'migrated': []
}>()

const showDataMigration = ref(false)
const showAllHistory = ref(false)

const pendingDeletes = computed(() => props.linkedDeleteQueue.filter(i => i.status === 'pending'))
const historyDeletes = computed(() => props.linkedDeleteQueue.filter(i => i.status !== 'pending'))
const visibleHistoryDeletes = computed(() =>
  showAllHistory.value ? historyDeletes.value : historyDeletes.value.slice(0, 5),
)

function formatDeleteStatus(status: string) {
  switch (status) {
    case 'pending':
      return '待执行'
    case 'processing':
      return '执行中'
    case 'trashed':
    case 'done':
    case 'deleted':
      return '已完成（回收站/清理）'
    case 'undone':
    case 'cancelled':
      return '已撤销'
    case 'failed':
    case 'error':
      return '执行失败'
    default:
      return status
  }
}
</script>

<template>
  <div class="ym-ops-wrap">
    <VAlert v-if="maintenanceOutput" type="info" variant="tonal" density="compact" class="ym-mono">
      {{ maintenanceOutput }}
    </VAlert>

    <div class="ym-ops-grid">
      <!-- Missing STRM Repair -->
      <div class="ym-ops-box">
        <div>
          <div class="ym-ops-title">缺失 STRM 修复</div>
          <div class="ym-ops-desc">核对索引与本地文件，先预览差异再补齐，不覆盖冲突。</div>
        </div>
        <div class="d-flex flex-wrap gap-2">
          <VBtn size="small" variant="tonal" @click="emit('run-repair', true)">试运行</VBtn>
          <VBtn size="small" color="primary" variant="flat" @click="emit('run-repair', false)">补齐缺失</VBtn>
        </div>
      </div>

      <!-- Emby Delayed Linked Delete -->
      <div class="ym-ops-box">
        <div>
          <div class="ym-ops-head">
            <span class="ym-ops-title">Emby 延迟回收站</span>
            <VChip size="x-small" :color="pendingDeletes.length > 0 ? 'warning' : 'success'" variant="tonal" class="tabular-nums">
              {{ pendingDeletes.length }} 待执行
            </VChip>
          </div>
          <div v-if="pendingDeletes.length > 0 || historyDeletes.length > 0" class="ym-del-list">
            <div v-for="item in pendingDeletes" :key="item.id" class="ym-del-item">
              <div class="ym-del-copy">
                <div class="ym-del-name">{{ item.name }}</div>
                <div class="ym-del-path ym-mono">{{ item.dest_path }} · {{ formatDeleteStatus(item.status) }}</div>
                <div v-if="item.error_msg" class="text-caption text-error mt-1">{{ item.error_msg }}</div>
              </div>
              <VBtn
                size="x-small"
                color="primary"
                variant="tonal"
                @click="emit('undo-linked-delete', item.id)"
              >
                撤销
              </VBtn>
            </div>
            <div v-for="item in visibleHistoryDeletes" :key="item.id" class="ym-del-item">
              <div class="ym-del-copy">
                <div class="ym-del-name">{{ item.name }}</div>
                <div class="ym-del-path ym-mono">{{ item.dest_path }} · {{ formatDeleteStatus(item.status) }}</div>
                <div v-if="item.error_msg" class="text-caption text-error mt-1">{{ item.error_msg }}</div>
              </div>
            </div>
            <VBtn
              v-if="historyDeletes.length > 5"
              size="x-small"
              variant="text"
              color="primary"
              class="align-self-start px-1 tabular-nums"
              @click="showAllHistory = !showAllHistory"
            >
              {{ showAllHistory ? '收起历史记录' : `展开其余 ${historyDeletes.length - 5} 条历史记录` }}
            </VBtn>
          </div>
          <div v-else class="ym-ops-desc">当前无待执行项（仅延迟移入云端回收站，不永久删除）。</div>
        </div>
      </div>

      <!-- Prefix Migration -->
      <div class="ym-ops-box">
        <div>
          <div class="ym-ops-title mb-2">播放入口前缀迁移</div>
          <VTextField
            :model-value="migrateOutputDir"
            label="本地 STRM 根目录"
            placeholder="例如 /strm/media"
            density="compact"
            variant="outlined"
            hide-details
            class="mb-2"
            @update:model-value="emit('update:migrateOutputDir', $event)"
          />
          <VTextField
            :model-value="migrateOldPrefix"
            label="旧播放前缀"
            placeholder="例如 http://192.168.1.10:8095"
            density="compact"
            variant="outlined"
            hide-details
            class="mb-2"
            @update:model-value="emit('update:migrateOldPrefix', $event)"
          />
          <VTextField
            :model-value="migrateNewPrefix"
            label="新播放前缀"
            placeholder="例如 http://192.168.1.10:8798"
            density="compact"
            variant="outlined"
            hide-details
            @update:model-value="emit('update:migrateNewPrefix', $event)"
          />
        </div>
        <div class="d-flex flex-wrap gap-2">
          <VBtn size="small" variant="tonal" @click="emit('run-migrate-prefix', true)">试运行</VBtn>
          <VBtn size="small" color="primary" variant="flat" @click="emit('run-migrate-prefix', false)">确认迁移</VBtn>
        </div>
      </div>

      <!-- Data Migration Entry -->
      <div class="ym-ops-box">
        <div>
          <div class="ym-ops-title">历史数据导入</div>
          <div class="ym-ops-desc">从 YoLink 或 MP3 无损迁移配置、账号与规则（继承原签名密钥）。</div>
        </div>
        <div>
          <VBtn size="small" variant="tonal" color="primary" @click="showDataMigration = !showDataMigration">
            {{ showDataMigration ? '收起数据迁移面板' : '展开数据迁移面板' }}
          </VBtn>
        </div>
      </div>
    </div>

    <div v-if="showDataMigration" class="ym-migration-panel">
      <MigrationCenterPanel @migrated="emit('migrated')" />
    </div>
  </div>
</template>

<style lang="scss" scoped>
.ym-ops-wrap {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.ym-ops-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
}

.ym-ops-box {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 12px;
  padding: 16px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-surface-2);
  min-inline-size: 0;
}

.ym-ops-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-block-end: 6px;
}

.ym-ops-title {
  color: var(--ym-ink);
  font-size: var(--ym-text-md, 15px);
  font-weight: 700;
}

.ym-ops-desc {
  margin-block-start: 5px;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-sm, 13px);
}

.ym-del-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-block-start: 8px;
}

.ym-del-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 7px 9px;
  border: 1px solid var(--ym-border);
  border-radius: 8px;
  background: var(--ym-surface);
}

.ym-del-copy {
  min-inline-size: 0;
}

.ym-del-name {
  overflow: hidden;
  font-size: var(--ym-text-base, 14px);
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-del-path {
  overflow: hidden;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-migration-panel {
  padding-block-start: 6px;
}

@media (max-width: 840px) {
  .ym-ops-grid {
    grid-template-columns: 1fr;
  }
}
</style>

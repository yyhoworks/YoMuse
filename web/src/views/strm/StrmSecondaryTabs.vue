<script setup lang="ts">
export interface CloudAccountLite {
  id: string
  name: string
}

export interface LinkedDeleteLite {
  id: string
  name: string
  dest_path: string
  status: string
}

defineProps<{
  section: 'maintenance' | 'linked-delete' | 'diagnostics'
  accounts: CloudAccountLite[]
  linkedDeleteQueue: LinkedDeleteLite[]
  maintenanceOutput: string
  migrateOutputDir: string
  migrateOldPrefix: string
  migrateNewPrefix: string
  diagAccount: string
  diagOutput: string
}>()

const emit = defineEmits<{
  'update:migrateOutputDir': [val: string]
  'update:migrateOldPrefix': [val: string]
  'update:migrateNewPrefix': [val: string]
  'update:diagAccount': [val: string]
  'runRepair': [dryRun: boolean]
  'runMigratePrefix': [dryRun: boolean]
  'undoLinkedDelete': [id: string]
  'runDiagnostics': []
}>()
</script>

<template>
  <div v-if="section === 'maintenance'" class="ym-tab-section">
    <VAlert v-if="maintenanceOutput" type="info" variant="tonal" density="compact" class="mb-3 ym-mono">
      {{ maintenanceOutput }}
    </VAlert>
    <VRow>
      <VCol cols="12" md="6">
        <div class="ym-panel-box">
          <div class="font-weight-bold mb-1">缺失 STRM 检测与修复</div>
          <div class="text-caption text-medium-emphasis mb-3">
            核对已登记网盘媒体与本地 STRM 文件，先预览差异再确认补齐，不覆盖冲突文件。
          </div>
          <div class="d-flex flex-wrap gap-2">
            <VBtn size="small" variant="tonal" @click="emit('runRepair', true)">预览缺失修复</VBtn>
            <VBtn size="small" color="primary" variant="flat" @click="emit('runRepair', false)">确认补齐缺失</VBtn>
          </div>
        </div>
      </VCol>
      <VCol cols="12" md="6">
        <div class="ym-panel-box">
          <div class="font-weight-bold mb-1">旧 STRM 播放入口迁移</div>
          <div class="text-caption text-medium-emphasis mb-3">
            更换服务地址时批量更新 STRM 前缀并同步索引库；继承原签名密钥无需重扫 Emby。
          </div>
          <VTextField
            :model-value="migrateOutputDir"
            label="本地 STRM 根目录"
            density="compact"
            variant="outlined"
            class="mb-2"
            @update:model-value="emit('update:migrateOutputDir', $event)"
          />
          <VTextField
            :model-value="migrateOldPrefix"
            label="旧播放前缀"
            density="compact"
            variant="outlined"
            class="mb-2"
            @update:model-value="emit('update:migrateOldPrefix', $event)"
          />
          <VTextField
            :model-value="migrateNewPrefix"
            label="新播放前缀"
            density="compact"
            variant="outlined"
            class="mb-3"
            @update:model-value="emit('update:migrateNewPrefix', $event)"
          />
          <div class="d-flex flex-wrap gap-2">
            <VBtn size="small" variant="tonal" @click="emit('runMigratePrefix', true)">试运行预览</VBtn>
            <VBtn size="small" color="primary" variant="flat" @click="emit('runMigratePrefix', false)">确认迁移入口</VBtn>
          </div>
        </div>
      </VCol>
    </VRow>
  </div>

  <div v-else-if="section === 'linked-delete'" class="ym-tab-section">
    <div v-if="linkedDeleteQueue.length > 0" class="ym-table-wrap">
      <VList density="comfortable">
        <VListItem
          v-for="item in linkedDeleteQueue"
          :key="item.id"
          :title="item.name"
          :subtitle="`${item.dest_path} · 状态：${item.status}`"
        >
          <template #append>
            <VBtn
              v-if="item.status === 'pending'"
              size="small"
              color="primary"
              variant="tonal"
              @click="emit('undoLinkedDelete', item.id)"
            >
              撤销删除
            </VBtn>
          </template>
        </VListItem>
      </VList>
    </div>
    <div v-else class="ym-empty-panel">
      当前无待执行的 Emby 联动删除项（默认延迟移入网盘回收站，绝不永久删除）。
    </div>
  </div>

  <div v-else class="ym-tab-section pt-2">
    <div class="d-flex align-center gap-3 flex-wrap mb-3">
      <VSelect
        :model-value="diagAccount"
        :items="accounts"
        item-title="name"
        item-value="id"
        label="选择诊断账号"
        variant="outlined"
        density="compact"
        hide-details
        class="ym-diag-select"
        @update:model-value="emit('update:diagAccount', $event)"
      />
      <VBtn color="primary" variant="flat" size="small" prepend-icon="mdi-stethoscope" @click="emit('runDiagnostics')">
        执行链路诊断
      </VBtn>
    </div>
    <pre class="ym-diag-output ym-mono">{{ diagOutput }}</pre>
  </div>
</template>

<style lang="scss" scoped>
.ym-tab-section {
  inline-size: 100%;
  min-inline-size: 0;
}

.ym-panel-box {
  padding: 16px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-surface-2);
}

.ym-table-wrap {
  overflow: hidden;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
}

.ym-empty-panel {
  padding: 24px 16px;
  border: 1px dashed var(--ym-border-strong);
  border-radius: 12px;
  color: var(--ym-ink-muted);
  font-size: 13px;
  text-align: center;
  white-space: normal;
}

.ym-diag-select {
  flex: 0 1 320px;
  min-inline-size: 220px;
  max-inline-size: 100%;
}

.ym-diag-output {
  margin: 0;
  padding: 14px;
  max-inline-size: 100%;
  overflow-x: auto;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-surface-2);
  color: var(--ym-ink-secondary);
  font-size: 12px;
  white-space: pre-wrap;
  word-break: break-word;
}
</style>

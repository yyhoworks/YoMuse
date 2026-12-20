<script setup lang="ts">
import type { AccountDiagResult, CloudAccount } from './strmTypes'

const props = defineProps<{
  accounts: CloudAccount[]
  testingAccountId: string
  accountLatencies: Record<string, number>
  diagResult: AccountDiagResult | null
  showRawDiag: boolean
}>()

const emit = defineEmits<{
  'test-account': [account: CloudAccount]
  'edit-account': [account: CloudAccount]
  'update:showRawDiag': [value: boolean]
}>()
</script>

<template>
  <div class="pa-4">
    <div v-if="props.accounts.length > 0" class="ym-account-grid">
      <div v-for="acc in props.accounts" :key="acc.id" class="ym-account-card">
        <div class="d-flex align-center justify-space-between gap-2">
          <div class="min-width-0">
            <div class="text-body-2 font-weight-bold text-truncate">{{ acc.name }}</div>
            <div class="ym-mono text-caption text-medium-emphasis">
              {{ acc.provider }} · {{ acc.allow_proxy ? '服务器中转' : '302 直连' }} · 根 {{ acc.root || '0' }}
            </div>
          </div>
          <VChip size="x-small" :color="acc.disabled ? 'warning' : 'success'" variant="tonal" class="tabular-nums">
            {{ acc.disabled ? '已停用' : props.accountLatencies[acc.id] ? `${props.accountLatencies[acc.id]} ms` : '就绪' }}
          </VChip>
        </div>
        <div class="d-flex gap-2 flex-wrap mt-3">
          <VBtn
            size="small"
            color="primary"
            variant="tonal"
            :loading="props.testingAccountId === acc.id"
            @click="emit('test-account', acc)"
          >
            测试 302
          </VBtn>
          <VBtn size="small" color="default" variant="outlined" @click="emit('edit-account', acc)">编辑</VBtn>
        </div>
      </div>
    </div>
    <div v-else class="ym-empty-state">
      暂未配置网盘账号，点击右上角「添加网盘」接入 115 / 移动云盘 / 夸克 / 阿里云盘。
    </div>

    <div v-if="props.diagResult" class="ym-diag-panel mt-4">
      <div class="d-flex align-center justify-space-between gap-2 mb-3">
        <span class="text-body-2 font-weight-bold">诊断结果 · {{ props.diagResult.accountName }}</span>
        <VBtn size="x-small" variant="text" @click="emit('update:showRawDiag', !props.showRawDiag)">
          {{ props.showRawDiag ? '收起报文' : '原始报文' }}
        </VBtn>
      </div>
      <div class="ym-diag-steps">
        <div class="ym-diag-step">
          <span>1. 凭据与通道连通</span>
          <VChip size="x-small" :color="props.diagResult.ok ? 'success' : 'error'" variant="tonal">
            {{ props.diagResult.ok ? '通过' : '失败' }}
          </VChip>
        </div>
        <div class="ym-diag-step">
          <span>2. 根目录列举</span>
          <VChip size="x-small" :color="props.diagResult.ok ? 'primary' : 'error'" variant="tonal" class="tabular-nums">
            {{ props.diagResult.ok ? `${props.diagResult.entries} 项` : '中断' }}
          </VChip>
        </div>
        <div class="ym-diag-step">
          <span>3. 响应耗时</span>
          <VChip size="x-small" color="primary" variant="tonal" class="tabular-nums">
            {{ props.diagResult.latencyMs }} ms
          </VChip>
        </div>
      </div>
      <VAlert v-if="props.diagResult.error" type="error" variant="tonal" density="compact" class="mt-3">
        {{ props.diagResult.error }}
      </VAlert>
      <pre v-if="props.showRawDiag" class="ym-diag-raw ym-mono mt-3">{{ props.diagResult.raw }}</pre>
    </div>
  </div>
</template>

<style lang="scss" scoped>
.ym-account-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.ym-account-card {
  padding: 14px 16px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-surface-2);
  min-inline-size: 0;
}

.ym-diag-panel {
  padding: 14px 16px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-surface-2);
}

.ym-diag-steps {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.ym-diag-step {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 13px;
  border: 1px solid var(--ym-border);
  border-radius: 9px;
  background: var(--ym-surface);
  font-size: var(--ym-text-sm, 13px);
}

.ym-diag-raw {
  margin: 0;
  padding: 12px 14px;
  overflow-x: auto;
  border: 1px solid var(--ym-border);
  border-radius: 9px;
  background: var(--ym-bg-subtle);
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  white-space: pre-wrap;
  word-break: break-word;
}

.ym-empty-state {
  padding: 36px 18px;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-base, 14px);
  text-align: center;
}

@media (max-width: 840px) {
  .ym-account-grid,
  .ym-diag-steps {
    grid-template-columns: 1fr;
  }
}
</style>

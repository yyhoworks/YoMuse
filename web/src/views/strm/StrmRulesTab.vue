<script setup lang="ts">
import type { CloudAccount, StrmRule } from './strmTypes'

const props = defineProps<{
  accounts: CloudAccount[]
  rules: StrmRule[]
  filteredRules: StrmRule[]
  ruleCounts: Record<string, number>
  selectedAccountFilter: string
  testingAccountId: string
  accountName: (accountId: string) => string
}>()

const emit = defineEmits<{
  'update:selectedAccountFilter': [value: string]
  'test-account': [account: CloudAccount]
  'edit-account': [account: CloudAccount]
  'add-account': []
  'open-ops': []
  'run-incremental': [rule?: StrmRule]
  'open-targeted': [rule: StrmRule]
  'request-full': [rule: StrmRule]
  'edit-rule': [rule: StrmRule]
  'delete-rule': [id: string]
  'toggle-rule': [rule: StrmRule, field: 'enabled' | 'sync_subtitles' | 'linked_delete']
}>()
</script>

<template>
  <div>
    <div class="ym-sub-bar">
      <div class="d-flex align-center gap-2 flex-wrap">
        <template v-if="props.accounts.length >= 2">
          <VBtn
            size="small"
            :variant="props.selectedAccountFilter === 'all' ? 'tonal' : 'text'"
            :color="props.selectedAccountFilter === 'all' ? 'primary' : 'default'"
            @click="emit('update:selectedAccountFilter', 'all')"
          >
            全部网盘
          </VBtn>
          <VBtn
            v-for="acc in props.accounts"
            :key="acc.id"
            size="small"
            :variant="props.selectedAccountFilter === acc.id ? 'tonal' : 'text'"
            :color="props.selectedAccountFilter === acc.id ? 'primary' : 'default'"
            @click="emit('update:selectedAccountFilter', acc.id)"
          >
            {{ acc.name }}
          </VBtn>
        </template>
        <template v-else-if="props.accounts.length === 1">
          <span class="ym-single-cloud-chip">
            <span :class="props.accounts[0].disabled ? 'ym-dot-warn' : 'ym-dot-ok'" />
            <strong>{{ props.accounts[0].name }}</strong>
            <span class="ym-mono text-medium-emphasis">
              {{ props.accounts[0].provider }} · {{ props.accounts[0].disabled ? '已停用' : props.accounts[0].allow_proxy ? '中转' : '302' }}
            </span>
          </span>
          <VBtn
            size="small"
            variant="text"
            color="primary"
            :loading="props.testingAccountId === props.accounts[0].id"
            @click="emit('test-account', props.accounts[0])"
          >
            测活
          </VBtn>
          <VBtn size="small" variant="text" @click="emit('edit-account', props.accounts[0])">编辑</VBtn>
        </template>
      </div>

      <div class="d-flex align-center gap-2">
        <VBtn
          v-if="props.rules.length > 0"
          size="small"
          color="primary"
          variant="tonal"
          prepend-icon="mdi-update"
          @click="emit('run-incremental')"
        >
          全部增量
        </VBtn>
      </div>
    </div>

    <div v-if="props.filteredRules.length > 0" class="ym-table-scroll">
      <table class="ym-clean-table">
        <thead>
          <tr>
            <th class="col-rule">规则 / 网盘</th>
            <th class="col-path">云端目录 → 本地输出</th>
            <th class="col-policy">策略</th>
            <th class="col-enable">启用</th>
            <th class="col-actions">操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="rule in props.filteredRules" :key="rule.id" :class="{ 'is-disabled': !rule.enabled }">
            <td>
              <div class="ym-rule-name">{{ rule.name }}</div>
              <div class="ym-rule-meta">
                <span class="ym-cloud-pill">{{ props.accountName(rule.account_id) }}</span>
                <span v-if="props.ruleCounts[rule.id]" class="ym-mono tabular-nums text-medium-emphasis">
                  {{ props.ruleCounts[rule.id].toLocaleString() }}
                </span>
              </div>
            </td>
            <td class="ym-mono">
              <div class="ym-path-line" :title="`${rule.remote_path} (${rule.remote_dir})`">
                {{ rule.remote_path }}
              </div>
              <div class="ym-path-line ym-path-line--dest" :title="rule.output_dir">
                → {{ rule.output_dir }}
              </div>
            </td>
            <td>
              <div class="d-flex gap-1 flex-wrap">
                <button
                  type="button"
                  class="ym-policy-chip"
                  :class="{ 'is-on': rule.sync_subtitles }"
                  @click="emit('toggle-rule', rule, 'sync_subtitles')"
                >
                  字幕
                </button>
                <button
                  type="button"
                  class="ym-policy-chip"
                  :class="{ 'is-on': rule.linked_delete }"
                  @click="emit('toggle-rule', rule, 'linked_delete')"
                >
                  联动删
                </button>
              </div>
            </td>
            <td>
              <button
                type="button"
                role="switch"
                :aria-checked="rule.enabled"
                :aria-label="`切换规则 ${rule.name} 启用状态`"
                class="ym-switch"
                :class="{ 'is-on': rule.enabled }"
                @click="emit('toggle-rule', rule, 'enabled')"
              />
            </td>
            <td class="col-actions">
              <div class="d-inline-flex gap-2 align-center">
                <VBtn size="small" color="primary" variant="flat" @click="emit('open-targeted', rule)">定向目录</VBtn>
                <VBtn size="small" color="success" variant="tonal" @click="emit('run-incremental', rule)">增量</VBtn>
                <VMenu location="bottom end">
                  <template #activator="{ props: menuProps }">
                    <VBtn
                      v-bind="menuProps"
                      icon="mdi-dots-horizontal"
                      size="small"
                      color="default"
                      variant="outlined"
                      class="ym-row-more-btn"
                      :aria-label="`更多规则操作：${rule.name}`"
                    />
                  </template>
                  <VList density="compact" class="ym-row-more-menu">
                    <VListItem
                      prepend-icon="mdi-pencil-outline"
                      title="编辑规则"
                      @click="emit('edit-rule', rule)"
                    />
                    <VListItem
                      prepend-icon="mdi-database-sync-outline"
                      class="ym-more-item--warn"
                      @click="emit('request-full', rule)"
                    >
                      <VListItemTitle>全量扫描</VListItemTitle>
                      <template #append>
                        <span class="ym-more-tag">高耗时</span>
                      </template>
                    </VListItem>
                    <VDivider class="my-1" />
                    <VListItem
                      prepend-icon="mdi-delete-outline"
                      class="ym-more-item--danger"
                      title="删除规则"
                      @click="emit('delete-rule', rule.id)"
                    />
                  </VList>
                </VMenu>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <div v-else-if="props.accounts.length === 0" class="ym-empty-state">
      <div class="mb-3">尚未接入网盘账号。请先添加 115 / 移动云盘 / 夸克 / 阿里云盘账号，再创建目录映射规则。</div>
      <div class="d-inline-flex gap-2 flex-wrap justify-center">
        <VBtn size="small" color="primary" variant="flat" prepend-icon="mdi-cloud-plus-outline" @click="emit('add-account')">
          先添加网盘
        </VBtn>
        <VBtn size="small" variant="tonal" @click="emit('open-ops')">从 YoLink / MP3 导入</VBtn>
      </div>
    </div>
    <div v-else class="ym-empty-state">
      暂无 STRM 目录规则，点击右上角「新增规则」添加网盘目录映射。
    </div>
  </div>
</template>

<style lang="scss" scoped>
.ym-sub-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding: 10px 18px;
  border-block-end: 1px solid var(--ym-border);
  background: var(--ym-surface-2);
}

.ym-single-cloud-chip {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: var(--ym-text-sm, 13px);
}

.ym-dot-ok {
  inline-size: 7px;
  block-size: 7px;
  border-radius: 999px;
  background: var(--ym-success);
}

.ym-dot-warn {
  inline-size: 7px;
  block-size: 7px;
  border-radius: 999px;
  background: var(--ym-warning);
}

.ym-table-scroll {
  inline-size: 100%;
  overflow-x: auto;
}

.ym-clean-table {
  inline-size: 100%;
  min-inline-size: 640px;
  border-collapse: collapse;
  table-layout: fixed;

  th {
    padding: 0.75rem 1rem;
    border-block-end: 1px solid var(--ym-border);
    background: var(--ym-bg-subtle);
    color: var(--ym-ink-muted);
    font-size: var(--ym-text-sm, 0.8125rem);
    font-weight: 600;
    text-align: start;
  }

  td {
    padding: 0.9375rem 1rem;
    border-block-end: 1px solid var(--ym-border);
    vertical-align: middle;
  }

  tbody tr:last-child td {
    border-block-end: none;
  }

  tbody tr:hover {
    background: var(--ym-surface-hover);
  }

  tbody tr.is-disabled td,
  tbody tr.is-disabled .ym-rule-name {
    color: var(--ym-ink-muted);
  }

  .col-rule { inline-size: 20%; }
  .col-path { inline-size: 36%; }
  .col-policy { inline-size: 14%; }
  .col-enable { inline-size: 8%; }
  .col-actions { inline-size: 22%; text-align: end; }
}

.ym-row-more-btn {
  border-color: var(--ym-border-strong);
}

.ym-row-more-menu {
  min-inline-size: 156px;
  border: 1px solid var(--ym-border-strong);
  border-radius: 12px;
  background: var(--ym-surface);
}

.ym-more-item--warn {
  color: var(--ym-warning);
}

.ym-more-item--danger {
  color: var(--ym-danger);
}

.ym-more-tag {
  color: var(--ym-warning);
  font-size: 11px;
  font-weight: 600;
  opacity: 0.9;
}

.ym-rule-name {
  overflow: hidden;
  color: var(--ym-ink);
  font-size: var(--ym-text-md, 15px);
  font-weight: 700;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-rule-meta {
  display: flex;
  align-items: center;
  gap: 7px;
  margin-block-start: 5px;
  font-size: var(--ym-text-xs, 12px);
}

.ym-cloud-pill {
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--ym-primary-soft);
  color: var(--ym-primary);
  font-weight: 600;
}

.ym-path-line {
  overflow: hidden;
  color: var(--ym-ink-secondary);
  font-size: var(--ym-text-sm, 13px);
  text-overflow: ellipsis;
  white-space: nowrap;

  &--dest {
    margin-block-start: 3px;
    color: var(--ym-ink-muted);
  }
}

.ym-policy-chip {
  padding: 3px 10px;
  border: 1px solid var(--ym-border);
  border-radius: 999px;
  background: var(--ym-surface-2);
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 600;
  cursor: pointer;
  transition: all 130ms ease;

  &.is-on {
    border-color: color-mix(in srgb, var(--ym-success) 35%, transparent);
    background: color-mix(in srgb, var(--ym-success) 14%, transparent);
    color: var(--ym-success);
  }
}

.ym-switch {
  position: relative;
  display: inline-flex;
  align-items: center;
  inline-size: 2.375rem;
  block-size: 1.3125rem;
  padding: 0;
  border: 1px solid var(--ym-border-strong);
  border-radius: 999px;
  background: var(--ym-surface-2);
  cursor: pointer;
  transition: background 160ms ease, border-color 160ms ease;

  &::after {
    content: '';
    inline-size: 0.9375rem;
    block-size: 0.9375rem;
    border-radius: 999px;
    background: var(--ym-ink-muted);
    transform: translateX(0.125rem);
    transition: transform 160ms cubic-bezier(0.22, 1, 0.36, 1), background 160ms ease;
  }

  &.is-on {
    border-color: var(--ym-primary);
    background: var(--ym-primary);

    &::after {
      background: var(--ym-primary-ink);
      transform: translateX(1.1875rem);
    }
  }
}

.ym-empty-state {
  padding: 36px 18px;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-base, 14px);
  text-align: center;
}
</style>

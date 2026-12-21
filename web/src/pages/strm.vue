<script setup lang="ts">
import { useRouter } from 'vue-router'
import SwissPulseLoader from '@/components/brand/SwissPulseLoader.vue'
import { useGlobalSettingsStore } from '@/stores'
import { isStrmEnabled } from '@/utils/strmFeature'
import StrmAccountsTab from '@/views/strm/StrmAccountsTab.vue'
import StrmConfirmDialogs from '@/views/strm/StrmConfirmDialogs.vue'
import StrmDirPickerDialog from '@/views/strm/StrmDirPickerDialog.vue'
import StrmDrawer from '@/views/strm/StrmDrawer.vue'
import StrmKpiStrip from '@/views/strm/StrmKpiStrip.vue'
import StrmLogsTab from '@/views/strm/StrmLogsTab.vue'
import StrmOpsTab from '@/views/strm/StrmOpsTab.vue'
import StrmRulesTab from '@/views/strm/StrmRulesTab.vue'
import { useStrmWorkbench } from '@/views/strm/useStrmWorkbench'

const router = useRouter()
const globalSettingsStore = useGlobalSettingsStore()
const strmEnabled = computed(() => isStrmEnabled(globalSettingsStore.getData))
const drawerRef = ref<InstanceType<typeof StrmDrawer> | null>(null)

const {
  activeTab,
  selectedAccountFilter,
  loading,
  feedbackText,
  feedbackType,
  rules,
  ruleCounts,
  accounts,
  jobs,
  strmLogs,
  activities,
  activityTotal,
  activityHasMore,
  activityCounts,
  activeLogView,
  lastLogQuery,
  logsLoading,
  runningJobId,
  linkedDeleteQueue,
  totalStrmCount,
  cacheHits,
  cacheMisses,
  jobStatus,
  maintenanceOutput,
  migrateOutputDir,
  migrateOldPrefix,
  migrateNewPrefix,
  drawerOpen,
  drawerKind,
  drawerError,
  drawerSaving,
  drawerDeleting,
  drawerBusy,
  editingRule,
  editingAccount,
  deleteConfirmOpen,
  pendingDelete,
  pickerOpen,
  pickerMode,
  pickerRuleId,
  pickerAccountId,
  fullConfirmOpen,
  pendingFullRule,
  testingAccountId,
  diagResult,
  showRawDiag,
  accountLatencies,
  filteredRules,
  pendingDeleteCount,
  failedJobCount,
  accountName,
  stopPolling,
  fetchOverview,
  fetchLogs,
  clearRuntimeLogs,
  retryRuleById,
  openAddRule,
  openEditRule,
  openAddAccount,
  openEditAccount,
  openTargetedDir,
  openBrowseForRule,
  handlePickedDir,
  handleTargetedGenerate,
  runGeneration,
  requestFullScan,
  confirmFullScan,
  quickToggleRule,
  saveRule,
  requestDeleteRule,
  saveAccount,
  requestDeleteAccount,
  confirmDeleteTarget,
  testAccount,
  cancelJob,
  retryFailed,
  runRepair,
  runMigratePrefix,
  undoLinkedDelete,
} = useStrmWorkbench(payload => {
  drawerRef.value?.applyPickedDirectory(payload.folderId, payload.remotePath, payload.accountId)
})

onMounted(() => {
  if (strmEnabled.value) {
    void fetchOverview()
  }
})

watch(strmEnabled, enabled => {
  if (enabled) {
    void fetchOverview()
  } else {
    stopPolling()
  }
})

onBeforeUnmount(stopPolling)
</script>

<template>
  <div class="ym-strm-page">
    <VCard v-if="!strmEnabled" class="ym-strm-disabled">
      <VIcon icon="mdi-cloud-off-outline" size="38" color="primary" />
      <h2 class="ym-strm-disabled-title">网盘与 STRM 302 模块已关闭</h2>
      <p class="ym-strm-disabled-desc">
        当前运行在纯本地媒体模式：侧边栏入口、仪表盘网盘卡片与云端 STRM / 回收站任务已暂停，本地 PT 下载与整理不受影响。
      </p>
      <div class="ym-strm-disabled-actions">
        <VBtn color="primary" variant="tonal" prepend-icon="mdi-cog-outline" @click="router.push('/setting?tab=system')">
          前往系统设定开启
        </VBtn>
        <VBtn color="default" variant="outlined" @click="router.push('/dashboard')">
          返回仪表盘
        </VBtn>
      </div>
    </VCard>

    <template v-else>
      <VAlert
      v-if="feedbackText"
      :type="feedbackType"
      variant="tonal"
      density="compact"
      closable
      @click:close="feedbackText = ''"
    >
      {{ feedbackText }}
    </VAlert>

    <StrmKpiStrip
      :total-strm-count="totalStrmCount"
      :cache-hits="cacheHits"
      :cache-misses="cacheMisses"
      :ready-channels="accounts.filter(a => !a.disabled).length"
      :total-channels="accounts.length"
      :pending-deletes="pendingDeleteCount"
      @open-accounts="activeTab = 'accounts'"
      @open-ops="activeTab = 'ops'"
    />

    <VCard class="ym-strm-card">
      <div class="ym-strm-toolbar">
        <div class="ym-seg-tabs" role="tablist" aria-label="STRM 管理视图切换">
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'rules'"
            class="ym-seg-tab tabular-nums"
            :class="{ 'is-active': activeTab === 'rules' }"
            @click="activeTab = 'rules'"
          >
            规则与同步 ({{ rules.length }})
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'accounts'"
            class="ym-seg-tab tabular-nums"
            :class="{ 'is-active': activeTab === 'accounts' }"
            @click="activeTab = 'accounts'"
          >
            网盘与 302 ({{ accounts.length }})
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'logs'"
            class="ym-seg-tab tabular-nums"
            :class="{ 'is-active': activeTab === 'logs' }"
            @click="activeTab = 'logs'"
          >
            <span v-if="jobStatus.active" class="ym-dot-ok" />
            运行日志 ({{ activityCounts.generation || jobs.length }})
            <span v-if="failedJobCount > 0" class="ym-tab-badge tabular-nums">{{ failedJobCount }}</span>
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'ops'"
            class="ym-seg-tab"
            :class="{ 'is-active': activeTab === 'ops' }"
            @click="activeTab = 'ops'"
          >
            维护与回收站
            <span v-if="pendingDeleteCount > 0" class="ym-tab-badge tabular-nums">{{ pendingDeleteCount }}</span>
          </button>
        </div>

        <div class="d-flex align-center gap-2 flex-wrap">
          <VBtn size="small" color="default" variant="tonal" prepend-icon="mdi-cloud-plus-outline" @click="openAddAccount">
            添加网盘
          </VBtn>
          <VBtn size="small" color="primary" variant="flat" prepend-icon="mdi-plus" @click="openAddRule">
            新增规则
          </VBtn>
          <VBtn icon="mdi-refresh" size="small" color="default" variant="text" :loading="loading" aria-label="刷新" @click="fetchOverview()" />
        </div>
      </div>

      <div v-if="jobStatus.active || jobStatus.failed > 0" class="ym-engine-strip">
        <div class="d-flex align-center justify-space-between gap-3 flex-wrap mb-2">
          <div class="d-flex align-center gap-2">
            <SwissPulseLoader v-if="jobStatus.active" :size="18" inline />
            <span class="text-body-2 font-weight-bold">{{ jobStatus.mode }} · {{ jobStatus.target }}</span>
            <span class="ym-mono text-caption text-medium-emphasis tabular-nums">
              生成 {{ jobStatus.created }} · 跳过 {{ jobStatus.skipped }} · 失败 {{ jobStatus.failed }}
            </span>
          </div>
          <div class="d-flex gap-2">
            <VBtn size="small" variant="tonal" color="primary" @click="activeTab = 'logs'">查看日志</VBtn>
            <VBtn v-if="jobStatus.active" size="small" color="error" variant="tonal" @click="cancelJob">取消</VBtn>
            <VBtn v-if="jobStatus.failed > 0" size="small" color="warning" variant="tonal" @click="retryFailed">重试失败项</VBtn>
          </div>
        </div>
        <VProgressLinear :model-value="jobStatus.active ? (jobStatus.progress || 0) : 100" :indeterminate="jobStatus.active && !jobStatus.progress" color="primary" height="4" rounded />
      </div>

      <StrmRulesTab
        v-if="activeTab === 'rules'"
        v-model:selected-account-filter="selectedAccountFilter"
        :accounts="accounts"
        :rules="rules"
        :filtered-rules="filteredRules"
        :rule-counts="ruleCounts"
        :testing-account-id="testingAccountId"
        :account-name="accountName"
        @test-account="testAccount"
        @edit-account="openEditAccount"
        @add-account="openAddAccount"
        @open-ops="activeTab = 'ops'"
        @run-incremental="rule => runGeneration('incremental', rule)"
        @open-targeted="openTargetedDir"
        @request-full="requestFullScan"
        @edit-rule="openEditRule"
        @delete-rule="requestDeleteRule"
        @toggle-rule="quickToggleRule"
      />

      <StrmAccountsTab
        v-else-if="activeTab === 'accounts'"
        v-model:show-raw-diag="showRawDiag"
        :accounts="accounts"
        :testing-account-id="testingAccountId"
        :account-latencies="accountLatencies"
        :diag-result="diagResult"
        @test-account="testAccount"
        @edit-account="openEditAccount"
      />

      <div v-else-if="activeTab === 'logs'" class="pa-4">
        <StrmLogsTab
          :logs="strmLogs"
          :activities="activities"
          :activity-total="activityTotal"
          :has-more="activityHasMore"
          :activity-counts="activityCounts"
          :jobs="jobs"
          :rules="rules"
          :accounts="accounts"
          :initial-view="activeLogView"
          :initial-query="lastLogQuery"
          :running-job-id="runningJobId"
          :loading="logsLoading"
          @view-change="v => (activeLogView = v)"
          @query="q => fetchLogs(false, q)"
          @clear-logs="clearRuntimeLogs"
          @retry-rule="retryRuleById"
        />
      </div>

      <div v-else class="pa-4">
        <StrmOpsTab
          v-model:migrate-output-dir="migrateOutputDir"
          v-model:migrate-old-prefix="migrateOldPrefix"
          v-model:migrate-new-prefix="migrateNewPrefix"
          :linked-delete-queue="linkedDeleteQueue"
          :maintenance-output="maintenanceOutput"
          @run-repair="runRepair"
          @run-migrate-prefix="runMigratePrefix"
          @undo-linked-delete="undoLinkedDelete"
          @migrated="fetchOverview()"
        />
      </div>
    </VCard>

    <StrmDrawer
      ref="drawerRef"
      v-model="drawerOpen"
      :kind="drawerKind"
      :accounts="accounts"
      :initial-rule="editingRule"
      :initial-account="editingAccount"
      :error-text="drawerError"
      :saving="drawerSaving"
      :busy="drawerBusy"
      @save-rule="saveRule"
      @delete-rule="requestDeleteRule"
      @save-account="saveAccount"
      @delete-account="requestDeleteAccount"
      @browse-remote="openBrowseForRule"
    />

    <StrmDirPickerDialog
      v-model="pickerOpen"
      :mode="pickerMode"
      :rules="rules"
      :accounts="accounts"
      :initial-rule-id="pickerRuleId"
      :initial-account-id="pickerAccountId"
      @submit-generate="handleTargetedGenerate"
      @picked-dir="handlePickedDir"
    />

    <StrmConfirmDialogs
      v-model:delete-confirm-open="deleteConfirmOpen"
      v-model:full-confirm-open="fullConfirmOpen"
      :pending-delete="pendingDelete"
      :drawer-deleting="drawerDeleting"
      :drawer-busy="drawerBusy"
      :pending-full-rule="pendingFullRule"
      @confirm-delete="confirmDeleteTarget"
      @switch-targeted="openTargetedDir"
      @confirm-full="confirmFullScan"
    />
    </template>
  </div>
</template>

<style lang="scss" scoped>
.ym-strm-page {
  display: flex;
  flex-direction: column;
  gap: 1.25rem;
  inline-size: 100%;
  max-inline-size: none;
  margin-inline: auto;
  min-inline-size: 0;
}

.ym-strm-card {
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card, 14px);
  background: var(--ym-surface);
  overflow: hidden;
  min-inline-size: 0;
}

.ym-strm-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  padding: 14px 18px;
  border-block-end: 1px solid var(--ym-border);
}

.ym-seg-tabs {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-surface-2);
}

.ym-seg-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 7px 14px;
  border: none;
  border-radius: 7px;
  background: transparent;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-base, 14px);
  font-weight: 600;
  cursor: pointer;
  transition: all 140ms ease;

  &:hover {
    color: var(--ym-ink);
  }

  &.is-active {
    background: var(--ym-surface);
    color: var(--ym-ink);
    box-shadow: var(--ym-shadow-sm);
  }
}

.ym-tab-badge {
  padding: 1px 7px;
  border-radius: 999px;
  background: color-mix(in srgb, var(--ym-warning) 16%, transparent);
  color: var(--ym-warning);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 700;
}

.ym-engine-strip {
  padding: 12px 18px;
  border-block-end: 1px solid var(--ym-border);
  background: var(--ym-primary-soft);
}

.ym-dot-ok {
  inline-size: 7px;
  block-size: 7px;
  border-radius: 999px;
  background: var(--ym-success);
}

.ym-strm-disabled {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 52px 24px;
  border: 1px dashed var(--ym-border-strong);
  border-radius: var(--ym-radius-card, 14px);
  background: var(--ym-surface);
  text-align: center;
}

.ym-strm-disabled-title {
  margin: 0;
  color: var(--ym-ink);
  font-size: 1.0625rem;
  font-weight: 700;
}

.ym-strm-disabled-desc {
  max-inline-size: 540px;
  margin: 0 0 8px;
  color: var(--ym-ink-muted);
  font-size: 0.875rem;
  line-height: 1.6;
}

.ym-strm-disabled-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 10px;
}
</style>

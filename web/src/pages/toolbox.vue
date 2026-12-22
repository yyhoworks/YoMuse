<script setup lang="ts">
import LinkedDeleteDialog from '@/views/toolbox/LinkedDeleteDialog.vue'
import RemoteIdentifiersDialog from '@/views/toolbox/RemoteIdentifiersDialog.vue'
import ScriptInstallDialog from '@/views/toolbox/ScriptInstallDialog.vue'
import ScriptViewDialog from '@/views/toolbox/ScriptViewDialog.vue'
import SiteSignInDialog from '@/views/toolbox/SiteSignInDialog.vue'
import SubscribeGuardDialog from '@/views/toolbox/SubscribeGuardDialog.vue'
import ToolboxBuiltinCards from '@/views/toolbox/ToolboxBuiltinCards.vue'
import ToolboxButlerDialog from '@/views/toolbox/ToolboxButlerDialog.vue'
import ToolboxDialogs from '@/views/toolbox/ToolboxDialogs.vue'
import ToolboxManagerDialog from '@/views/toolbox/ToolboxManagerDialog.vue'
import ToolboxResultDialog from '@/views/toolbox/ToolboxResultDialog.vue'
import ToolboxSchemaDialog from '@/views/toolbox/ToolboxSchemaDialog.vue'
import ToolboxScriptCards from '@/views/toolbox/ToolboxScriptCards.vue'
import ToolboxScriptEditorDialog from '@/views/toolbox/ToolboxScriptEditorDialog.vue'
import type { ToolboxRegistryItem } from '@/views/toolbox/toolboxTypes'
import { scriptResultKey, useToolboxScripts } from '@/views/toolbox/useToolboxScripts'
import { useToolboxState } from '@/views/toolbox/useToolboxState'
import { useToolboxTampermonkey } from '@/views/toolbox/useToolboxTampermonkey'

const originFilter = ref<'all' | 'builtin' | 'script'>('all')
const guardDialogOpen = ref(false)
const signInInitialTab = ref<'history' | 'policy'>('history')
const {
  loading,
  busy,
  runningToolId,
  savingToolId,
  activeDialog,
  managerDialogOpen,
  activeResultToolId,
  activeResultRecord,
  activePreset,
  registryTools,
  scriptTools,
  visibleScriptTools,
  visibleToolCount,
  disabledToolCount,
  strmEnabled,
  isToolEnabled,
  isToolVisible,
  applyRegistrySnapshot,
  formatScriptState,
  handleUpdateToolPref,
  handleApplyPreset,
  cleanPolicy,
  cleanReport,
  butlerStatus,
  butlerBusyAction,
  guardStatus,
  guardBusyAction,
  guardDryReport,
  subscribeGuardConfig,
  linkedWorkbench,
  signInStatus,
  remoteIdentData,
  downloaderClients,
  trackerReport,
  upgradeBusyAction,
  resultMap,
  webhookUrl,
  formatJobState,
  loadAll,
  loadButlerStatus,
  loadGuardStatus,
  loadLinkedWorkbench,
  saveLinkedWorkbenchConfig,
  undoLinkedDeleteItem,
  deleteLinkedDeleteRecord,
  loadSignInStatus,
  saveSignInConfig,
  runSignInBatch,
  clearSignInTodayCache,
  loadRemoteIdentifiers,
  saveRemoteIdentifiersConfig,
  syncRemoteIdentifiersNow,
  loadDownloaderClients,
  runTrackerReplaceDetailed,
  handleSaveCleanPolicy,
  handleRunClean,
  handleButlerRefreshSiteCache,
  handleSaveSubscribeGuard,
  handleDryRunGuard,
  handleRunGuardNow,
  handleGuardItemAction,
  toggleSignInIgnore,
  handleResultRerun,
  copyWebhookUrl,
} = useToolboxState()

const {
  templates,
  hiddenBuiltinTemplateCount,
  templateBusy,
  templateSaveSeq,
  scriptEditorOpen,
  scriptEditorMode,
  scriptEditorInitialTab,
  scriptEditorId,
  scriptEditorCode,
  scriptEditorLoadError,
  scriptWebhookToken,
  scriptSaving,
  scriptTesting,
  scriptSimulating,
  scriptRotatingWebhook,
  scriptDeleting,
  scriptSimOutput,
  scriptSimError,
  schemaDialogOpen,
  schemaTool,
  schemaConfig,
  schemaSecretKeys,
  schemaSaving,
  openCreateScriptDialog,
  openEditScriptDialog,
  openScriptConfigDialog,
  handleSaveScript,
  handleDeleteScript,
  handleTestScript,
  handleSimulateScript,
  handleRotateWebhookToken,
  copyScriptWebhookUrl,
  handleSaveScriptConfig,
  handleRunScript,
  handleSaveCustomTemplate,
  handleDeleteTemplate,
  handleRestoreBuiltinTemplates,
  copyAIPromptGuide,
} = useToolboxScripts({
  resultMap,
  activeResultToolId,
  runningToolId,
  applyRegistrySnapshot,
  reloadAll: loadAll,
})

const {
  installDialogOpen,
  installInitialTab,
  installBusy,
  installPreview,
  sourceUrls,
  sourceFeeds,
  sourceItems,
  updateItems,
  viewDialogOpen,
  viewTool,
  viewPayload,
  viewLoading,
  viewActionBusy,
  openInstallDialog,
  fetchScriptPreview,
  confirmInstallScript,
  loadScriptSources,
  saveScriptSources,
  checkAllUpdates,
  openScriptView,
  refreshScriptView,
  runScriptViewAction,
} = useToolboxTampermonkey({ reloadAll: loadAll })

const showBuiltinCards = computed(() => originFilter.value !== 'script')
const showScriptCards = computed(() => originFilter.value !== 'builtin')
const filteredVisibleCount = computed(() => {
  const builtinVisible = registryTools.value.filter(t => t.origin === 'builtin' && t.visible).length
  const scriptVisible = visibleScriptTools.value.length
  if (originFilter.value === 'builtin') return builtinVisible
  if (originFilter.value === 'script') return scriptVisible
  return builtinVisible + scriptVisible
})

function hasScriptResult(tool: ToolboxRegistryItem): boolean {
  const key = scriptResultKey(tool.id)
  return Boolean(tool.last_result || tool.last_err || Object.prototype.hasOwnProperty.call(resultMap, key))
}

function handleAnyResultRerun(toolId: string) {
  if (toolId.startsWith('script:')) {
    const id = toolId.slice('script:'.length)
    const script = scriptTools.value.find(t => t.id === id)
    if (script) {
      void handleRunScript(script)
    }
    return
  }
  handleResultRerun(toolId)
}

function openScriptResult(tool: ToolboxRegistryItem) {
  const key = scriptResultKey(tool.id)
  const localRec = Object.prototype.hasOwnProperty.call(resultMap, key) ? resultMap[key] : null
  if (tool.last_result && (!localRec || localRec.time !== tool.last_result.time || localRec.level !== tool.last_result.level)) {
    resultMap[key] = {
      toolId: key,
      title: `${tool.name} · ${tool.last_result.level === 'error' ? '执行失败' : '执行回执'}`,
      summary: tool.last_result.summary,
      shortSummary: tool.last_result.short_summary || tool.last_result.summary,
      time: tool.last_result.time,
      level: tool.last_result.level,
      rerunLabel: tool.last_result.level === 'error' ? '重试' : '再次执行',
      hintText: tool.last_result.duration_ms ? `沙箱耗时 ${tool.last_result.duration_ms}ms` : undefined,
      items: tool.last_result.items ?? [],
    }
  } else if (!localRec && tool.last_err) {
    resultMap[key] = {
      toolId: key,
      title: `${tool.name} · 执行失败`,
      summary: tool.last_err,
      shortSummary: '执行失败',
      time: (tool.last_run || '').slice(11, 19) || '',
      level: 'error',
      rerunLabel: '重试',
      items: [],
    }
  }
  activeResultToolId.value = key
}

function openButlerDialog() {
  cleanReport.value = null
  activeDialog.value = 'qb_clean'
  void loadButlerStatus()
}

function openGuardDialog() {
  guardDryReport.value = null
  guardDialogOpen.value = true
  void loadGuardStatus()
}

function openUpgradeDialog(kind: 'tracker_replace' | 'linked_delete' | 'site_signin' | 'remote_identifiers' | 'qb_clean') {
  activeDialog.value = kind
  if (kind === 'linked_delete') void loadLinkedWorkbench()
  else if (kind === 'site_signin') void loadSignInStatus()
  else if (kind === 'remote_identifiers') void loadRemoteIdentifiers()
  else if (kind === 'tracker_replace') void loadDownloaderClients()
}

function openSignInDialog(tab: 'history' | 'policy') {
  signInInitialTab.value = tab
  activeDialog.value = 'site_signin'
  void loadSignInStatus()
}

onMounted(() => {
  void loadAll()
})
</script>

<template>
  <div class="ym-toolbox-page">
    <div class="ym-toolbox-strip">
      <div class="ym-toolbox-summary">
        <span class="ym-toolbox-pill tabular-nums">
          显示 {{ visibleToolCount }} / {{ registryTools.length }} 项工具
        </span>
        <span v-if="disabledToolCount > 0" class="ym-toolbox-pill ym-toolbox-pill--muted tabular-nums">
          已停用 {{ disabledToolCount }} 项
        </span>
        <div v-if="scriptTools.length > 0" class="ym-toolbox-filter" role="tablist" aria-label="工具来源筛选">
          <button
            type="button"
            class="ym-toolbox-filter-btn"
            :class="{ 'is-active': originFilter === 'all' }"
            @click="originFilter = 'all'"
          >
            全部 ({{ registryTools.length }})
          </button>
          <button
            type="button"
            class="ym-toolbox-filter-btn"
            :class="{ 'is-active': originFilter === 'builtin' }"
            @click="originFilter = 'builtin'"
          >
            内置 ({{ registryTools.length - scriptTools.length }})
          </button>
          <button
            type="button"
            class="ym-toolbox-filter-btn"
            :class="{ 'is-active': originFilter === 'script' }"
            @click="originFilter = 'script'"
          >
            脚本扩展 ({{ scriptTools.length }})
          </button>
        </div>
        <span v-else class="ym-toolbox-note">内置 Go 引擎 + 单文件 .js 沙箱扩展（/data/tools）</span>
      </div>
      <div class="ym-toolbox-bar-actions">
        <VBtn
          size="small"
          color="primary"
          variant="flat"
          prepend-icon="mdi-plus"
          @click="openCreateScriptDialog"
        >
          新增脚本工具
        </VBtn>
        <VBtn
          size="small"
          color="primary"
          variant="outlined"
          prepend-icon="mdi-cloud-download-outline"
          @click="openInstallDialog('url')"
        >
          URL 安装 / 更新
        </VBtn>
        <VBtn
          size="small"
          color="primary"
          variant="tonal"
          prepend-icon="mdi-tune-variant"
          @click="managerDialogOpen = true"
        >
          管理工具箱
        </VBtn>
        <VBtn size="small" color="default" variant="outlined" prepend-icon="mdi-refresh" :loading="loading" @click="loadAll">
          刷新状态
        </VBtn>
      </div>
    </div>

    <VCard v-if="filteredVisibleCount === 0" class="ym-toolbox-empty">
      <VIcon icon="mdi-toolbox-outline" size="34" color="primary" />
      <div class="ym-toolbox-empty-title">
        {{ visibleToolCount === 0 ? '当前已隐藏全部工具卡片' : '当前筛选分类暂无可见工具' }}
      </div>
      <p class="ym-toolbox-empty-desc">
        你可以在「管理工具箱」中重新勾选要显示的卡片，或点击「新增脚本工具」添加自定义 .js 沙箱工具。
      </p>
      <div class="ym-toolbox-bar-actions">
        <VBtn color="primary" variant="flat" prepend-icon="mdi-plus" @click="openCreateScriptDialog">
          新增脚本工具
        </VBtn>
        <VBtn color="primary" variant="tonal" prepend-icon="mdi-tune-variant" @click="managerDialogOpen = true">
          打开管理工具箱
        </VBtn>
      </div>
    </VCard>

    <div v-else class="ym-toolbox-grid">
      <ToolboxBuiltinCards
        v-if="showBuiltinCards"
        :busy="busy"
        :running-tool-id="runningToolId"
        :saving-tool-id="savingToolId"
        :strm-enabled="strmEnabled"
        :clean-policy="cleanPolicy"
        :butler-status="butlerStatus"
        :guard-status="guardStatus"
        :subscribe-guard-config="subscribeGuardConfig"
        :linked-workbench="linkedWorkbench"
        :sign-in-status="signInStatus"
        :remote-ident-data="remoteIdentData"
        :downloader-clients="downloaderClients"
        :result-map="resultMap"
        :is-tool-enabled="isToolEnabled"
        :is-tool-visible="isToolVisible"
        :format-job-state="formatJobState"
        @open-butler="openButlerDialog"
        @open-guard="openGuardDialog"
        @open-dialog="openUpgradeDialog"
        @open-signin="openSignInDialog"
        @open-result="activeResultToolId = $event"
        @enable-tool="handleUpdateToolPref({ id: $event, enabled: true })"
        @sync-remote="syncRemoteIdentifiersNow()"
      />

      <ToolboxScriptCards
        v-if="showScriptCards"
        :tools="visibleScriptTools"
        :busy="busy"
        :running-tool-id="runningToolId"
        :saving-tool-id="savingToolId"
        :has-result="hasScriptResult"
        :format-state="formatScriptState"
        @enable="handleUpdateToolPref({ id: $event, enabled: true })"
        @open-result="openScriptResult"
        @open-view="openScriptView"
        @open-edit="(id, tab) => openEditScriptDialog(id, tab)"
        @open-config="openScriptConfigDialog"
        @check-update="url => openInstallDialog('url', url)"
        @run="handleRunScript"
      />
    </div>

    <ToolboxScriptEditorDialog
      v-model="scriptEditorOpen"
      :mode="scriptEditorMode"
      :initial-tab="scriptEditorInitialTab"
      :script-id="scriptEditorId"
      :code="scriptEditorCode"
      :load-error="scriptEditorLoadError"
      :webhook-token="scriptWebhookToken"
      :templates="templates"
      :hidden-builtin-count="hiddenBuiltinTemplateCount"
      :template-busy="templateBusy"
      :template-save-seq="templateSaveSeq"
      :saving="scriptSaving"
      :testing="scriptTesting"
      :simulating="scriptSimulating"
      :rotating-webhook="scriptRotatingWebhook"
      :deleting="scriptDeleting"
      :sim-output="scriptSimOutput"
      :sim-error="scriptSimError"
      @save="handleSaveScript"
      @test="handleTestScript"
      @simulate="handleSimulateScript"
      @rotate-webhook="handleRotateWebhookToken"
      @copy-webhook="copyScriptWebhookUrl"
      @delete="handleDeleteScript"
      @save-template="handleSaveCustomTemplate"
      @delete-template="handleDeleteTemplate"
      @restore-templates="handleRestoreBuiltinTemplates"
      @copy-ai-prompt="copyAIPromptGuide"
    />

    <SubscribeGuardDialog
      v-model="guardDialogOpen"
      :busy="busy"
      :busy-action="guardBusyAction"
      :status="guardStatus"
      :dry-report="guardDryReport"
      @save-config="handleSaveSubscribeGuard"
      @dry-run="handleDryRunGuard"
      @run-now="handleRunGuardNow"
      @item-action="handleGuardItemAction"
      @clear-report="guardDryReport = null"
    />

    <ToolboxSchemaDialog
      v-model="schemaDialogOpen"
      :busy="schemaSaving"
      :tool="schemaTool"
      :initial-config="schemaConfig"
      :configured-secret-keys="schemaSecretKeys"
      @save="handleSaveScriptConfig"
    />

    <ToolboxManagerDialog
      v-model="managerDialogOpen"
      :busy="busy"
      :saving-tool-id="savingToolId"
      :preset="activePreset"
      :strm-enabled="strmEnabled"
      :tools="registryTools"
      @apply-preset="handleApplyPreset"
      @update-tool="handleUpdateToolPref"
    />

    <ToolboxButlerDialog
      :model-value="activeDialog === 'qb_clean'"
      :busy="busy"
      :busy-action="butlerBusyAction"
      :policy="cleanPolicy"
      :status="butlerStatus"
      :preview-report="cleanReport"
      @update:model-value="!$event && (activeDialog = null)"
      @save-policy="handleSaveCleanPolicy"
      @dry-run="handleRunClean($event, true)"
      @run-now="handleRunClean($event, false)"
      @refresh-site-cache="handleButlerRefreshSiteCache"
    />

    <ToolboxDialogs
      :active-dialog="activeDialog"
      :busy="busy"
      :busy-action="upgradeBusyAction"
      :clients="downloaderClients"
      :report="trackerReport"
      @close="activeDialog = null"
      @run-tracker-replace="runTrackerReplaceDetailed"
      @clear-report="trackerReport = null"
    />

    <LinkedDeleteDialog
      :model-value="activeDialog === 'linked_delete'"
      :busy="busy"
      :busy-action="upgradeBusyAction"
      :workbench="linkedWorkbench"
      :webhook-url="webhookUrl"
      @update:model-value="!$event && (activeDialog = null)"
      @save="saveLinkedWorkbenchConfig"
      @undo="undoLinkedDeleteItem"
      @delete-record="deleteLinkedDeleteRecord"
      @copy-webhook="copyWebhookUrl"
    />

    <SiteSignInDialog
      :model-value="activeDialog === 'site_signin'"
      :initial-tab="signInInitialTab"
      :busy="busy"
      :busy-action="upgradeBusyAction"
      :status="signInStatus"
      @update:model-value="!$event && (activeDialog = null)"
      @save="saveSignInConfig"
      @run="runSignInBatch"
      @clear-cache="clearSignInTodayCache"
    />

    <RemoteIdentifiersDialog
      :model-value="activeDialog === 'remote_identifiers'"
      :busy="busy"
      :busy-action="upgradeBusyAction"
      :data="remoteIdentData"
      @update:model-value="!$event && (activeDialog = null)"
      @save="saveRemoteIdentifiersConfig"
      @sync="syncRemoteIdentifiersNow"
    />

    <ToolboxResultDialog
      :record="activeResultRecord"
      :busy="runningToolId !== null"
      @close="activeResultToolId = null"
      @rerun="handleAnyResultRerun"
      @toggle-ignore="toggleSignInIgnore"
    />

    <ScriptInstallDialog
      v-model="installDialogOpen"
      :initial-tab="installInitialTab"
      :busy="installBusy"
      :preview="installPreview"
      :source-urls="sourceUrls"
      :source-feeds="sourceFeeds"
      :source-items="sourceItems"
      :update-items="updateItems"
      @fetch-preview="fetchScriptPreview"
      @confirm-install="confirmInstallScript"
      @load-sources="loadScriptSources(true)"
      @save-sources="saveScriptSources"
      @check-updates="checkAllUpdates"
    />

    <ScriptViewDialog
      v-model="viewDialogOpen"
      :tool="viewTool"
      :payload="viewPayload"
      :loading="viewLoading"
      :busy-action="viewActionBusy"
      @refresh="refreshScriptView"
      @action="runScriptViewAction"
    />
  </div>
</template>

<style scoped lang="scss">
.ym-toolbox-page {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.ym-toolbox-strip {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.ym-toolbox-summary {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
}

.ym-toolbox-pill {
  padding: 5px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 999px;
  background: var(--ym-surface);
  color: var(--ym-ink);
  font-size: 0.78125rem;
  font-weight: 600;

  &--muted {
    background: var(--ym-surface-2);
    color: var(--ym-ink-muted);
  }
}

.ym-toolbox-bar-actions {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.ym-toolbox-filter {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 3px;
  border: 1px solid var(--ym-border);
  border-radius: 999px;
  background: var(--ym-surface-2);
}

.ym-toolbox-filter-btn {
  padding: 3px 10px;
  border: 0;
  border-radius: 999px;
  background: transparent;
  color: var(--ym-ink-muted);
  font: inherit;
  font-size: 0.75rem;
  font-weight: 600;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    color: var(--ym-ink);
  }

  &.is-active {
    background: var(--ym-surface);
    color: var(--ym-ink);
    box-shadow: var(--ym-shadow-sm);
  }
}

.ym-toolbox-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 44px 24px;
  border: 1px dashed var(--ym-border-strong);
  text-align: center;
}

.ym-toolbox-empty-title {
  color: var(--ym-ink);
  font-size: 1rem;
  font-weight: 680;
}

.ym-toolbox-empty-desc {
  margin: 0 0 6px;
  color: var(--ym-ink-muted);
  font-size: 0.84375rem;
}

.ym-toolbox-note {
  color: var(--ym-ink-muted);
  font-size: 0.8125rem;
}

.ym-toolbox-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 18px;
}

@media (max-width: 1280px) {
  .ym-toolbox-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 760px) {
  .ym-toolbox-grid {
    grid-template-columns: 1fr;
  }
}
</style>

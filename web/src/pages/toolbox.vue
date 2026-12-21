<script setup lang="ts">
import { useRouter } from 'vue-router'
import ToolboxButlerDialog from '@/views/toolbox/ToolboxButlerDialog.vue'
import ToolboxDialogs from '@/views/toolbox/ToolboxDialogs.vue'
import ToolboxManagerDialog from '@/views/toolbox/ToolboxManagerDialog.vue'
import ToolboxResultDialog from '@/views/toolbox/ToolboxResultDialog.vue'
import ToolboxToolCard from '@/views/toolbox/ToolboxToolCard.vue'
import { useToolboxState } from '@/views/toolbox/useToolboxState'

const router = useRouter()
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
  visibleToolCount,
  disabledToolCount,
  strmEnabled,
  isToolEnabled,
  isToolVisible,
  handleUpdateToolPref,
  handleApplyPreset,
  cleanPolicy,
  cleanReport,
  butlerStatus,
  butlerBusyAction,
  subscribeGuardConfig,
  linkedDeleteConfig,
  resultMap,
  webhookUrl,
  formatJobState,
  loadAll,
  loadButlerStatus,
  handleSaveCleanPolicy,
  handleRunClean,
  handleButlerRefreshSiteCache,
  handleRunTrackerReplace,
  handleSaveLinkedDelete,
  handleSaveSubscribeGuard,
  runSiteSignInNow,
  toggleSignInIgnore,
  triggerJob,
  handleResultRerun,
  copyWebhookUrl,
} = useToolboxState()

function openButlerDialog() {
  cleanReport.value = null
  activeDialog.value = 'qb_clean'
  void loadButlerStatus()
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
        <span class="ym-toolbox-note">零 Python 插件开销 · 统一 Go 引擎执行、按需启停与卡片管理</span>
      </div>
      <div class="ym-toolbox-bar-actions">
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

    <VCard v-if="visibleToolCount === 0" class="ym-toolbox-empty">
      <VIcon icon="mdi-toolbox-outline" size="34" color="primary" />
      <div class="ym-toolbox-empty-title">当前已隐藏全部工具卡片</div>
      <p class="ym-toolbox-empty-desc">
        你可以在「管理工具箱」中重新勾选要显示的工具卡片，或一键切换场景预设。
      </p>
      <VBtn color="primary" variant="tonal" prepend-icon="mdi-tune-variant" @click="managerDialogOpen = true">
        打开管理工具箱
      </VBtn>
    </VCard>

    <div v-else class="ym-toolbox-grid">
      <ToolboxToolCard
        v-if="isToolVisible('qb_clean')"
        icon="mdi-broom"
        tone="sky"
        name="QB 任务管家"
        meta="qBittorrent · H&R 核验与安全清理"
        description="三路 H&R 精准保护、单种详情页与站方状态页双重核验、非 H&R 自动快清、站点补标与孤儿空标签回收。"
        :badge-text="cleanPolicy.enabled ? '每 10 分钟巡检' : '手动 / 演练'"
        :badge-color="cleanPolicy.enabled ? 'success' : 'primary'"
        :state-text="
          isToolEnabled('qb_clean')
            ? `保护中 ${butlerStatus.stats.protected_total} · 非 H&R ${cleanPolicy.after_complete_minutes} 分钟 · 缓冲 +${cleanPolicy.hr_buffer_hours}h`
            : '已在管理工具箱停用 · 定时巡检暂停'
        "
        :enabled="isToolEnabled('qb_clean')"
        :saving="savingToolId === 'qb_clean'"
        @enable="handleUpdateToolPref({ id: 'qb_clean', enabled: true })"
      >
        <template #actions>
          <VBtn size="small" color="primary" variant="tonal" @click="openButlerDialog">
            打开工作台
          </VBtn>
        </template>
      </ToolboxToolCard>

      <ToolboxToolCard
        v-if="isToolVisible('tracker_replace')"
        icon="mdi-swap-horizontal-circle-outline"
        tone="amber"
        name="批量替换 Tracker"
        meta="种子维护 · 替代 TrackerEditor"
        description="一键批量查找并替换 qBittorrent 队列中匹配种子的 Tracker 域名或 Passkey，站点换域名免逐条手改。"
        badge-text="按需执行"
        badge-color="warning"
        :state-text="isToolEnabled('tracker_replace') ? '支持全量做种队列匹配' : '已在管理工具箱停用'"
        :enabled="isToolEnabled('tracker_replace')"
        :saving="savingToolId === 'tracker_replace'"
        @enable="handleUpdateToolPref({ id: 'tracker_replace', enabled: true })"
      >
        <template #actions>
          <VBtn
            v-if="isToolEnabled('tracker_replace')"
            size="small"
            color="primary"
            variant="tonal"
            @click="activeDialog = 'tracker_replace'"
          >
            打开工具
          </VBtn>
        </template>
      </ToolboxToolCard>

      <ToolboxToolCard
        v-if="isToolVisible('linked_delete')"
        icon="mdi-delete-restore"
        tone="rose"
        name="Emby 联动删除"
        :meta="strmEnabled ? '延迟回收站 · 替代 LinkedMediaDel' : '纯本地模式 · 替代 LinkedMediaDel'"
        :description="
          strmEnabled
            ? '接收 Emby 删片 Webhook，同步清理本地整理文件或延迟移入云端回收站，倒计时结束前支持一键撤销。'
            : '接收 Emby 删片 Webhook，延迟清理本地已整理媒体文件与字幕，倒计时结束前支持防误删（STRM 模块已关闭）。'
        "
        badge-text="每 1 分钟巡检"
        badge-color="success"
        :state-text="isToolEnabled('linked_delete') ? `延迟 ${linkedDeleteConfig.delay_seconds} 秒` : 'Webhook 与队列巡检已暂停'"
        :enabled="isToolEnabled('linked_delete')"
        :saving="savingToolId === 'linked_delete'"
        @enable="handleUpdateToolPref({ id: 'linked_delete', enabled: true })"
      >
        <template #actions>
          <VBtn
            v-if="isToolEnabled('linked_delete') && strmEnabled"
            size="small"
            color="default"
            variant="outlined"
            @click="router.push('/strm')"
          >
            看队列
          </VBtn>
          <VBtn size="small" color="primary" variant="tonal" @click="activeDialog = 'linked_delete'">
            配置
          </VBtn>
        </template>
      </ToolboxToolCard>

      <ToolboxToolCard
        v-if="isToolVisible('subscribe_guard')"
        icon="mdi-shield-check-outline"
        tone="emerald"
        name="追剧保护助手"
        meta="订阅守护 · 替代 SubscribeAssistant"
        description="自动执行长期无更新休眠、洗版单集提升全季、卡死种子超时换源以及手动删种后自动补搜。"
        :badge-text="subscribeGuardConfig.enabled ? '每 30 分钟' : '已停用'"
        :badge-color="subscribeGuardConfig.enabled ? 'success' : 'default'"
        :state-text="
          !isToolEnabled('subscribe_guard')
            ? '已在管理工具箱停用 · 定时巡检暂停'
            : resultMap.subscribe_guards
              ? formatJobState('subscribe_guards')
              : `${subscribeGuardConfig.idle_days} 天休眠 · ${subscribeGuardConfig.stall_hours}h 换源`
        "
        :enabled="isToolEnabled('subscribe_guard')"
        :saving="savingToolId === 'subscribe_guard'"
        @enable="handleUpdateToolPref({ id: 'subscribe_guard', enabled: true })"
      >
        <template #actions>
          <template v-if="isToolEnabled('subscribe_guard')">
            <VBtn
              v-if="resultMap.subscribe_guards"
              size="small"
              color="default"
              variant="text"
              @click="activeResultToolId = 'subscribe_guards'"
            >
              看结果
            </VBtn>
            <VBtn
              size="small"
              color="default"
              variant="outlined"
              :loading="runningToolId === 'subscribe_guards'"
              :disabled="busy || (runningToolId !== null && runningToolId !== 'subscribe_guards')"
              @click="triggerJob('subscribe_guards', '追剧保护巡检')"
            >
              立即巡检
            </VBtn>
          </template>
          <VBtn size="small" color="primary" variant="tonal" @click="activeDialog = 'subscribe_guard'">
            配置
          </VBtn>
        </template>
      </ToolboxToolCard>

      <ToolboxToolCard
        v-if="isToolVisible('site_signin')"
        icon="mdi-calendar-check-outline"
        tone="sky"
        name="站点自动签到"
        meta="NexusPHP · 替代 AutoSignIn"
        description="纯轻量 HTTP 自动为已启用的标准 NexusPHP 站点执行每日签到，自动识别无签到页站点并支持一键忽略。"
        badge-text="每 12 小时"
        badge-color="success"
        :state-text="isToolEnabled('site_signin') ? formatJobState('site_signin') : '已在管理工具箱停用 · 自动签到暂停'"
        :enabled="isToolEnabled('site_signin')"
        :saving="savingToolId === 'site_signin'"
        @enable="handleUpdateToolPref({ id: 'site_signin', enabled: true })"
      >
        <template #actions>
          <template v-if="isToolEnabled('site_signin')">
            <VBtn
              v-if="resultMap.site_signin"
              size="small"
              color="default"
              variant="outlined"
              @click="activeResultToolId = 'site_signin'"
            >
              看结果
            </VBtn>
            <VBtn
              size="small"
              color="primary"
              variant="tonal"
              :loading="runningToolId === 'site_signin'"
              :disabled="busy || (runningToolId !== null && runningToolId !== 'site_signin')"
              @click="runSiteSignInNow"
            >
              立即签到
            </VBtn>
          </template>
        </template>
      </ToolboxToolCard>

      <ToolboxToolCard
        v-if="isToolVisible('remote_identifiers')"
        icon="mdi-cloud-sync-outline"
        tone="slate"
        name="远程识别词同步"
        meta="WASM 识别核 · 替代 RemoteIdentifiers"
        description="定时同步远端共享自定义识别词并实时热加载到内置 Rust WASM 识别引擎，提升冷门番剧命中率。"
        badge-text="每 24 小时"
        badge-color="success"
        :state-text="
          isToolEnabled('remote_identifiers')
            ? formatJobState('remote_identifiers')
            : '已在管理工具箱停用 · 定时同步暂停'
        "
        :enabled="isToolEnabled('remote_identifiers')"
        :saving="savingToolId === 'remote_identifiers'"
        @enable="handleUpdateToolPref({ id: 'remote_identifiers', enabled: true })"
      >
        <template #actions>
          <VBtn size="small" color="default" variant="outlined" @click="router.push('/setting?tab=rule')">
            看规则
          </VBtn>
          <VBtn
            v-if="isToolEnabled('remote_identifiers')"
            size="small"
            color="primary"
            variant="tonal"
            :loading="runningToolId === 'remote_identifiers'"
            :disabled="busy || (runningToolId !== null && runningToolId !== 'remote_identifiers')"
            @click="triggerJob('remote_identifiers', '远程识别词同步')"
          >
            立即同步
          </VBtn>
        </template>
      </ToolboxToolCard>
    </div>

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
      :subscribe-guard-config="subscribeGuardConfig"
      :linked-delete-config="linkedDeleteConfig"
      :webhook-url="webhookUrl"
      @close="activeDialog = null"
      @run-tracker-replace="handleRunTrackerReplace"
      @save-linked-delete="handleSaveLinkedDelete"
      @save-subscribe-guard="handleSaveSubscribeGuard"
      @copy-webhook="copyWebhookUrl"
    />

    <ToolboxResultDialog
      :record="activeResultRecord"
      :busy="runningToolId !== null"
      @close="activeResultToolId = null"
      @rerun="handleResultRerun"
      @toggle-ignore="toggleSignInIgnore"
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
  align-items: center;
  gap: 8px;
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

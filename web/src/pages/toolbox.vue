<script setup lang="ts">
import { useRouter } from 'vue-router'
import ToolboxCleanDialog from '@/views/toolbox/ToolboxCleanDialog.vue'
import ToolboxDialogs from '@/views/toolbox/ToolboxDialogs.vue'
import ToolboxResultDialog from '@/views/toolbox/ToolboxResultDialog.vue'
import { useToolboxState } from '@/views/toolbox/useToolboxState'

const router = useRouter()
const {
  loading,
  busy,
  runningToolId,
  activeDialog,
  activeResultToolId,
  activeResultRecord,
  cleanPolicy,
  cleanReport,
  downloadTagConfig,
  subscribeGuardConfig,
  linkedDeleteConfig,
  resultMap,
  webhookUrl,
  formatJobState,
  loadAll,
  handleSaveCleanPolicy,
  handleRunClean,
  handleSaveDownloadTag,
  handleRunTrackerReplace,
  handleSaveLinkedDelete,
  handleSaveSubscribeGuard,
  runSiteSignInNow,
  toggleSignInIgnore,
  triggerJob,
  handleResultRerun,
  copyWebhookUrl,
} = useToolboxState()

onMounted(() => {
  void loadAll()
})
</script>

<template>
  <div class="ym-toolbox-page">
    <div class="ym-toolbox-strip">
      <div class="ym-toolbox-summary">
        <span class="ym-toolbox-pill tabular-nums">7 项原生内置工具</span>
        <span class="ym-toolbox-note">零 Python 插件开销 · 统一 Go 引擎执行与安全熔断</span>
      </div>
      <VBtn size="small" color="default" variant="outlined" prepend-icon="mdi-refresh" :loading="loading" @click="loadAll">
        刷新状态
      </VBtn>
    </div>

    <div class="ym-toolbox-grid">
      <!-- 1. QB AutoClean -->
      <VCard class="ym-tool-card">
        <div class="ym-tool-head">
          <div class="ym-tool-icon ym-tool-icon--sky"><VIcon icon="mdi-broom" size="21" /></div>
          <div class="ym-tool-titles">
            <div class="ym-tool-name">保种安全清理</div>
            <div class="ym-tool-meta">qBittorrent · 替代 QBAutoClean</div>
          </div>
          <VChip size="x-small" :color="cleanPolicy.enabled ? 'success' : 'primary'" variant="tonal">
            {{ cleanPolicy.enabled ? '每 10 分钟定时' : '手动 / 试运行' }}
          </VChip>
        </div>
        <p class="ym-tool-desc">
          非 HR 种子下载完成满指定分钟自动删种（校验已入库防误删）；带 HR 标签或 HR 站点自动保种保护，达标后再释放清理。
        </p>
        <div class="ym-tool-foot">
          <span class="ym-tool-state tabular-nums">
            非 HR {{ cleanPolicy.after_complete_minutes }} 分钟 · HR {{ cleanPolicy.default_hr_hours }}h 保护
          </span>
          <div class="ym-tool-actions">
            <VBtn size="small" color="primary" variant="tonal" @click="cleanReport = null; activeDialog = 'qb_clean'">
              配置与预览
            </VBtn>
          </div>
        </div>
      </VCard>

      <!-- 2. Download Site Tag -->
      <VCard class="ym-tool-card">
        <div class="ym-tool-head">
          <div class="ym-tool-icon ym-tool-icon--emerald"><VIcon icon="mdi-tag-multiple-outline" size="21" /></div>
          <div class="ym-tool-titles">
            <div class="ym-tool-name">下载自动标签</div>
            <div class="ym-tool-meta">推种策略 · 替代 DownloadSiteTag</div>
          </div>
          <VChip size="x-small" :color="downloadTagConfig.enabled ? 'success' : 'default'" variant="tonal">
            {{ downloadTagConfig.enabled ? '已启用' : '已停用' }}
          </VChip>
        </div>
        <p class="ym-tool-desc">
          订阅或搜索推种至 qBittorrent 时，自动附加主标签、来源站点名、媒体类型，并自动识别 HR 种子打上 HR 标签。
        </p>
        <div class="ym-tool-foot">
          <span class="ym-tool-state">
            前缀：{{ downloadTagConfig.base_tag || 'YoMuse' }}{{ downloadTagConfig.add_hr_tag ? ` · 自动打 ${downloadTagConfig.hr_tag || 'HR'}` : '' }}
          </span>
          <div class="ym-tool-actions">
            <VBtn size="small" color="primary" variant="tonal" @click="activeDialog = 'download_tag'">配置</VBtn>
          </div>
        </div>
      </VCard>

      <!-- 3. Tracker Editor -->
      <VCard class="ym-tool-card">
        <div class="ym-tool-head">
          <div class="ym-tool-icon ym-tool-icon--amber"><VIcon icon="mdi-swap-horizontal-circle-outline" size="21" /></div>
          <div class="ym-tool-titles">
            <div class="ym-tool-name">批量替换 Tracker</div>
            <div class="ym-tool-meta">种子维护 · 替代 TrackerEditor</div>
          </div>
          <VChip size="x-small" color="warning" variant="tonal">按需执行</VChip>
        </div>
        <p class="ym-tool-desc">
          一键批量查找并替换 qBittorrent 队列中匹配种子的 Tracker 域名或 Passkey，站点换域名免逐条手改。
        </p>
        <div class="ym-tool-foot">
          <span class="ym-tool-state">支持全量做种队列匹配</span>
          <div class="ym-tool-actions">
            <VBtn size="small" color="primary" variant="tonal" @click="activeDialog = 'tracker_replace'">打开工具</VBtn>
          </div>
        </div>
      </VCard>

      <!-- 4. Emby Linked Delete -->
      <VCard class="ym-tool-card">
        <div class="ym-tool-head">
          <div class="ym-tool-icon ym-tool-icon--rose"><VIcon icon="mdi-delete-restore" size="21" /></div>
          <div class="ym-tool-titles">
            <div class="ym-tool-name">Emby 联动删除</div>
            <div class="ym-tool-meta">延迟回收站 · 替代 LinkedMediaDel</div>
          </div>
          <VChip size="x-small" color="success" variant="tonal">每 1 分钟巡检</VChip>
        </div>
        <p class="ym-tool-desc">
          接收 Emby 删片 Webhook，同步清理本地整理文件或延迟移入云端回收站，倒计时结束前支持一键撤销。
        </p>
        <div class="ym-tool-foot">
          <span class="ym-tool-state tabular-nums">延迟 {{ linkedDeleteConfig.delay_seconds }} 秒</span>
          <div class="ym-tool-actions">
            <VBtn size="small" color="default" variant="outlined" @click="router.push('/strm')">看队列</VBtn>
            <VBtn size="small" color="primary" variant="tonal" @click="activeDialog = 'linked_delete'">配置</VBtn>
          </div>
        </div>
      </VCard>

      <!-- 5. Subscribe Guard -->
      <VCard class="ym-tool-card">
        <div class="ym-tool-head">
          <div class="ym-tool-icon ym-tool-icon--emerald"><VIcon icon="mdi-shield-check-outline" size="21" /></div>
          <div class="ym-tool-titles">
            <div class="ym-tool-name">追剧保护助手</div>
            <div class="ym-tool-meta">订阅守护 · 替代 SubscribeAssistant</div>
          </div>
          <VChip size="x-small" :color="subscribeGuardConfig.enabled ? 'success' : 'default'" variant="tonal">
            {{ subscribeGuardConfig.enabled ? '每 30 分钟' : '已停用' }}
          </VChip>
        </div>
        <p class="ym-tool-desc">
          自动执行长期无更新休眠、洗版单集提升全季、卡死种子超时换源以及手动删种后自动补搜。
        </p>
        <div class="ym-tool-foot">
          <span class="ym-tool-state tabular-nums">
            {{ resultMap.subscribe_guards ? formatJobState('subscribe_guards') : `${subscribeGuardConfig.idle_days} 天休眠 · ${subscribeGuardConfig.stall_hours}h 换源` }}
          </span>
          <div class="ym-tool-actions">
            <VBtn v-if="resultMap.subscribe_guards" size="small" color="default" variant="text" @click="activeResultToolId = 'subscribe_guards'">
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
            <VBtn size="small" color="primary" variant="tonal" @click="activeDialog = 'subscribe_guard'">配置</VBtn>
          </div>
        </div>
      </VCard>

      <!-- 6. Auto Sign-In -->
      <VCard class="ym-tool-card">
        <div class="ym-tool-head">
          <div class="ym-tool-icon ym-tool-icon--sky"><VIcon icon="mdi-calendar-check-outline" size="21" /></div>
          <div class="ym-tool-titles">
            <div class="ym-tool-name">站点自动签到</div>
            <div class="ym-tool-meta">NexusPHP · 替代 AutoSignIn</div>
          </div>
          <VChip size="x-small" color="success" variant="tonal">每 12 小时</VChip>
        </div>
        <p class="ym-tool-desc">
          纯轻量 HTTP 自动为已启用的标准 NexusPHP 站点执行每日签到，自动识别无签到页站点并支持一键忽略。
        </p>
        <div class="ym-tool-foot">
          <span class="ym-tool-state tabular-nums">{{ formatJobState('site_signin') }}</span>
          <div class="ym-tool-actions">
            <VBtn v-if="resultMap.site_signin" size="small" color="default" variant="outlined" @click="activeResultToolId = 'site_signin'">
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
          </div>
        </div>
      </VCard>

      <!-- 7. Remote Identifiers Sync -->
      <VCard class="ym-tool-card">
        <div class="ym-tool-head">
          <div class="ym-tool-icon ym-tool-icon--slate"><VIcon icon="mdi-cloud-sync-outline" size="21" /></div>
          <div class="ym-tool-titles">
            <div class="ym-tool-name">远程识别词同步</div>
            <div class="ym-tool-meta">WASM 识别核 · 替代 RemoteIdentifiers</div>
          </div>
          <VChip size="x-small" color="success" variant="tonal">每 24 小时</VChip>
        </div>
        <p class="ym-tool-desc">
          定时同步远端共享自定义识别词并实时热加载到内置 Rust WASM 识别引擎，提升冷门番剧命中率。
        </p>
        <div class="ym-tool-foot">
          <span class="ym-tool-state tabular-nums">{{ formatJobState('remote_identifiers') }}</span>
          <div class="ym-tool-actions">
            <VBtn size="small" color="default" variant="outlined" @click="router.push('/setting?tab=rule')">看规则</VBtn>
            <VBtn
              size="small"
              color="primary"
              variant="tonal"
              :loading="runningToolId === 'remote_identifiers'"
              :disabled="busy || (runningToolId !== null && runningToolId !== 'remote_identifiers')"
              @click="triggerJob('remote_identifiers', '远程识别词同步')"
            >
              立即同步
            </VBtn>
          </div>
        </div>
      </VCard>
    </div>

    <ToolboxCleanDialog
      :model-value="activeDialog === 'qb_clean'"
      :busy="busy"
      :clean-policy="cleanPolicy"
      :clean-report="cleanReport"
      @update:model-value="!$event && (activeDialog = null)"
      @save-policy="handleSaveCleanPolicy"
      @run-clean="handleRunClean"
    />

    <ToolboxDialogs
      :active-dialog="activeDialog"
      :busy="busy"
      :download-tag-config="downloadTagConfig"
      :subscribe-guard-config="subscribeGuardConfig"
      :linked-delete-config="linkedDeleteConfig"
      :webhook-url="webhookUrl"
      @close="activeDialog = null"
      @save-download-tag="handleSaveDownloadTag"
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

.ym-tool-card {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 20px 22px;
  transition: border-color 160ms var(--ym-ease, ease);

  &:hover {
    border-color: var(--ym-border-strong);
  }
}

.ym-tool-head {
  display: flex;
  align-items: center;
  gap: 13px;
}

.ym-tool-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  inline-size: 42px;
  block-size: 42px;
  border-radius: 12px;
  flex-shrink: 0;

  &--sky {
    border: 1px solid var(--mp-primary-border);
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
  }

  &--emerald {
    border: 1px solid var(--mp-success-border);
    background: var(--ym-success-soft);
    color: var(--ym-success);
  }

  &--amber {
    border: 1px solid var(--mp-warning-border);
    background: var(--ym-warning-soft);
    color: var(--ym-warning);
  }

  &--rose {
    border: 1px solid var(--mp-destructive-border);
    background: var(--ym-danger-soft);
    color: var(--mp-destructive-fg);
  }

  &--slate {
    border: 1px solid var(--ym-border-strong);
    background: var(--ym-surface-2);
    color: var(--ym-ink-secondary);
  }
}

.ym-tool-titles {
  flex: 1;
  min-inline-size: 0;
}

.ym-tool-name {
  color: var(--ym-ink);
  font-size: 0.96875rem;
  font-weight: 680;
  letter-spacing: -0.01em;
  line-height: 1.3;
}

.ym-tool-meta {
  margin-top: 3px;
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
  line-height: 1.3;
}

.ym-tool-desc {
  margin: 0;
  color: var(--ym-ink-secondary);
  font-size: 0.84375rem;
  line-height: 1.62;
}

.ym-tool-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-top: auto;
  padding-top: 14px;
  border-top: 1px solid var(--ym-border);
}

.ym-tool-state {
  color: var(--ym-ink-muted);
  font-size: 0.78125rem;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.ym-tool-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;

  :deep(.v-btn) {
    min-block-size: 32px;
    padding-inline: 12px;
    font-size: 0.8125rem;
  }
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

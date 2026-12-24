<script setup lang="ts">
import ToolboxToolCard from './ToolboxToolCard.vue'
import type {
  AutoCleanPolicy,
  ButlerStatusResponse,
  DownloaderClientInfo,
  GuardStatusResponse,
  LinkedDeleteWorkbenchResponse,
  RemoteIdentifiersResponse,
  SiteSignInStatusResponse,
  SubscribeGuardConfig,
  ToolboxDialogKind,
  ToolResultRecord,
} from './toolboxTypes'

const props = defineProps<{
  busy: boolean
  runningToolId: string | null
  savingToolId: string | null
  strmEnabled: boolean
  cleanPolicy: AutoCleanPolicy
  butlerStatus: ButlerStatusResponse
  guardStatus: GuardStatusResponse
  subscribeGuardConfig: SubscribeGuardConfig
  linkedWorkbench: LinkedDeleteWorkbenchResponse
  signInStatus: SiteSignInStatusResponse
  remoteIdentData: RemoteIdentifiersResponse
  downloaderClients: DownloaderClientInfo[]
  resultMap: Record<string, ToolResultRecord>
  isToolEnabled: (id: string) => boolean
  isToolVisible: (id: string) => boolean
  formatJobState: (id: string) => string
}>()

const emit = defineEmits<{
  'open-butler': []
  'open-guard': []
  'open-dialog': [kind: Exclude<ToolboxDialogKind, null>]
  'open-signin': [tab: 'history' | 'policy']
  'open-result': [toolId: string]
  'enable-tool': [id: string]
  'sync-remote': []
}>()

const trackerClientSummary = computed(() => {
  if (props.downloaderClients.length === 0) return '支持 QB + TR 全量 Tracker 扫描'
  const tags = props.downloaderClients.map(c => `${c.name}(${c.type === 'transmission' ? 'TR' : 'QB'})`)
  return `已接入：${tags.join(' / ')}`
})

const linkedStateSummary = computed(() => {
  const cfg = props.linkedWorkbench.config
  const localLabel = cfg.local.enabled ? (cfg.local.del_source ? '本地删源+联动下载器' : '本地仅删库') : '本地暂停'
  if (!props.strmEnabled) return `${localLabel} · H&R 保护${cfg.local.respect_hr ? '开' : '关'}`
  return `${localLabel} · 网盘待删 ${props.linkedWorkbench.stats.cloud_pending} (${cfg.cloud.delay_seconds}s)`
})

const signInBadgeText = computed(() => {
  const cfg = props.signInStatus.config
  if (!cfg.enabled) return '手动执行'
  if (cfg.schedule_mode === 'cron') return `Cron: ${cfg.cron}`
  if (cfg.schedule_mode === 'interval') return `间隔 ${cfg.interval_expr}`
  return '9–23 点随机 2 次'
})

const signInStateText = computed(() => {
  const st = props.signInStatus.today_stats
  const ok = st.signed + st.login_ok
  const err = st.failed + st.cookie_expired
  return `今日成功 ${ok}${err > 0 ? ` · 异常 ${err}` : ''} · 下次 ${props.signInStatus.next_run || '待定'}`
})

const remoteUrlCount = computed(() =>
  props.remoteIdentData.config.file_urls
    .split('\n')
    .map(s => s.trim())
    .filter(s => s.startsWith('http://') || s.startsWith('https://')).length,
)

const remoteStateText = computed(() => {
  const p = props.remoteIdentData.preview
  const last = props.remoteIdentData.status.last_sync_at
  return `${remoteUrlCount.value} 个源 · 远端 ${p.remote_words.length} 条${last ? ` · ${last.slice(5, 16)}` : ''}`
})
</script>

<template>
  <ToolboxToolCard
    v-if="props.isToolVisible('qb_clean')"
    icon="mdi-broom"
    tone="sky"
    name="QB 任务管家"
    meta="qBittorrent"
    description="H&R 守护、定时清种与站点标签管理。"
    :badge-text="cleanPolicy.enabled ? '每 10 分钟' : '手动 / 演练'"
    :badge-color="cleanPolicy.enabled ? 'success' : 'primary'"
    :state-text="
      props.isToolEnabled('qb_clean')
        ? `保护 ${butlerStatus.stats.protected_total} · 缓冲 +${cleanPolicy.hr_buffer_hours}h`
        : '已停用 · 定时巡检暂停'
    "
    :enabled="props.isToolEnabled('qb_clean')"
    :saving="savingToolId === 'qb_clean'"
    @enable="emit('enable-tool', 'qb_clean')"
  >
    <template #actions>
      <VBtn size="small" color="primary" variant="tonal" @click="emit('open-butler')">
        管理
      </VBtn>
    </template>
  </ToolboxToolCard>

  <ToolboxToolCard
    v-if="props.isToolVisible('tracker_replace')"
    icon="mdi-swap-horizontal-circle-outline"
    tone="amber"
    name="批量替换 Tracker"
    meta="QB · Transmission"
    description="批量替换下载器种子 Tracker，支持演练预览。"
    badge-text="按需"
    badge-color="warning"
    :state-text="props.isToolEnabled('tracker_replace') ? trackerClientSummary : '已停用'"
    :enabled="props.isToolEnabled('tracker_replace')"
    :saving="savingToolId === 'tracker_replace'"
    @enable="emit('enable-tool', 'tracker_replace')"
  >
    <template #actions>
      <VBtn
        v-if="props.isToolEnabled('tracker_replace')"
        size="small"
        color="primary"
        variant="tonal"
        @click="emit('open-dialog', 'tracker_replace')"
      >
        打开
      </VBtn>
    </template>
  </ToolboxToolCard>

  <ToolboxToolCard
    v-if="props.isToolVisible('linked_delete')"
    icon="mdi-delete-restore"
    tone="rose"
    name="Emby 联动删除"
    :meta="strmEnabled ? '本地 · 网盘' : '本地模式'"
    :description="
      strmEnabled
        ? 'Emby 删片后同步清理本地源文件或网盘回收站。'
        : 'Emby 删片后同步清理本地源文件与对应下载任务。'
    "
    :badge-text="strmEnabled ? '运行中' : '本地运行'"
    badge-color="success"
    :state-text="props.isToolEnabled('linked_delete') ? linkedStateSummary : '已停用 · 巡检暂停'"
    :enabled="props.isToolEnabled('linked_delete')"
    :saving="savingToolId === 'linked_delete'"
    @enable="emit('enable-tool', 'linked_delete')"
  >
    <template #actions>
      <VBtn size="small" color="primary" variant="tonal" @click="emit('open-dialog', 'linked_delete')">
        管理
      </VBtn>
    </template>
  </ToolboxToolCard>

  <ToolboxToolCard
    v-if="props.isToolVisible('subscribe_guard')"
    icon="mdi-shield-check-outline"
    tone="emerald"
    name="追剧保护助手"
    meta="订阅生命周期"
    description="卡死换源、停播暂停、加更复活与自动洗版。"
    :badge-text="subscribeGuardConfig.enabled ? '每 30 分钟' : '已停用'"
    :badge-color="subscribeGuardConfig.enabled ? 'success' : 'default'"
    :state-text="
      !props.isToolEnabled('subscribe_guard')
        ? '已停用 · 定时巡检暂停'
        : `守护 ${guardStatus.stats.active_total} · 暂停 ${guardStatus.stats.paused_total} · 黑名单 ${guardStatus.stats.blacklist_total}`
    "
    :enabled="props.isToolEnabled('subscribe_guard')"
    :saving="savingToolId === 'subscribe_guard'"
    @enable="emit('enable-tool', 'subscribe_guard')"
  >
    <template #actions>
      <VBtn size="small" color="primary" variant="tonal" @click="emit('open-guard')">
        管理
      </VBtn>
    </template>
  </ToolboxToolCard>

  <ToolboxToolCard
    v-if="props.isToolVisible('site_signin')"
    icon="mdi-calendar-check-outline"
    tone="sky"
    name="站点自动签到"
    meta="定时签到 · 保号"
    description="多站点定时签到、模拟登录保号与 14 天记录。"
    :badge-text="signInBadgeText"
    :badge-color="signInStatus.config.enabled ? 'success' : 'default'"
    :state-text="props.isToolEnabled('site_signin') ? signInStateText : '已停用 · 自动签到暂停'"
    :enabled="props.isToolEnabled('site_signin')"
    :saving="savingToolId === 'site_signin'"
    @enable="emit('enable-tool', 'site_signin')"
  >
    <template #actions>
      <template v-if="props.isToolEnabled('site_signin')">
        <VBtn size="small" color="default" variant="outlined" @click="emit('open-signin', 'history')">
          历史
        </VBtn>
        <VBtn size="small" color="primary" variant="tonal" @click="emit('open-signin', 'policy')">
          管理
        </VBtn>
      </template>
    </template>
  </ToolboxToolCard>

  <ToolboxToolCard
    v-if="props.isToolVisible('remote_identifiers')"
    icon="mdi-cloud-sync-outline"
    tone="slate"
    name="远程识别词同步"
    meta="自定义识别词"
    description="定时拉取远端识别词表，保留本地手写词条。"
    :badge-text="remoteIdentData.config.enabled ? remoteIdentData.config.cron : '手动'"
    :badge-color="remoteIdentData.config.enabled ? 'success' : 'default'"
    :state-text="props.isToolEnabled('remote_identifiers') ? remoteStateText : '已停用 · 定时同步暂停'"
    :enabled="props.isToolEnabled('remote_identifiers')"
    :saving="savingToolId === 'remote_identifiers'"
    @enable="emit('enable-tool', 'remote_identifiers')"
  >
    <template #actions>
      <template v-if="props.isToolEnabled('remote_identifiers')">
        <VBtn
          size="small"
          color="default"
          variant="outlined"
          :loading="runningToolId === 'remote_identifiers'"
          :disabled="busy"
          @click="emit('sync-remote')"
        >
          立即同步
        </VBtn>
        <VBtn size="small" color="primary" variant="tonal" @click="emit('open-dialog', 'remote_identifiers')">
          配置
        </VBtn>
      </template>
    </template>
  </ToolboxToolCard>
</template>

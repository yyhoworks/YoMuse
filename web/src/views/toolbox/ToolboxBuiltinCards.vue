<script setup lang="ts">
import { useRouter } from 'vue-router'
import ToolboxToolCard from './ToolboxToolCard.vue'
import type {
  AutoCleanPolicy,
  ButlerStatusResponse,
  LinkedDeleteConfig,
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
  subscribeGuardConfig: SubscribeGuardConfig
  linkedDeleteConfig: LinkedDeleteConfig
  resultMap: Record<string, ToolResultRecord>
  isToolEnabled: (id: string) => boolean
  isToolVisible: (id: string) => boolean
  formatJobState: (id: string) => string
}>()

const emit = defineEmits<{
  'open-butler': []
  'open-dialog': [kind: Exclude<ToolboxDialogKind, null>]
  'open-result': [toolId: string]
  'enable-tool': [id: string]
  'run-signin': []
  'trigger-job': [jobId: string, label: string]
}>()

const router = useRouter()
</script>

<template>
  <ToolboxToolCard
    v-if="props.isToolVisible('qb_clean')"
    icon="mdi-broom"
    tone="sky"
    name="QB 任务管家"
    meta="qBittorrent · H&R 核验与安全清理"
    description="三路 H&R 精准保护、单种详情页与站方状态页双重核验、非 H&R 自动快清、站点补标与孤儿空标签回收。"
    :badge-text="cleanPolicy.enabled ? '每 10 分钟巡检' : '手动 / 演练'"
    :badge-color="cleanPolicy.enabled ? 'success' : 'primary'"
    :state-text="
      props.isToolEnabled('qb_clean')
        ? `保护中 ${butlerStatus.stats.protected_total} · 非 H&R ${cleanPolicy.after_complete_minutes} 分钟 · 缓冲 +${cleanPolicy.hr_buffer_hours}h`
        : '已在管理工具箱停用 · 定时巡检暂停'
    "
    :enabled="props.isToolEnabled('qb_clean')"
    :saving="savingToolId === 'qb_clean'"
    @enable="emit('enable-tool', 'qb_clean')"
  >
    <template #actions>
      <VBtn size="small" color="primary" variant="tonal" @click="emit('open-butler')">
        打开工作台
      </VBtn>
    </template>
  </ToolboxToolCard>

  <ToolboxToolCard
    v-if="props.isToolVisible('tracker_replace')"
    icon="mdi-swap-horizontal-circle-outline"
    tone="amber"
    name="批量替换 Tracker"
    meta="种子维护 · 替代 TrackerEditor"
    description="一键批量查找并替换 qBittorrent 队列中匹配种子的 Tracker 域名或 Passkey，站点换域名免逐条手改。"
    badge-text="按需执行"
    badge-color="warning"
    :state-text="props.isToolEnabled('tracker_replace') ? '支持全量做种队列匹配' : '已在管理工具箱停用'"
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
        打开工具
      </VBtn>
    </template>
  </ToolboxToolCard>

  <ToolboxToolCard
    v-if="props.isToolVisible('linked_delete')"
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
    :state-text="props.isToolEnabled('linked_delete') ? `延迟 ${linkedDeleteConfig.delay_seconds} 秒` : 'Webhook 与队列巡检已暂停'"
    :enabled="props.isToolEnabled('linked_delete')"
    :saving="savingToolId === 'linked_delete'"
    @enable="emit('enable-tool', 'linked_delete')"
  >
    <template #actions>
      <VBtn
        v-if="props.isToolEnabled('linked_delete') && strmEnabled"
        size="small"
        color="default"
        variant="outlined"
        @click="router.push('/strm')"
      >
        看队列
      </VBtn>
      <VBtn size="small" color="primary" variant="tonal" @click="emit('open-dialog', 'linked_delete')">
        配置
      </VBtn>
    </template>
  </ToolboxToolCard>

  <ToolboxToolCard
    v-if="props.isToolVisible('subscribe_guard')"
    icon="mdi-shield-check-outline"
    tone="emerald"
    name="追剧保护助手"
    meta="订阅守护 · 替代 SubscribeAssistant"
    description="自动执行长期无更新休眠、洗版单集提升全季、卡死种子超时换源以及手动删种后自动补搜。"
    :badge-text="subscribeGuardConfig.enabled ? '每 30 分钟' : '已停用'"
    :badge-color="subscribeGuardConfig.enabled ? 'success' : 'default'"
    :state-text="
      !props.isToolEnabled('subscribe_guard')
        ? '已在管理工具箱停用 · 定时巡检暂停'
        : resultMap.subscribe_guards
          ? props.formatJobState('subscribe_guards')
          : `${subscribeGuardConfig.idle_days} 天休眠 · ${subscribeGuardConfig.stall_hours}h 换源`
    "
    :enabled="props.isToolEnabled('subscribe_guard')"
    :saving="savingToolId === 'subscribe_guard'"
    @enable="emit('enable-tool', 'subscribe_guard')"
  >
    <template #actions>
      <template v-if="props.isToolEnabled('subscribe_guard')">
        <VBtn
          v-if="resultMap.subscribe_guards"
          size="small"
          color="default"
          variant="text"
          @click="emit('open-result', 'subscribe_guards')"
        >
          看结果
        </VBtn>
        <VBtn
          size="small"
          color="default"
          variant="outlined"
          :loading="runningToolId === 'subscribe_guards'"
          :disabled="busy || (runningToolId !== null && runningToolId !== 'subscribe_guards')"
          @click="emit('trigger-job', 'subscribe_guards', '追剧保护巡检')"
        >
          立即巡检
        </VBtn>
      </template>
      <VBtn size="small" color="primary" variant="tonal" @click="emit('open-dialog', 'subscribe_guard')">
        配置
      </VBtn>
    </template>
  </ToolboxToolCard>

  <ToolboxToolCard
    v-if="props.isToolVisible('site_signin')"
    icon="mdi-calendar-check-outline"
    tone="sky"
    name="站点自动签到"
    meta="NexusPHP · 替代 AutoSignIn"
    description="纯轻量 HTTP 自动为已启用的标准 NexusPHP 站点执行每日签到，自动识别无签到页站点并支持一键忽略。"
    badge-text="每 12 小时"
    badge-color="success"
    :state-text="props.isToolEnabled('site_signin') ? props.formatJobState('site_signin') : '已在管理工具箱停用 · 自动签到暂停'"
    :enabled="props.isToolEnabled('site_signin')"
    :saving="savingToolId === 'site_signin'"
    @enable="emit('enable-tool', 'site_signin')"
  >
    <template #actions>
      <template v-if="props.isToolEnabled('site_signin')">
        <VBtn
          v-if="resultMap.site_signin"
          size="small"
          color="default"
          variant="outlined"
          @click="emit('open-result', 'site_signin')"
        >
          看结果
        </VBtn>
        <VBtn
          size="small"
          color="primary"
          variant="tonal"
          :loading="runningToolId === 'site_signin'"
          :disabled="busy || (runningToolId !== null && runningToolId !== 'site_signin')"
          @click="emit('run-signin')"
        >
          立即签到
        </VBtn>
      </template>
    </template>
  </ToolboxToolCard>

  <ToolboxToolCard
    v-if="props.isToolVisible('remote_identifiers')"
    icon="mdi-cloud-sync-outline"
    tone="slate"
    name="远程识别词同步"
    meta="WASM 识别核 · 替代 RemoteIdentifiers"
    description="定时同步远端共享自定义识别词并实时热加载到内置 Rust WASM 识别引擎，提升冷门番剧命中率。"
    badge-text="每 24 小时"
    badge-color="success"
    :state-text="
      props.isToolEnabled('remote_identifiers')
        ? props.formatJobState('remote_identifiers')
        : '已在管理工具箱停用 · 定时同步暂停'
    "
    :enabled="props.isToolEnabled('remote_identifiers')"
    :saving="savingToolId === 'remote_identifiers'"
    @enable="emit('enable-tool', 'remote_identifiers')"
  >
    <template #actions>
      <VBtn size="small" color="default" variant="outlined" @click="router.push('/setting?tab=rule')">
        看规则
      </VBtn>
      <VBtn
        v-if="props.isToolEnabled('remote_identifiers')"
        size="small"
        color="primary"
        variant="tonal"
        :loading="runningToolId === 'remote_identifiers'"
        :disabled="busy || (runningToolId !== null && runningToolId !== 'remote_identifiers')"
        @click="emit('trigger-job', 'remote_identifiers', '远程识别词同步')"
      >
        立即同步
      </VBtn>
    </template>
  </ToolboxToolCard>
</template>

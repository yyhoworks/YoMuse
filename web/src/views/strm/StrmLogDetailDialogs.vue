<script setup lang="ts">
import type { StrmActivityEvent, StrmJobRecord } from './strmTypes'
import {
  formatAccountTitle,
  formatDateTime,
  formatDuration,
  formatRuleTitle,
  formatScanSummary,
  isIssueOutcome,
  modeText,
  outcomeMeta,
} from './strmLogFormat'

const props = defineProps<{
  detailOpen: boolean
  selectedEvent: StrmActivityEvent | null
  jobDetailOpen: boolean
  selectedJob: StrmJobRecord | null
  ruleNameMap: Map<string, string>
  accountNameMap: Map<string, string>
}>()

const emit = defineEmits<{
  'update:detailOpen': [open: boolean]
  'update:jobDetailOpen': [open: boolean]
  jumpRuleLogs: [ruleId: string]
  retryEvent: [ev: StrmActivityEvent]
}>()

const copiedField = ref('')

async function copyText(key: string, text?: string) {
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    copiedField.value = key
    setTimeout(() => { if (copiedField.value === key) copiedField.value = '' }, 1600)
  } catch {
    copiedField.value = ''
  }
}
</script>

<template>
  <!-- Centered Job Detail Modal -->
  <VDialog :model-value="jobDetailOpen" max-width="620" @update:model-value="emit('update:jobDetailOpen', $event)">
    <VCard v-if="selectedJob" class="ym-detail-card">
      <VCardItem>
        <VCardTitle class="d-flex align-center justify-space-between gap-2">
          <span class="d-flex align-center gap-2">
            <span class="ym-status-pill" :class="outcomeMeta(selectedJob.status).cls">{{ outcomeMeta(selectedJob.status).label }}</span>
            <span>{{ formatRuleTitle(props.ruleNameMap, selectedJob.rule_id) }} · {{ modeText(selectedJob) }}任务详情</span>
          </span>
          <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="emit('update:jobDetailOpen', false)" />
        </VCardTitle>
      </VCardItem>
      <VCardText class="d-flex flex-column gap-3">
        <div class="ym-detail-grid">
          <div class="ym-detail-kv"><span>开始时间</span><strong class="ym-mono tabular-nums">{{ formatDateTime(selectedJob.started_at * 1000) }}</strong></div>
          <div class="ym-detail-kv"><span>耗时 / 网盘</span><strong class="tabular-nums">{{ formatDuration(selectedJob) }} · {{ formatAccountTitle(props.accountNameMap, selectedJob.account_id) }}</strong></div>
          <div class="ym-detail-kv"><span>扫描范围</span><strong class="tabular-nums">{{ formatScanSummary(selectedJob) }}</strong></div>
          <div class="ym-detail-kv">
            <span>文件变动</span>
            <strong class="tabular-nums">新增 {{ selectedJob.created }} · 更新 {{ selectedJob.updated }} · 跳过 {{ selectedJob.skipped }} · 失败 {{ selectedJob.errors }}</strong>
          </div>
        </div>

        <div class="ym-detail-box">
          <div class="ym-detail-box-head">
            <span>完整执行说明</span>
            <VBtn size="x-small" variant="text" color="primary" @click="copyText('jobmsg', selectedJob.message)">
              {{ copiedField === 'jobmsg' ? '已复制' : '复制' }}
            </VBtn>
          </div>
          <div class="ym-mono ym-detail-code">{{ selectedJob.message || '无附加说明' }}</div>
        </div>

        <div class="d-flex justify-end gap-2 pt-1">
          <VBtn
            v-if="selectedJob.rule_id && props.ruleNameMap.has(selectedJob.rule_id)"
            size="small"
            color="primary"
            variant="tonal"
            @click="emit('jumpRuleLogs', selectedJob.rule_id)"
          >
            查看该规则生成日志
          </VBtn>
          <VBtn size="small" color="default" variant="tonal" @click="emit('update:jobDetailOpen', false)">关闭</VBtn>
        </div>
      </VCardText>
    </VCard>
  </VDialog>

  <!-- Centered Activity Detail Modal -->
  <VDialog :model-value="detailOpen" max-width="640" @update:model-value="emit('update:detailOpen', $event)">
    <VCard v-if="selectedEvent" class="ym-detail-card">
      <VCardItem>
        <VCardTitle class="d-flex align-center justify-space-between gap-2">
          <span class="d-flex align-center gap-2">
            <span class="ym-status-pill" :class="outcomeMeta(selectedEvent.outcome).cls">{{ outcomeMeta(selectedEvent.outcome).label }}</span>
            <span>{{ selectedEvent.kind === 'playback' ? '302 播放记录详情' : 'STRM 生成记录详情' }}</span>
          </span>
          <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="emit('update:detailOpen', false)" />
        </VCardTitle>
      </VCardItem>
      <VCardText class="d-flex flex-column gap-3">
        <div class="ym-detail-grid">
          <div class="ym-detail-kv"><span>时间</span><strong class="ym-mono tabular-nums">{{ formatDateTime(selectedEvent.time) }}</strong></div>
          <div class="ym-detail-kv"><span>规则 / 网盘</span><strong>{{ formatRuleTitle(props.ruleNameMap, selectedEvent.rule_id, selectedEvent.rule_name) }} · {{ formatAccountTitle(props.accountNameMap, selectedEvent.account_id, selectedEvent.account_name) }}</strong></div>
          <div v-if="selectedEvent.request_count && selectedEvent.request_count > 1" class="ym-detail-kv">
            <span>聚合统计</span>
            <strong class="ym-mono tabular-nums">共 {{ selectedEvent.request_count }} 次请求 · 缓存命中 {{ selectedEvent.cache_hits || 0 }} · 实时解析 {{ selectedEvent.resolve_count || 0 }}</strong>
          </div>
          <div v-if="selectedEvent.http_status || selectedEvent.millis" class="ym-detail-kv">
            <span>响应</span>
            <strong class="ym-mono tabular-nums">HTTP {{ selectedEvent.http_status || '-' }} · {{ selectedEvent.millis || 0 }} ms</strong>
          </div>
        </div>

        <div v-if="selectedEvent.path || selectedEvent.name" class="ym-detail-box">
          <div class="ym-detail-box-head">
            <span>媒体 / 云端源路径</span>
            <VBtn size="x-small" variant="text" color="primary" @click="copyText('path', selectedEvent.path || selectedEvent.name)">
              {{ copiedField === 'path' ? '已复制' : '复制' }}
            </VBtn>
          </div>
          <div class="ym-mono ym-detail-code">{{ selectedEvent.path || selectedEvent.name }}</div>
        </div>

        <div v-if="selectedEvent.message" class="ym-detail-box">
          <div class="ym-detail-box-head">
            <span>输出路径 / 详细说明</span>
            <VBtn size="x-small" variant="text" color="primary" @click="copyText('msg', selectedEvent.message)">
              {{ copiedField === 'msg' ? '已复制' : '复制' }}
            </VBtn>
          </div>
          <div class="ym-mono ym-detail-code">{{ selectedEvent.message }}</div>
        </div>

        <div v-if="selectedEvent.user_agent || selectedEvent.client_ip" class="ym-detail-box">
          <div class="ym-detail-box-head"><span>播放器客户端</span></div>
          <div class="ym-mono ym-detail-code">{{ selectedEvent.client_ip ? `${selectedEvent.client_ip} · ` : '' }}{{ selectedEvent.user_agent }}</div>
        </div>

        <div class="d-flex justify-end gap-2 pt-1">
          <VBtn
            v-if="selectedEvent.kind === 'generation' && isIssueOutcome(selectedEvent.outcome) && selectedEvent.rule_id"
            size="small"
            color="warning"
            variant="flat"
            @click="emit('retryEvent', selectedEvent)"
          >
            重新增量扫描该规则
          </VBtn>
          <VBtn size="small" color="default" variant="tonal" @click="emit('update:detailOpen', false)">关闭</VBtn>
        </div>
      </VCardText>
    </VCard>
  </VDialog>
</template>

<style lang="scss" scoped>
.ym-status-pill {
  display: inline-flex;
  align-items: center;
  padding: 0.125rem 0.5625rem;
  border-radius: 999px;
  font-size: var(--ym-text-xs, 0.75rem);
  font-weight: 600;
  white-space: nowrap;

  &.is-primary { background: var(--ym-primary-soft); color: var(--ym-primary); }
  &.is-ok { background: var(--ym-success-soft); color: var(--ym-success); }
  &.is-warn { background: var(--ym-warning-soft); color: var(--ym-warning); }
  &.is-err { background: var(--ym-danger-soft); color: var(--ym-danger); }
  &.is-muted { background: var(--ym-surface); color: var(--ym-ink-muted); }
}

.ym-detail-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 0.75rem; }
.ym-detail-kv {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
  padding: 0.625rem 0.75rem;
  border: 1px solid var(--ym-border);
  border-radius: 0.625rem;
  background: var(--ym-surface-2);

  span { color: var(--ym-ink-muted); font-size: var(--ym-text-xs, 0.75rem); }
  strong { color: var(--ym-ink); font-size: var(--ym-text-sm, 0.8125rem); }
}

.ym-detail-box { padding: 0.6875rem 0.8125rem; border: 1px solid var(--ym-border); border-radius: 0.625rem; background: var(--ym-bg-subtle); }
.ym-detail-box-head { display: flex; align-items: center; justify-content: space-between; margin-block-end: 0.25rem; color: var(--ym-ink-muted); font-size: var(--ym-text-xs, 0.75rem); font-weight: 600; }
.ym-detail-code { color: var(--ym-ink); font-size: var(--ym-text-sm, 0.8125rem); word-break: break-all; white-space: pre-wrap; line-height: 1.5; }
</style>

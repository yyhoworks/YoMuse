<script setup lang="ts">
import StrmLogDetailDialogs from './StrmLogDetailDialogs.vue'
import {
  formatAccountTitle,
  formatDateTime,
  formatDuration,
  formatRuleTitle,
  formatScanSummary,
  formatTime,
  isIssueOutcome,
  levelTag,
  modeText,
  outcomeMeta,
} from './strmLogFormat'
import type {
  CloudAccount,
  StrmActivityCounts,
  StrmActivityEvent,
  StrmJobRecord,
  StrmLogEntry,
  StrmRule,
} from './strmTypes'

export type StrmLogViewMode = 'generation' | 'playback' | 'live' | 'jobs'

export interface StrmLogQueryParams {
  kind: string
  outcome: string
  ruleId: string
  accountId: string
  q: string
  limit: number
  summary: boolean
}

const props = defineProps<{
  logs: StrmLogEntry[]
  activities: StrmActivityEvent[]
  activityTotal: number
  hasMore?: boolean
  activityCounts: StrmActivityCounts
  jobs: StrmJobRecord[]
  rules: StrmRule[]
  accounts: CloudAccount[]
  initialView?: StrmLogViewMode
  initialQuery?: StrmLogQueryParams
  runningJobId?: string
  loading?: boolean
}>()

const emit = defineEmits<{
  viewChange: [mode: StrmLogViewMode]
  query: [params: StrmLogQueryParams]
  clearLogs: []
  retryRule: [ruleId: string]
}>()

function resolveInitialOutcome(raw?: string): 'all' | 'created' | 'issues' {
  if (raw === 'created' || raw === 'issues') return raw
  return 'all'
}

const viewMode = ref<StrmLogViewMode>(props.initialView ?? (props.initialQuery?.kind === 'playback' ? 'playback' : 'generation'))
const outcomeFilter = ref<'all' | 'created' | 'issues'>(resolveInitialOutcome(props.initialQuery?.outcome))
const selectedRuleId = ref(props.initialQuery?.ruleId ?? '')
const selectedAccountId = ref(props.initialQuery?.accountId ?? '')
const playbackSummary = ref(props.initialQuery?.summary ?? true)
const keyword = ref(props.initialQuery?.q ?? '')
const pageLimit = ref(props.initialQuery?.limit ?? 100)
const autoFollow = ref(true)
const copied = ref(false)
const detailOpen = ref(false)
const selectedEvent = ref<StrmActivityEvent | null>(null)
const jobDetailOpen = ref(false)
const selectedJob = ref<StrmJobRecord | null>(null)
const logBoxRef = ref<HTMLElement | null>(null)
let searchTimer: ReturnType<typeof setTimeout> | null = null

const ruleNameMap = computed(() => {
  const m = new Map<string, string>()
  for (const r of props.rules) m.set(r.id, r.name)
  return m
})

const accountNameMap = computed(() => {
  const m = new Map<string, string>()
  for (const a of props.accounts) m.set(a.id, a.name)
  return m
})

const filteredLiveLogs = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return props.logs.filter(item => {
    if (selectedRuleId.value && item.rule_id !== selectedRuleId.value) return false
    if (outcomeFilter.value === 'created' && item.level !== 'success') return false
    if (outcomeFilter.value === 'issues' && item.level !== 'warn' && item.level !== 'error') return false
    if (!kw) return true
    return `${item.rule_name || ''} ${item.message}`.toLowerCase().includes(kw)
  })
})

function triggerQuery(resetLimit = false) {
  if (resetLimit) pageLimit.value = 100
  emit('query', {
    kind: viewMode.value === 'playback' ? 'playback' : 'generation',
    outcome: outcomeFilter.value,
    ruleId: viewMode.value === 'generation' ? selectedRuleId.value : '',
    accountId: selectedAccountId.value,
    q: keyword.value.trim(),
    limit: pageLimit.value,
    summary: playbackSummary.value,
  })
}

watch(viewMode, mode => {
  emit('viewChange', mode)
  if (mode === 'generation' || mode === 'playback') {
    if (mode === 'playback' && outcomeFilter.value === 'created') outcomeFilter.value = 'all'
    triggerQuery(true)
  }
})

watch([outcomeFilter, selectedRuleId, selectedAccountId, playbackSummary], () => {
  if (viewMode.value === 'generation' || viewMode.value === 'playback') triggerQuery(true)
})

watch(keyword, () => {
  if (viewMode.value !== 'generation' && viewMode.value !== 'playback') return
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = setTimeout(() => triggerQuery(true), 260)
})

watch(
  () => props.logs.length,
  async () => {
    if (!autoFollow.value || viewMode.value !== 'live') return
    await nextTick()
    if (logBoxRef.value) logBoxRef.value.scrollTop = logBoxRef.value.scrollHeight
  },
)

onBeforeUnmount(() => {
  if (searchTimer) clearTimeout(searchTimer)
})

function openDetail(ev: StrmActivityEvent) {
  selectedEvent.value = ev
  detailOpen.value = true
}

function openJobDetail(job: StrmJobRecord) {
  selectedJob.value = job
  jobDetailOpen.value = true
}

function jumpToJobRuleLogs(ruleId: string) {
  jobDetailOpen.value = false
  selectedRuleId.value = ruleNameMap.value.has(ruleId) ? ruleId : ''
  viewMode.value = 'generation'
}

function retryFromEvent(ev: StrmActivityEvent) {
  if (!ev.rule_id) return
  detailOpen.value = false
  emit('retryRule', ev.rule_id)
}

function loadMore() {
  pageLimit.value = Math.min(500, pageLimit.value + 100)
  triggerQuery(false)
}

async function copyVisibleLogs() {
  if (filteredLiveLogs.value.length === 0) return
  const text = filteredLiveLogs.value
    .map(item => `[${formatTime(item.time)}] [${levelTag(item.level)}] ${item.rule_name ? `[${item.rule_name}] ` : ''}${item.message}`)
    .join('\n')
  try {
    await navigator.clipboard.writeText(text)
    copied.value = true
    setTimeout(() => { copied.value = false }, 1800)
  } catch {
    copied.value = false
  }
}
</script>

<template>
  <div class="ym-logs-wrap">
    <div class="ym-log-panel">
      <div class="ym-log-toolbar">
        <div class="ym-sub-seg" role="tablist" aria-label="日志分类切换">
          <button type="button" class="ym-sub-btn tabular-nums" :class="{ 'is-active': viewMode === 'generation' }" @click="viewMode = 'generation'">
            生成日志 ({{ activityCounts.generation }})
          </button>
          <button type="button" class="ym-sub-btn tabular-nums" :class="{ 'is-active': viewMode === 'playback' }" @click="viewMode = 'playback'">
            302 播放 ({{ activityCounts.playback }})
          </button>
          <button type="button" class="ym-sub-btn tabular-nums" :class="{ 'is-active': viewMode === 'live' }" @click="viewMode = 'live'">
            <span v-if="runningJobId" class="ym-live-dot" />
            实时终端 ({{ logs.length }})
          </button>
          <button type="button" class="ym-sub-btn tabular-nums" :class="{ 'is-active': viewMode === 'jobs' }" @click="viewMode = 'jobs'">
            任务历史 ({{ jobs.length }})
          </button>
        </div>

        <div class="d-flex align-center gap-2 flex-wrap">
          <select v-if="viewMode === 'generation' && rules.length > 0" v-model="selectedRuleId" class="ym-log-select" aria-label="按规则筛选">
            <option value="">全部规则</option>
            <option v-for="r in rules" :key="r.id" :value="r.id">{{ r.name }}</option>
          </select>

          <select v-if="(viewMode === 'generation' || viewMode === 'playback') && accounts.length > 0" v-model="selectedAccountId" class="ym-log-select" aria-label="按网盘筛选">
            <option value="">全部网盘</option>
            <option v-for="a in accounts" :key="a.id" :value="a.id">{{ a.name }}</option>
          </select>

          <div v-if="viewMode !== 'jobs'" class="ym-level-group">
            <button type="button" class="ym-level-btn" :class="{ 'is-active': outcomeFilter === 'all' }" @click="outcomeFilter = 'all'">全部</button>
            <button v-if="viewMode !== 'playback'" type="button" class="ym-level-btn" :class="{ 'is-active': outcomeFilter === 'created' }" @click="outcomeFilter = 'created'">仅新增</button>
            <button type="button" class="ym-level-btn" :class="{ 'is-active': outcomeFilter === 'issues' }" @click="outcomeFilter = 'issues'">仅异常</button>
          </div>

          <VBtn
            v-if="viewMode === 'playback'"
            size="small"
            :variant="playbackSummary ? 'tonal' : 'text'"
            :color="playbackSummary ? 'primary' : 'default'"
            @click="playbackSummary = !playbackSummary"
          >
            {{ playbackSummary ? '已聚合连播' : '逐请求展开' }}
          </VBtn>

          <input
            v-if="viewMode !== 'jobs'"
            v-model="keyword"
            type="search"
            class="ym-log-search"
            placeholder="搜索片名 / 路径 / 错误..."
            aria-label="搜索 STRM 日志"
          >

          <template v-if="viewMode === 'live'">
            <VBtn size="small" :variant="autoFollow ? 'tonal' : 'text'" :color="autoFollow ? 'primary' : 'default'" @click="autoFollow = !autoFollow">
              {{ autoFollow ? '跟随底部' : '暂停滚动' }}
            </VBtn>
            <VBtn size="small" color="default" variant="text" :disabled="filteredLiveLogs.length === 0" @click="copyVisibleLogs">{{ copied ? '已复制' : '复制' }}</VBtn>
            <VBtn size="small" variant="text" color="warning" :disabled="logs.length === 0" @click="emit('clearLogs')">清空</VBtn>
          </template>

          <VBtn icon="mdi-refresh" size="small" color="default" variant="text" :loading="loading" aria-label="刷新日志" @click="triggerQuery(false)" />
        </div>
      </div>

      <!-- View 1 & 2: Persisted Generation / Playback Activity Table -->
      <div v-if="viewMode === 'generation' || viewMode === 'playback'" class="ym-history-scroll">
        <table v-if="activities.length > 0" class="ym-history-table">
          <thead>
            <tr>
              <th style="inline-size: 13%;">时间</th>
              <th style="inline-size: 11%;">状态</th>
              <th style="inline-size: 15%;">{{ viewMode === 'playback' ? '网盘 / 聚合' : '规则 / 网盘' }}</th>
              <th style="inline-size: 35%;">媒体文件 / 路径（点击行看详情）</th>
              <th style="inline-size: 26%;">{{ viewMode === 'playback' ? '耗时 / 客户端' : '输出 / 说明' }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="ev in activities" :key="ev.id" class="is-clickable" @click="openDetail(ev)">
              <td class="ym-mono tabular-nums">{{ formatDateTime(ev.time) }}</td>
              <td>
                <span class="ym-status-pill" :class="outcomeMeta(ev.outcome).cls">{{ outcomeMeta(ev.outcome).label }}</span>
              </td>
              <td>
                <div class="ym-job-rule text-truncate">
                  {{ viewMode === 'playback' ? formatAccountTitle(accountNameMap, ev.account_id, ev.account_name) : formatRuleTitle(ruleNameMap, ev.rule_id, ev.rule_name) }}
                </div>
                <div class="ym-job-acc">
                  <span v-if="viewMode !== 'playback'">{{ formatAccountTitle(accountNameMap, ev.account_id, ev.account_name) }}</span>
                  <span v-if="ev.request_count && ev.request_count > 1" class="ym-cache-tag tabular-nums">
                    请求 {{ ev.request_count }} 次 · 缓存 {{ ev.cache_hits || 0 }}
                  </span>
                  <span v-else-if="ev.cache_hit" class="ym-cache-tag">缓存命中</span>
                </div>
              </td>
              <td class="ym-mono">
                <div class="ym-cell-main" :title="ev.name || ev.path">{{ ev.name || ev.path || '-' }}</div>
                <div v-if="ev.path && ev.path !== ev.name" class="ym-cell-sub" :title="ev.path">{{ ev.path }}</div>
              </td>
              <td class="ym-mono">
                <div class="d-flex align-center justify-space-between gap-2">
                  <div class="min-width-0 flex-grow-1">
                    <div v-if="viewMode === 'playback'" class="ym-cell-main tabular-nums">
                      <span v-if="ev.http_status">HTTP {{ ev.http_status }}</span>
                      <span v-if="ev.millis"> · {{ ev.millis }} ms</span>
                      <span v-if="!ev.http_status && !ev.millis">{{ ev.message || '-' }}</span>
                    </div>
                    <div v-else class="ym-cell-main" :title="ev.message">{{ ev.message || '-' }}</div>
                    <div v-if="viewMode === 'playback' && (ev.user_agent || ev.client_ip)" class="ym-cell-sub" :title="ev.user_agent">
                      {{ ev.client_ip ? `${ev.client_ip} · ` : '' }}{{ ev.user_agent }}
                    </div>
                  </div>
                  <VBtn
                    v-if="viewMode === 'generation' && isIssueOutcome(ev.outcome) && ev.rule_id"
                    size="small"
                    color="warning"
                    variant="tonal"
                    @click.stop="retryFromEvent(ev)"
                  >
                    重试
                  </VBtn>
                </div>
              </td>
            </tr>
          </tbody>
        </table>

        <div v-else class="ym-log-empty">
          {{ viewMode === 'generation' ? '暂无持久化生成日志。执行一次生成或导入 YoLink 日志后将自动展示在此。' : '暂无 302 播放记录。通过 Emby / 播放器打开 STRM 影片后将自动记录在此。' }}
        </div>

        <div v-if="activities.length > 0 && hasMore && pageLimit < 500" class="ym-load-more">
          <VBtn size="small" variant="tonal" :loading="loading" @click="loadMore">
            加载更多（已显示 {{ activities.length }} 条 · 原始共 {{ activityTotal.toLocaleString() }} 条）
          </VBtn>
        </div>
      </div>

      <!-- View 3: Live Generation Terminal -->
      <div v-else-if="viewMode === 'live'" ref="logBoxRef" class="ym-log-console ym-mono">
        <div v-if="filteredLiveLogs.length === 0" class="ym-log-empty">
          {{ logs.length === 0 ? '暂无本次启动后的实时扫描输出。触发增量 / 全量 / 定向目录生成后，扫描进度将实时滚动输出在此。' : '当前筛选条件下无匹配日志。' }}
        </div>
        <div v-for="entry in filteredLiveLogs" :key="entry.seq" class="ym-log-line">
          <span class="ym-log-time tabular-nums">{{ formatTime(entry.time) }}</span>
          <span class="ym-log-lvl" :class="`is-${entry.level}`">{{ levelTag(entry.level) }}</span>
          <span v-if="entry.rule_name" class="ym-log-rule">{{ entry.rule_name }}</span>
          <span class="ym-log-msg">{{ entry.message }}</span>
        </div>
      </div>

      <!-- View 4: Job History -->
      <div v-else class="ym-history-scroll">
        <table v-if="jobs.length > 0" class="ym-history-table">
          <thead>
            <tr>
              <th style="inline-size: 13%;">开始时间</th>
              <th style="inline-size: 15%;">规则 / 网盘</th>
              <th style="inline-size: 9%;">方式</th>
              <th style="inline-size: 10%;">结果</th>
              <th style="inline-size: 22%;">扫描与文件变动</th>
              <th style="inline-size: 9%;">耗时</th>
              <th style="inline-size: 22%;">说明（点击行看全文）</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="job in jobs" :key="job.id" class="is-clickable" @click="openJobDetail(job)">
              <td class="ym-mono tabular-nums">{{ formatDateTime(job.started_at * 1000) }}</td>
              <td>
                <div class="ym-job-rule">{{ formatRuleTitle(ruleNameMap, job.rule_id) }}</div>
                <div class="ym-job-acc">{{ formatAccountTitle(accountNameMap, job.account_id) }}</div>
              </td>
              <td><span class="ym-mode-pill">{{ modeText(job) }}</span></td>
              <td><span class="ym-status-pill" :class="outcomeMeta(job.status).cls">{{ outcomeMeta(job.status).label }}</span></td>
              <td class="tabular-nums">
                <div class="ym-cell-main">{{ formatScanSummary(job) }}</div>
                <div class="ym-job-counts">
                  <span v-if="job.created > 0" class="is-ok">新增 {{ job.created }}</span>
                  <span v-if="job.updated > 0" class="is-primary">更新 {{ job.updated }}</span>
                  <span v-if="job.created === 0 && job.updated === 0 && job.errors === 0">无新增</span>
                  <span>跳过 {{ job.skipped }}</span>
                  <span v-if="job.subtitles > 0">字幕 {{ job.subtitles }}</span>
                  <span v-if="job.errors > 0" class="is-err">失败 {{ job.errors }}</span>
                </div>
              </td>
              <td class="ym-mono tabular-nums">{{ formatDuration(job) }}</td>
              <td class="ym-cell-main" :title="job.message">{{ job.message || '-' }}</td>
            </tr>
          </tbody>
        </table>
        <div v-else class="ym-log-empty">暂无 STRM 任务历史记录</div>
      </div>
    </div>

    <StrmLogDetailDialogs
      v-model:detail-open="detailOpen"
      v-model:job-detail-open="jobDetailOpen"
      :selected-event="selectedEvent"
      :selected-job="selectedJob"
      :rule-name-map="ruleNameMap"
      :account-name-map="accountNameMap"
      @jump-rule-logs="jumpToJobRuleLogs"
      @retry-event="retryFromEvent"
    />
  </div>
</template>

<style lang="scss" scoped>
.ym-logs-wrap { display: flex; flex-direction: column; gap: 1rem; }
.ym-log-panel { border: 1px solid var(--ym-border); border-radius: var(--ym-radius-card, 14px); background: var(--ym-surface-2); overflow: hidden; }
.ym-log-toolbar { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 0.75rem; padding: 0.875rem 1.125rem; border-block-end: 1px solid var(--ym-border); }

.ym-sub-seg,
.ym-level-group { display: inline-flex; align-items: center; gap: 0.25rem; padding: 0.2rem; border: 1px solid var(--ym-border); border-radius: 0.5625rem; background: var(--ym-surface); }

.ym-sub-btn,
.ym-level-btn {
  display: inline-flex; align-items: center; gap: 0.375rem;
  padding: 0.3125rem 0.75rem; border: none; border-radius: 0.4375rem;
  background: transparent; color: var(--ym-ink-muted); font-size: var(--ym-text-sm, 0.8125rem); font-weight: 600; cursor: pointer;
  &.is-active { background: var(--ym-primary-soft); color: var(--ym-primary); }
}

.ym-level-btn { padding: 0.25rem 0.625rem; font-size: var(--ym-text-xs, 0.75rem); }
.ym-live-dot { inline-size: 0.4375rem; block-size: 0.4375rem; border-radius: 999px; background: var(--ym-success); }

.ym-log-select,
.ym-log-search {
  padding: 0.35rem 0.65rem; border: 1px solid var(--ym-border-strong); border-radius: 0.5rem;
  background: var(--ym-surface); color: var(--ym-ink); font-size: var(--ym-text-sm, 0.8125rem);
}

.ym-log-search { inline-size: 13rem; &::placeholder { color: var(--ym-ink-muted); } }
.ym-log-console { max-block-size: 28rem; min-block-size: 14rem; overflow-y: auto; padding: 0.875rem 1.125rem; background: var(--ym-bg-subtle); font-size: var(--ym-text-sm, 0.8125rem); line-height: 1.65; }
.ym-log-empty { padding: 2.75rem 1rem; color: var(--ym-ink-muted); font-size: var(--ym-text-base, 0.875rem); text-align: center; }
.ym-log-line { display: flex; align-items: baseline; gap: 0.5rem; padding-block: 0.125rem; word-break: break-all; }
.ym-log-time { flex-shrink: 0; color: var(--ym-ink-muted); font-size: var(--ym-text-xs, 0.75rem); }
.ym-log-msg { color: var(--ym-ink); }

.ym-log-lvl {
  flex-shrink: 0; min-inline-size: 2.6rem; padding: 0 0.375rem; border-radius: 0.25rem; font-size: var(--ym-text-xs, 0.75rem); font-weight: 700; text-align: center;
  &.is-info { background: var(--ym-surface-2); color: var(--ym-ink-secondary); }
  &.is-success { background: var(--ym-success-soft); color: var(--ym-success); }
  &.is-warn { background: var(--ym-warning-soft); color: var(--ym-warning); }
  &.is-error { background: var(--ym-danger-soft); color: var(--ym-danger); }
}

.ym-log-rule { flex-shrink: 0; padding: 0 0.4375rem; border-radius: 0.25rem; background: var(--ym-primary-soft); color: var(--ym-primary); font-size: var(--ym-text-xs, 0.75rem); font-weight: 600; }
.ym-history-scroll { overflow-x: auto; }

.ym-history-table {
  inline-size: 100%; min-inline-size: 52rem; border-collapse: collapse; table-layout: fixed;
  th { padding: 0.75rem 1rem; border-block-end: 1px solid var(--ym-border); background: var(--ym-bg-subtle); color: var(--ym-ink-muted); font-size: var(--ym-text-xs, 0.75rem); font-weight: 600; text-align: start; }
  td { padding: 0.8125rem 1rem; border-block-end: 1px solid var(--ym-border); color: var(--ym-ink-secondary); font-size: var(--ym-text-sm, 0.8125rem); vertical-align: middle; }
  tbody tr.is-clickable { cursor: pointer; }
  tbody tr:hover { background: var(--ym-surface-hover); }
  tbody tr:last-child td { border-block-end: none; }
}

.ym-job-rule { color: var(--ym-ink); font-weight: 650; }
.ym-job-acc { display: flex; align-items: center; flex-wrap: wrap; gap: 0.375rem; color: var(--ym-ink-muted); font-size: var(--ym-text-xs, 0.75rem); }
.ym-cell-main { overflow: hidden; color: var(--ym-ink); text-overflow: ellipsis; white-space: nowrap; }
.ym-cell-sub { overflow: hidden; margin-block-start: 0.125rem; color: var(--ym-ink-muted); font-size: var(--ym-text-xs, 0.75rem); text-overflow: ellipsis; white-space: nowrap; }
.ym-cache-tag { padding: 0 0.4375rem; border-radius: 999px; background: var(--ym-primary-soft); color: var(--ym-primary); font-size: var(--ym-text-xs, 0.75rem); }

.ym-mode-pill,
.ym-status-pill { display: inline-flex; align-items: center; padding: 0.125rem 0.5625rem; border-radius: 999px; font-size: var(--ym-text-xs, 0.75rem); font-weight: 600; white-space: nowrap; }
.ym-mode-pill { border: 1px solid var(--ym-border); background: var(--ym-surface); color: var(--ym-ink-secondary); }
.ym-status-pill {
  &.is-primary { background: var(--ym-primary-soft); color: var(--ym-primary); }
  &.is-ok { background: var(--ym-success-soft); color: var(--ym-success); }
  &.is-warn { background: var(--ym-warning-soft); color: var(--ym-warning); }
  &.is-err { background: var(--ym-danger-soft); color: var(--ym-danger); }
  &.is-muted { background: var(--ym-surface); color: var(--ym-ink-muted); }
}

.ym-job-counts {
  display: flex; flex-wrap: wrap; gap: 0.5rem; margin-block-start: 0.1875rem; color: var(--ym-ink-muted); font-size: var(--ym-text-xs, 0.75rem);
  .is-ok { color: var(--ym-success); font-weight: 650; }
  .is-primary { color: var(--ym-primary); font-weight: 650; }
  .is-err { color: var(--ym-danger); font-weight: 650; }
}

.ym-load-more { display: flex; justify-content: center; padding: 0.875rem 1rem; border-block-start: 1px solid var(--ym-border); }
</style>

<script setup lang="ts">
import SwissPulseLoader from '@/components/brand/SwissPulseLoader.vue'

export interface PipelineStepRow {
  id: string
  title: string
  statusText: string
  tone: 'success' | 'primary' | 'danger' | 'muted'
  steps: Array<'done' | 'active' | 'error' | 'idle'>
}

export interface CloudChannelRow {
  id: string
  name: string
  provider: string
  modeText: string
  disabled: boolean
  tone: 'success' | 'primary' | 'warning'
}

export interface SchedulerJobRow {
  id: string
  name: string
  status: string
  lastRun: string
}

defineProps<{
  pipelineRows: PipelineStepRow[]
  cloudRows: CloudChannelRow[]
  jobs: SchedulerJobRow[]
  dlSpeedText: string
  ulSpeedText: string
  freeSpaceText: string
  actionBusy: string
}>()

const emit = defineEmits<{
  triggerAutoTransfer: []
  triggerRssMatch: []
  triggerStrmIncremental: []
  runJob: [jobId: string]
}>()

function providerLabel(provider: string) {
  const map: Record<string, string> = {
    '115': '115 网盘',
    '139': '移动云盘',
    '139old': '移动云盘',
    'ali': '阿里云盘 OpenAPI',
    'quark': '夸克网页',
    'quarktv': '夸克 TV',
  }
  return map[provider] || provider.toUpperCase()
}
</script>

<template>
  <section class="ym-split-widgets">
    <!-- Left: End-to-End 4-Step Automation Pipeline -->
    <div class="ym-widget-box">
      <div class="ym-widget-head">
        <div>
          <h2 class="ym-widget-title">端到端自动化流水线</h2>
          <div class="ym-widget-legend ym-mono">订阅 → 刮削 → 整理 → STRM</div>
        </div>
        <div class="ym-pipe-actions">
          <button
            type="button"
            class="ym-mini-btn"
            :disabled="actionBusy === 'rss'"
            @click="emit('triggerRssMatch')"
          >
            <SwissPulseLoader v-if="actionBusy === 'rss'" :size="12" inline />
            <span>RSS 匹配</span>
          </button>
          <button
            type="button"
            class="ym-mini-btn"
            :disabled="actionBusy === 'transfer'"
            @click="emit('triggerAutoTransfer')"
          >
            <SwissPulseLoader v-if="actionBusy === 'transfer'" :size="12" inline />
            <span>完工整理</span>
          </button>
          <button
            type="button"
            class="ym-mini-btn is-primary"
            :disabled="actionBusy === 'strm'"
            @click="emit('triggerStrmIncremental')"
          >
            <SwissPulseLoader v-if="actionBusy === 'strm'" :size="12" inline />
            <span>增量 STRM</span>
          </button>
        </div>
      </div>

      <div v-if="pipelineRows.length > 0" class="ym-pipe-list">
        <div v-for="row in pipelineRows" :key="row.id" class="ym-pipe-item">
          <div class="ym-pipe-top">
            <span class="ym-pipe-name" :title="row.title">{{ row.title }}</span>
            <span class="ym-pipe-status ym-mono tabular-nums" :class="`is-${row.tone}`">
              {{ row.statusText }}
            </span>
          </div>
          <div class="ym-pipe-steps">
            <span
              v-for="(state, idx) in row.steps"
              :key="idx"
              class="ym-pipe-seg"
              :class="`is-${state}`"
            />
          </div>
        </div>
      </div>

      <div v-else class="ym-widget-empty">
        流水线当前空闲 · qBittorrent 完工与 RSS 命中后将自动推进 4 步处理链路。
      </div>
    </div>

    <!-- Right: Cloud 302 Channels + Speed / Scheduler -->
    <div class="ym-widget-box">
      <div class="ym-widget-head">
        <h2 class="ym-widget-title">多网盘直连与 302 通道</h2>
        <span
          class="ym-health-badge"
          :class="cloudRows.some(c => !c.disabled) ? 'is-ok' : 'is-muted'"
        >
          {{ cloudRows.some(c => !c.disabled) ? `${cloudRows.filter(c => !c.disabled).length} 通道就绪` : '未配置通道' }}
        </span>
      </div>

      <div v-if="cloudRows.length > 0" class="ym-cloud-list">
        <RouterLink v-for="ch in cloudRows" :key="ch.id" to="/strm" class="ym-cloud-row">
          <span class="ym-cloud-name">
            <span class="ym-status-dot" :class="`is-${ch.tone}`" />
            <span>{{ ch.name || providerLabel(ch.provider) }}</span>
            <span class="ym-cloud-provider ym-mono">{{ providerLabel(ch.provider) }}</span>
          </span>
          <span class="ym-cloud-mode ym-mono">{{ ch.modeText }}</span>
        </RouterLink>
      </div>
      <div v-else class="ym-widget-empty">
        暂未配置网盘账号 · <RouterLink to="/strm" class="ym-inline-link">前往 STRM 与播放接入</RouterLink>
      </div>

      <div class="ym-substrip">
        <div class="ym-substrip-head">
          <span class="ym-substrip-label">传输与后台调度</span>
          <span class="ym-mono tabular-nums ym-speed-readout">
            ↓ {{ dlSpeedText }} · ↑ {{ ulSpeedText }} · 余 {{ freeSpaceText }}
          </span>
        </div>
        <div v-if="jobs.length > 0" class="ym-jobs-grid">
          <div v-for="job in jobs" :key="job.id" class="ym-job-chip">
            <span class="ym-job-name">{{ job.name }}</span>
            <span class="ym-job-time ym-mono tabular-nums">{{ job.status === 'running' ? '运行中' : job.lastRun || '就绪' }}</span>
            <button type="button" class="ym-job-run" title="立即执行" @click="emit('runJob', job.id)">
              <VIcon icon="mdi-play" size="13" />
            </button>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

<style lang="scss" scoped>
.ym-split-widgets {
  display: grid;
  grid-template-columns: 1.25fr 1fr;
  gap: 14px;
}

.ym-widget-box {
  display: flex;
  flex-direction: column;
  padding: 16px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card, 14px);
  background: var(--ym-surface);
}

.ym-widget-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-block-end: 14px;
}

.ym-widget-title {
  margin: 0;
  color: var(--ym-ink);
  font-size: 13.5px;
  font-weight: 700;
}

.ym-widget-legend {
  margin-block-start: 2px;
  color: var(--ym-ink-muted);
  font-size: 11px;
}

.ym-pipe-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.ym-mini-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 10px;
  border: 1px solid var(--ym-border);
  border-radius: 8px;
  background: var(--ym-surface-2);
  color: var(--ym-ink-secondary);
  cursor: pointer;
  font-size: 11.5px;
  font-weight: 600;
  transition:
    border-color var(--ym-duration) var(--ym-ease),
    opacity var(--ym-duration) var(--ym-ease);

  &:hover:not(:disabled) {
    border-color: var(--ym-border-strong);
    color: var(--ym-ink);
  }

  &.is-primary {
    border-color: transparent;
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
  }

  &:disabled {
    cursor: default;
    opacity: 0.65;
  }
}

.ym-pipe-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.ym-pipe-item {
  padding: 10px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-surface-2);
}

.ym-pipe-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  font-size: 12px;
}

.ym-pipe-name {
  overflow: hidden;
  color: var(--ym-ink);
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-pipe-status {
  flex-shrink: 0;
  font-size: 11px;
  font-weight: 600;

  &.is-success {
    color: var(--ym-success);
  }

  &.is-primary {
    color: var(--ym-primary);
  }

  &.is-danger {
    color: var(--ym-danger);
  }

  &.is-muted {
    color: var(--ym-ink-muted);
  }
}

.ym-pipe-steps {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 4px;
  margin-block-start: 8px;
}

.ym-pipe-seg {
  block-size: 4px;
  border-radius: 2px;
  background: var(--ym-border-strong);

  &.is-done {
    background: var(--ym-success);
  }

  &.is-active {
    background: var(--ym-primary);
  }

  &.is-error {
    background: var(--ym-danger);
  }
}

.ym-health-badge {
  padding: 2px 9px;
  border-radius: 999px;
  font-family: var(--font-mono);
  font-size: 11px;
  font-weight: 650;

  &.is-ok {
    background: var(--ym-success-soft);
    color: var(--ym-success);
  }

  &.is-muted {
    background: var(--ym-surface-2);
    color: var(--ym-ink-muted);
  }
}

.ym-cloud-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ym-cloud-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 9px 11px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-surface-2);
  color: var(--ym-ink);
  font-size: 12px;
  text-decoration: none;

  &:hover {
    border-color: var(--ym-border-strong);
  }
}

.ym-cloud-name {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-weight: 600;
}

.ym-cloud-provider {
  color: var(--ym-ink-muted);
  font-size: 10.5px;
}

.ym-cloud-mode {
  color: var(--ym-ink-muted);
  font-size: 11px;
}

.ym-status-dot {
  inline-size: 7px;
  block-size: 7px;
  border-radius: 999px;

  &.is-success {
    background: var(--ym-success);
  }

  &.is-primary {
    background: var(--ym-primary);
  }

  &.is-warning {
    background: var(--ym-warning);
  }
}

.ym-substrip {
  margin-block-start: auto;
  padding-block-start: 14px;
}

.ym-substrip-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-block-start: 12px;
  border-block-start: 1px solid var(--ym-border);
  margin-block-end: 8px;
}

.ym-substrip-label {
  color: var(--ym-ink-muted);
  font-size: 11px;
  font-weight: 650;
}

.ym-speed-readout {
  color: var(--ym-ink-secondary);
  font-size: 11px;
}

.ym-jobs-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 6px;
}

.ym-job-chip {
  display: flex;
  align-items: center;
  gap: 6px;
  min-inline-size: 0;
  padding: 6px 8px;
  border: 1px solid var(--ym-border);
  border-radius: 8px;
  background: var(--ym-bg-subtle);
  font-size: 11px;
}

.ym-job-name {
  flex: 1 1 auto;
  min-inline-size: 0;
  overflow: hidden;
  color: var(--ym-ink-secondary);
  font-weight: 550;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-job-time {
  flex-shrink: 0;
  margin-inline-start: auto;
  color: var(--ym-ink-muted);
  font-size: 10.5px;
  white-space: nowrap;
}

.ym-job-run {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 2px;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: var(--ym-primary);
  cursor: pointer;

  &:hover {
    background: var(--ym-primary-soft);
  }
}

.ym-widget-empty {
  padding: 18px 12px;
  border: 1px dashed var(--ym-border-strong);
  border-radius: 10px;
  color: var(--ym-ink-muted);
  font-size: 12px;
  text-align: center;
}

.ym-inline-link {
  color: var(--ym-primary);
  font-weight: 600;
  text-decoration: none;
}

@media (max-width: 1024px) {
  .ym-split-widgets {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 600px) {
  .ym-jobs-grid {
    grid-template-columns: 1fr;
  }
}
</style>

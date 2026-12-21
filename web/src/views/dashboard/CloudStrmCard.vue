<script setup lang="ts">
import { formatFileSize } from '@/@core/utils/formatters'
import { useDashboardCloudOverview } from './useDashboardCloudOverview'

const props = withDefaults(defineProps<{ allowRefresh?: boolean }>(), { allowRefresh: true })

const {
  drives,
  selectedCloudId,
  activeScope,
  cacheMetrics,
  onlineCount,
  pendingDelete,
  loadFailed,
  selectCloud,
  refresh,
} = useDashboardCloudOverview(() => props.allowRefresh)
</script>

<template>
  <VCard class="ym-strm-card dashboard-grid-fill">
    <VCardItem class="pb-1">
      <VCardTitle class="d-flex align-center justify-space-between gap-2">
        <span class="text-h6 font-weight-semibold">网盘空间与 302</span>
        <VBtn size="small" variant="text" color="primary" to="/strm" class="tabular-nums">
          STRM {{ activeScope.strmCount.toLocaleString() }} · {{ cacheMetrics.hitRateText }} →
        </VBtn>
      </VCardTitle>
    </VCardItem>

    <VCardText class="ym-strm-body">
      <template v-if="drives.length > 0">
        <!-- Multi-Cloud Selector Chips (Zero Nested Cards, Zero Hidden Drives) -->
        <div class="ym-cloud-chips" role="group" aria-label="网盘筛选">
          <button
            v-if="drives.length > 1"
            type="button"
            class="ym-cloud-chip tabular-nums"
            :class="{ 'is-active': selectedCloudId === 'all' }"
            :aria-pressed="selectedCloudId === 'all'"
            @click="selectCloud('all')"
          >
            全部 ({{ drives.length }})
          </button>
          <button
            v-for="drive in drives"
            :key="drive.id"
            type="button"
            class="ym-cloud-chip"
            :class="{ 'is-active': selectedCloudId === drive.id }"
            :aria-pressed="selectedCloudId === drive.id"
            @click="selectCloud(drive.id)"
          >
            <i class="ym-strm-dot" :class="{ 'ym-strm-dot--on': drive.online }" />
            <span class="ym-cloud-chip-label">{{ drive.label }}</span>
          </button>
        </div>

        <!-- Zero-Bar Pure Typographic Readout -->
        <div class="ym-cloud-readout tabular-nums">
          <div class="ym-cloud-readout-copy">
            <div v-if="activeScope.hasQuota" class="ym-cloud-main">
              <strong :class="{ 'is-warn': activeScope.tone === 'danger' || activeScope.tone === 'warn' }">
                {{ formatFileSize(activeScope.free) }}
              </strong>
              <span>可用</span>
            </div>
            <div v-else class="ym-cloud-main">
              <strong>302</strong>
              <span>直连就绪</span>
            </div>
            <div class="ym-cloud-sub">
              <template v-if="activeScope.hasQuota">
                总计 {{ formatFileSize(activeScope.total) }} · 已用 {{ formatFileSize(activeScope.used) }}
              </template>
              <template v-else>
                {{ activeScope.online ? '通道在线' : '已停用' }} · {{ activeScope.ruleCount }} 条同步规则
              </template>
            </div>
          </div>

          <span v-if="activeScope.hasQuota" class="ym-pct-pill" :class="`ym-pct-pill--${activeScope.tone}`">
            {{ activeScope.percent }}%
          </span>
          <span v-else class="ym-pct-pill ym-pct-pill--muted">
            {{ activeScope.online ? '在线' : '停用' }}
          </span>
        </div>
      </template>

      <div v-else-if="loadFailed" class="ym-strm-empty">
        <span>网盘与 302 状态拉取失败</span>
        <VBtn size="x-small" variant="tonal" color="primary" class="mt-2" @click="refresh(true)">重试</VBtn>
      </div>

      <div v-else class="ym-strm-empty">
        暂未配置网盘账号，前往工作台接入 115 / 移动 / 夸克 / 阿里网盘。
      </div>

      <div class="ym-strm-footer tabular-nums">
        <span>通道 {{ onlineCount }} / {{ drives.length }} 在线</span>
        <VBtn
          v-if="loadFailed && drives.length > 0"
          size="x-small"
          variant="text"
          color="warning"
          class="px-1"
          @click="refresh(true)"
        >
          刷新失败 · 重试
        </VBtn>
        <span v-else :class="{ 'ym-strm-pending--warn': pendingDelete > 0 }">待删 {{ pendingDelete }}</span>
      </div>
    </VCardText>
  </VCard>
</template>

<style lang="scss" scoped>
.ym-strm-card {
  display: flex;
  flex-direction: column;
  block-size: 100%;
  min-block-size: 11rem;
}

.ym-strm-body {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  justify-content: space-between;
  gap: 0.5rem;
  padding-block: 0.375rem 0.875rem;
}

.ym-cloud-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.ym-cloud-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  max-inline-size: 100%;
  padding: 3px 9px;
  border: 1px solid var(--ym-border);
  border-radius: 999px;
  background: var(--ym-surface-2);
  color: var(--ym-ink-secondary);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 560;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ym-border-strong);
    color: var(--ym-ink);
  }

  &:focus-visible {
    outline: 2px solid var(--ym-primary);
    outline-offset: 2px;
  }

  &.is-active {
    border-color: color-mix(in srgb, var(--ym-primary) 48%, var(--ym-border));
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
  }
}

.ym-cloud-chip-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-cloud-readout {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 10px;
  padding-block: 2px;
  min-inline-size: 0;
}

.ym-cloud-readout-copy {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-inline-size: 0;
}

.ym-cloud-main {
  display: flex;
  align-items: baseline;
  gap: 0.375rem;

  strong {
    color: var(--ym-ink);
    font-size: clamp(1.45rem, 1.75vw, 1.8rem);
    font-weight: 760;
    letter-spacing: -0.025em;
    line-height: 1.12;

    &.is-warn {
      color: var(--ym-warning);
    }
  }

  span {
    color: var(--ym-ink-muted);
    font-size: var(--ym-text-xs, 12px);
  }
}

.ym-cloud-sub {
  overflow: hidden;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-pct-pill {
  flex-shrink: 0;
  padding: 2.5px 8px;
  border-radius: 999px;
  font-size: var(--ym-text-xs, 12px);
  font-weight: 700;

  &--primary {
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
  }

  &--warn {
    background: color-mix(in srgb, var(--ym-warning) 16%, transparent);
    color: var(--ym-warning);
  }

  &--danger {
    background: color-mix(in srgb, var(--ym-danger) 16%, transparent);
    color: var(--ym-danger);
  }

  &--muted {
    background: var(--ym-surface-2);
    color: var(--ym-ink-muted);
  }
}

.ym-strm-dot {
  flex-shrink: 0;
  inline-size: 6px;
  block-size: 6px;
  border-radius: 999px;
  background: var(--ym-ink-muted);

  &--on {
    background: var(--ym-success);
  }
}

.ym-strm-empty {
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-sm, 13px);
  padding-block: 8px;
}

.ym-strm-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-block-start: 8px;
  border-block-start: 1px solid var(--ym-border);
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
}

.ym-strm-pending--warn {
  color: var(--ym-warning);
  font-weight: 600;
}
</style>

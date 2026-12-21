<script setup lang="ts">
import { useDashboardCloudOverview } from './useDashboardCloudOverview'

export type CloudKpiMetric = 'strm' | 'direct' | 'cache' | 'ops'

const props = withDefaults(
  defineProps<{
    metric: CloudKpiMetric
    allowRefresh?: boolean
  }>(),
  { allowRefresh: true },
)

const {
  drives,
  activeScope,
  cacheMetrics,
  onlineCount,
  pendingDelete,
  activity,
  latestJob,
  loadFailed,
} = useDashboardCloudOverview(() => props.allowRefresh)

const cardView = computed(() => {
  if (props.metric === 'strm') {
    const recentDelta = Number(latestJob.value.created ?? 0) + Number(latestJob.value.updated ?? 0)
    const footer = latestJob.value.active
      ? `同步中 · 已扫描 ${(latestJob.value.created ?? 0) + (latestJob.value.updated ?? 0)} 项`
      : recentDelta > 0
        ? `${activeScope.value.ruleCount} 条规则 · 最近增量 +${recentDelta}`
        : `${activeScope.value.ruleCount} 条同步规则 · 实时就绪`
    return {
      title: 'STRM 资产记录',
      icon: 'mdi-cloud-outline',
      tone: 'success',
      badge: activeScope.value.scopeLabel,
      badgeTone: 'neutral',
      value: activeScope.value.strmCount.toLocaleString(),
      unit: '条',
      dotTone: 'success',
      footer,
    }
  }

  if (props.metric === 'direct') {
    const hasActivity = activity.value.playback > 0
    return {
      title: '播放与 302 活动',
      icon: 'mdi-flash-outline',
      tone: 'primary',
      badge: `命中 ${cacheMetrics.value.hitRateText}`,
      badgeTone: 'primary',
      value: activity.value.playback.toLocaleString(),
      unit: '次',
      dotTone: hasActivity ? 'primary' : 'muted',
      footer: `热链命中 ${cacheMetrics.value.hits.toLocaleString()} 次 · 含直连与播放事件`,
    }
  }

  if (props.metric === 'cache') {
    return {
      title: '302 URL 缓存',
      icon: 'mdi-database-outline',
      tone: 'primary',
      badge: cacheMetrics.value.hitRateText,
      badgeTone: cacheMetrics.value.hitRate !== null && cacheMetrics.value.hitRate >= 80 ? 'success' : 'neutral',
      value: cacheMetrics.value.entries.toLocaleString(),
      unit: '条热链',
      dotTone: cacheMetrics.value.entries > 0 ? 'primary' : 'muted',
      footer: `命中 ${cacheMetrics.value.hits.toLocaleString()} · 回源 ${cacheMetrics.value.misses.toLocaleString()}`,
    }
  }

  const hasWarn = pendingDelete.value > 0 || activity.value.issues > 0
  const allOnline = drives.value.length > 0 && onlineCount.value === drives.value.length
  return {
    title: '通道与联动删除',
    icon: 'mdi-shield-check-outline',
    tone: hasWarn ? 'warning' : 'success',
    badge: pendingDelete.value > 0 ? `待删 ${pendingDelete.value}` : '队列清空',
    badgeTone: pendingDelete.value > 0 ? 'warning' : 'success',
    value: `${onlineCount.value} / ${drives.value.length}`,
    unit: '在线',
    dotTone: loadFailed.value ? 'warning' : allOnline ? 'success' : 'muted',
    footer: loadFailed.value
      ? '状态拉取异常 · 点击前往工作台检查'
      : `生成记录 ${activity.value.generation} · 异常 ${activity.value.issues}`,
  }
})
</script>

<template>
  <RouterLink to="/strm" class="ym-kpi-link">
    <VCard class="ym-kpi-card dashboard-grid-fill">
      <div class="ym-kpi-top">
        <span class="ym-kpi-label">
          <VIcon :icon="cardView.icon" size="15" :class="`is-${cardView.tone}`" />
          <span>{{ cardView.title }}</span>
        </span>
        <span class="ym-kpi-badge tabular-nums" :class="`is-${cardView.badgeTone}`">
          {{ cardView.badge }}
        </span>
      </div>

      <div class="ym-kpi-mid tabular-nums">
        <strong class="ym-kpi-val">{{ cardView.value }}</strong>
        <span class="ym-kpi-unit">{{ cardView.unit }}</span>
      </div>

      <div class="ym-kpi-foot tabular-nums">
        <i class="ym-kpi-dot" :class="`is-${cardView.dotTone}`" />
        <span class="ym-kpi-foot-text">{{ cardView.footer }}</span>
      </div>
    </VCard>
  </RouterLink>
</template>

<style lang="scss" scoped>
.ym-kpi-link {
  display: flex;
  flex-direction: column;
  block-size: 100%;
  color: inherit;
  text-decoration: none;

  &:focus-visible {
    outline: 2px solid var(--ym-primary);
    outline-offset: 2px;
    border-radius: var(--ym-radius-card, 14px);
  }
}

.ym-kpi-card {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  justify-content: space-between;
  gap: 8px;
  padding: 13px 16px 12px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card, 14px);
  background: var(--ym-surface);
  transition: border-color 150ms ease, transform 150ms cubic-bezier(0.22, 1, 0.36, 1);

  &:hover {
    border-color: var(--ym-border-strong);
    transform: translateY(-1px);
  }
}

.ym-kpi-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.ym-kpi-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 600;
  white-space: nowrap;

  .is-primary { color: var(--ym-primary); }
  .is-success { color: var(--ym-success); }
  .is-warning { color: var(--ym-warning); }
}

.ym-kpi-badge {
  padding: 1.5px 7px;
  border: 1px solid var(--ym-border);
  border-radius: 999px;
  background: var(--ym-surface-2);
  color: var(--ym-ink-muted);
  font-size: 11px;
  font-weight: 650;
  white-space: nowrap;

  &.is-primary {
    border-color: color-mix(in srgb, var(--ym-primary) 34%, transparent);
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
  }

  &.is-success {
    border-color: color-mix(in srgb, var(--ym-success) 34%, transparent);
    background: color-mix(in srgb, var(--ym-success) 13%, transparent);
    color: var(--ym-success);
  }

  &.is-warning {
    border-color: color-mix(in srgb, var(--ym-warning) 36%, transparent);
    background: color-mix(in srgb, var(--ym-warning) 14%, transparent);
    color: var(--ym-warning);
  }
}

.ym-kpi-mid {
  display: flex;
  align-items: baseline;
  gap: 6px;
}

.ym-kpi-val {
  color: var(--ym-ink);
  font-size: clamp(1.375rem, 1.6vw, 1.6875rem);
  font-weight: 760;
  letter-spacing: -0.025em;
  line-height: 1.12;
}

.ym-kpi-unit {
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 500;
}

.ym-kpi-foot {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  min-inline-size: 0;
}

.ym-kpi-foot-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-kpi-dot {
  flex-shrink: 0;
  inline-size: 6px;
  block-size: 6px;
  border-radius: 999px;
  background: var(--ym-ink-muted);

  &.is-primary { background: var(--ym-primary); }
  &.is-success { background: var(--ym-success); }
  &.is-warning { background: var(--ym-warning); }
}
</style>

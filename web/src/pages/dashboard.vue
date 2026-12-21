<script setup lang="ts">
import AnalyticsCpu from '@/views/dashboard/AnalyticsCpu.vue'
import AnalyticsMediaStatistic from '@/views/dashboard/AnalyticsMediaStatistic.vue'
import AnalyticsMemory from '@/views/dashboard/AnalyticsMemory.vue'
import AnalyticsNetwork from '@/views/dashboard/AnalyticsNetwork.vue'
import AnalyticsProcesses from '@/views/dashboard/AnalyticsProcesses.vue'
import AnalyticsScheduler from '@/views/dashboard/AnalyticsScheduler.vue'
import AnalyticsSpeed from '@/views/dashboard/AnalyticsSpeed.vue'
import AnalyticsStorage from '@/views/dashboard/AnalyticsStorage.vue'
import AnalyticsWeeklyOverview from '@/views/dashboard/AnalyticsWeeklyOverview.vue'
import CloudStrmCard from '@/views/dashboard/CloudStrmCard.vue'
import CloudStrmKpiCard from '@/views/dashboard/CloudStrmKpiCard.vue'
import DashboardConfigDialog from '@/views/dashboard/DashboardConfigDialog.vue'
import DashboardQuickActions from '@/views/dashboard/DashboardQuickActions.vue'
import DashboardRecentImports from '@/views/dashboard/DashboardRecentImports.vue'
import DashboardSubscribeProgress from '@/views/dashboard/DashboardSubscribeProgress.vue'
import DashboardSystemInfo from '@/views/dashboard/DashboardSystemInfo.vue'
import MediaRecommend from '@/views/dashboard/MediaRecommend.vue'
import MediaServerLatest from '@/views/dashboard/MediaServerLatest.vue'
import MediaServerLibrary from '@/views/dashboard/MediaServerLibrary.vue'
import MediaServerPlaying from '@/views/dashboard/MediaServerPlaying.vue'
import type { DashboardWidgetId } from '@/views/dashboard/dashboardGridConfig'
import { rowGridStyle, useDashboardLayout } from '@/views/dashboard/useDashboardLayout'
import { globalLoadingStateManager } from '@/utils/loadingStateManager'

const COMPONENT_MAP: Record<DashboardWidgetId, Component> = {
  storage: AnalyticsStorage,
  mediaStatistic: AnalyticsMediaStatistic,
  cloudStrm: CloudStrmCard,
  mediaRecommend: MediaRecommend,
  subscribeProgress: DashboardSubscribeProgress,
  kpiStrm: CloudStrmKpiCard,
  kpiDirect: CloudStrmKpiCard,
  kpiUrlCache: CloudStrmKpiCard,
  kpiCloudOps: CloudStrmKpiCard,
  library: MediaServerLibrary,
  latest: MediaServerLatest,
  playing: MediaServerPlaying,
  recentImports: DashboardRecentImports,
  speed: AnalyticsSpeed,
  weeklyOverview: AnalyticsWeeklyOverview,
  scheduler: AnalyticsScheduler,
  cpu: AnalyticsCpu,
  memory: AnalyticsMemory,
  systemInfo: DashboardSystemInfo,
  network: AnalyticsNetwork,
  quickActions: DashboardQuickActions,
  processes: AnalyticsProcesses,
}

const KPI_METRIC_MAP: Partial<Record<DashboardWidgetId, 'strm' | 'direct' | 'cache' | 'ops'>> = {
  kpiStrm: 'strm',
  kpiDirect: 'direct',
  kpiUrlCache: 'cache',
  kpiCloudOps: 'ops',
}

const REFRESH_PROP_WIDGETS = new Set<DashboardWidgetId>([
  'cloudStrm',
  'kpiStrm',
  'kpiDirect',
  'kpiUrlCache',
  'kpiCloudOps',
  'speed',
  'weeklyOverview',
  'scheduler',
  'cpu',
  'memory',
  'systemInfo',
  'network',
  'processes',
])

const pageActive = ref(true)
const topbarReady = ref(false)
const {
  strmEnabled,
  config,
  isSorting,
  configDialogOpen,
  confirmingReset,
  dragRowId,
  dragOverRowId,
  dragCard,
  dragOverCard,
  visibleRows,
  widgetGroups,
  hydrateRemoteConfig,
  toggleWidget,
  applyPreset,
  resetDefault,
  stepVisibleRow,
  stepRowCard,
  onRowDragStart,
  onRowDrop,
  onCardDragStart,
  onCardDrop,
  clearDragState,
  disposeTimers,
} = useDashboardLayout()

function widgetProps(id: DashboardWidgetId): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  if (REFRESH_PROP_WIDGETS.has(id)) out.allowRefresh = pageActive.value
  if (id === 'mediaRecommend') out.lockHeight = true
  const kpiMetric = KPI_METRIC_MAP[id]
  if (kpiMetric) out.metric = kpiMetric
  return out
}

onMounted(() => {
  topbarReady.value = Boolean(document.getElementById('ym-topbar-page-actions'))
  globalLoadingStateManager.setLoadingState('dashboard-initial-content', false)
  void hydrateRemoteConfig()
})

onActivated(() => {
  pageActive.value = true
  topbarReady.value = Boolean(document.getElementById('ym-topbar-page-actions'))
})

onDeactivated(() => {
  pageActive.value = false
  isSorting.value = false
})

onBeforeUnmount(disposeTimers)
</script>

<template>
  <div class="ym-adaptive-dashboard">
    <Teleport v-if="topbarReady && pageActive" to="#ym-topbar-page-actions">
      <button
        type="button"
        class="ym-top-dash-icon-btn"
        :class="{ 'is-active': isSorting }"
        :title="isSorting ? '完成排序' : '调整顺序'"
        :aria-label="isSorting ? '完成排序' : '调整顺序'"
        @click="isSorting = !isSorting"
      >
        <VIcon :icon="isSorting ? 'mdi-check' : 'mdi-swap-vertical'" size="17" />
      </button>
      <button
        type="button"
        class="ym-top-dash-icon-btn"
        title="自定义仪表盘"
        aria-label="自定义仪表盘"
        @click="configDialogOpen = true"
      >
        <VIcon icon="mdi-tune-variant" size="17" />
      </button>
    </Teleport>

    <section
      v-for="(row, rowIdx) in visibleRows"
      :key="row.meta.id"
      class="ym-row-block"
      :class="{ 'is-drag-over': dragOverRowId === row.meta.id && dragRowId !== row.meta.id }"
      :draggable="isSorting"
      @dragstart="onRowDragStart(row.meta.id, $event)"
      @dragover.prevent="dragRowId && dragRowId !== row.meta.id && (dragOverRowId = row.meta.id)"
      @dragleave="dragOverRowId === row.meta.id && (dragOverRowId = null)"
      @drop.prevent="onRowDrop(row.meta.id)"
      @dragend="clearDragState"
    >
      <div v-if="isSorting" class="ym-row-handle">
        <span class="ym-row-handle-title">
          <VIcon icon="mdi-drag" size="15" />
          {{ row.meta.title }}
        </span>
        <div class="ym-row-handle-btns">
          <button
            type="button"
            class="ym-step-btn"
            title="上移"
            aria-label="上移"
            :disabled="rowIdx === 0"
            @click="stepVisibleRow(row.meta.id, -1)"
          >
            <VIcon icon="mdi-arrow-up" size="13" />
          </button>
          <button
            type="button"
            class="ym-step-btn"
            title="下移"
            aria-label="下移"
            :disabled="rowIdx === visibleRows.length - 1"
            @click="stepVisibleRow(row.meta.id, 1)"
          >
            <VIcon icon="mdi-arrow-down" size="13" />
          </button>
        </div>
      </div>

      <div
        class="ym-row-grid"
        :class="`ym-row-grid--${row.meta.kind}`"
        :style="rowGridStyle(row.meta.kind, row.cards)"
      >
        <div
          v-for="(cid, cardIdx) in row.cards"
          :key="cid"
          class="ym-card-cell"
          :class="{
            'is-swappable': isSorting && row.cards.length > 1,
            'is-swap-target': dragOverCard === cid && dragCard?.cardId !== cid,
          }"
          :draggable="isSorting && row.cards.length > 1"
          @dragstart="onCardDragStart(row.meta.id, cid, $event)"
          @dragover.prevent="dragCard && dragCard.rowId === row.meta.id && dragCard.cardId !== cid && (dragOverCard = cid)"
          @dragleave="dragOverCard === cid && (dragOverCard = null)"
          @drop="onCardDrop(row.meta.id, cid, $event)"
          @dragend="clearDragState"
        >
          <div v-if="isSorting && row.cards.length > 1" class="ym-card-swap-bar">
            <button
              type="button"
              class="ym-step-btn"
              title="左移"
              aria-label="左移卡片"
              :disabled="cardIdx === 0"
              @click.stop="stepRowCard(row.meta.id, cid, -1)"
            >
              <VIcon icon="mdi-arrow-left" size="13" />
            </button>
            <button
              type="button"
              class="ym-step-btn"
              title="右移"
              aria-label="右移卡片"
              :disabled="cardIdx === row.cards.length - 1"
              @click.stop="stepRowCard(row.meta.id, cid, 1)"
            >
              <VIcon icon="mdi-arrow-right" size="13" />
            </button>
          </div>
          <component :is="COMPONENT_MAP[cid]" v-bind="widgetProps(cid)" />
        </div>
      </div>
    </section>

    <DashboardConfigDialog
      v-model="configDialogOpen"
      :config="config"
      :strm-enabled="strmEnabled"
      :visible-rows="visibleRows"
      :widget-groups="widgetGroups"
      :confirming-reset="confirmingReset"
      @reset-default="resetDefault"
      @cancel-reset="confirmingReset = false"
      @apply-preset="applyPreset"
      @toggle-widget="toggleWidget"
      @step-row="stepVisibleRow"
      @drag-row-start="rowId => (dragRowId = rowId)"
      @drop-row="onRowDrop"
      @drag-end="clearDragState"
    />
  </div>
</template>

<style lang="scss" scoped>
.ym-adaptive-dashboard {
  display: flex;
  flex-direction: column;
  gap: 1.25rem;
  inline-size: 100%;
  max-inline-size: none;
  margin-inline: auto;
  padding-block-end: 2rem;
  min-inline-size: 0;
}

.ym-row-block {
  min-inline-size: 0;
  transition: outline-color 140ms ease;

  &.is-drag-over {
    outline: 2px dashed var(--ym-primary);
    outline-offset: 4px;
    border-radius: 16px;
  }
}

.ym-row-handle {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-block-end: 6px;
  padding: 5px 10px;
  border: 1px solid color-mix(in srgb, var(--ym-primary) 38%, var(--ym-border));
  border-radius: 9px;
  background: var(--ym-primary-soft);
  color: var(--ym-primary);
  font-size: 12px;
  font-weight: 650;
  cursor: grab;

  &:active {
    cursor: grabbing;
  }
}

.ym-row-handle-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.ym-row-handle-btns {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.ym-step-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  inline-size: 24px;
  block-size: 22px;
  padding: 0;
  border: 1px solid var(--ym-border-strong);
  border-radius: 6px;
  background: var(--ym-surface);
  color: var(--ym-ink);
  cursor: pointer;

  &:hover:not(:disabled) {
    border-color: var(--ym-primary);
    color: var(--ym-primary);
  }

  &:disabled {
    border-color: var(--ym-border);
    background: var(--ym-surface-2);
    color: var(--ym-ink-muted);
    cursor: not-allowed;
  }
}

.ym-row-grid {
  display: grid;
  grid-template-columns: var(--ym-row-cols, minmax(0, 1fr));
  gap: 1.25rem;
  align-items: stretch;
  min-inline-size: 0;

  &--stage > .ym-card-cell {
    block-size: 26rem;
  }

  &--tri > .ym-card-cell {
    block-size: 23rem;
  }

  &--ops > .ym-card-cell {
    block-size: 20rem;
  }

  &--quad > .ym-card-cell {
    min-block-size: 7.25rem;
  }
}

.ym-card-cell {
  position: relative;
  display: flex;
  flex-direction: column;
  min-inline-size: 0;
  min-block-size: 0;

  > :not(.ym-card-swap-bar) {
    flex: 1 1 auto;
    inline-size: 100%;
    block-size: 100%;
    min-block-size: 0;
  }

  &.is-swappable {
    cursor: grab;
    outline: 1.5px dashed color-mix(in srgb, var(--ym-primary) 55%, transparent);
    outline-offset: -1px;
    border-radius: var(--ym-radius-card, 14px);
  }

  &.is-swap-target {
    outline: 2px solid var(--ym-primary);
  }
}

.ym-card-swap-bar {
  position: absolute;
  z-index: 4;
  inset-block-start: 8px;
  inset-inline-end: 8px;
  display: inline-flex;
  gap: 4px;
  padding: 3px;
  border: 1px solid var(--ym-border-strong);
  border-radius: 9px;
  background: var(--ym-surface);
}

@media (max-width: 1279px) {
  .ym-row-grid {
    grid-template-columns: 1fr;

    &--quad {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }

    &--stage > .ym-card-cell,
    &--tri > .ym-card-cell,
    &--ops > .ym-card-cell {
      block-size: auto;
      min-block-size: 260px;
    }
  }
}

@media (max-width: 680px) {
  .ym-row-grid--quad {
    grid-template-columns: 1fr;
  }
}
</style>

<style lang="scss">
.ym-topbar-page-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;

  &:empty {
    display: none;
  }
}

.ym-top-dash-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  inline-size: 2.125rem;
  block-size: 2.125rem;
  padding: 0;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-surface-2);
  color: var(--ym-ink-secondary);
  cursor: pointer;
  transition: border-color 140ms ease, color 140ms ease, background-color 140ms ease;

  &:hover {
    border-color: var(--ym-primary);
    color: var(--ym-primary);
  }

  &.is-active {
    border-color: var(--ym-primary);
    background: var(--ym-primary);
    color: var(--ym-primary-ink);
  }
}
</style>

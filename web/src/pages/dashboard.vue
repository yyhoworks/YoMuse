<script setup lang="ts">
import api from '@/api'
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
import DashboardQuickActions from '@/views/dashboard/DashboardQuickActions.vue'
import DashboardRecentImports from '@/views/dashboard/DashboardRecentImports.vue'
import DashboardSubscribeProgress from '@/views/dashboard/DashboardSubscribeProgress.vue'
import DashboardSystemInfo from '@/views/dashboard/DashboardSystemInfo.vue'
import MediaRecommend from '@/views/dashboard/MediaRecommend.vue'
import MediaServerLatest from '@/views/dashboard/MediaServerLatest.vue'
import MediaServerLibrary from '@/views/dashboard/MediaServerLibrary.vue'
import MediaServerPlaying from '@/views/dashboard/MediaServerPlaying.vue'
import {
  createDefaultDashboardConfig,
  DASHBOARD_CONFIG_REMOTE_KEY,
  DASHBOARD_CONFIG_STORAGE_KEY,
  DASHBOARD_PRESETS,
  DASHBOARD_ROWS,
  DASHBOARD_WIDGETS,
  normalizeDashboardConfig,
  type AdaptiveDashboardConfig,
  type DashboardPresetId,
  type DashboardRowId,
  type DashboardWidgetId,
} from '@/views/dashboard/dashboardGridConfig'
import { globalLoadingStateManager } from '@/utils/loadingStateManager'

const COMPONENT_MAP: Record<DashboardWidgetId, Component> = {
  storage: AnalyticsStorage,
  mediaStatistic: AnalyticsMediaStatistic,
  cloudStrm: CloudStrmCard,
  mediaRecommend: MediaRecommend,
  subscribeProgress: DashboardSubscribeProgress,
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

const REFRESH_PROP_WIDGETS = new Set<DashboardWidgetId>([
  'cloudStrm',
  'speed',
  'weeklyOverview',
  'scheduler',
  'cpu',
  'memory',
  'systemInfo',
  'network',
  'processes',
])

const config = ref<AdaptiveDashboardConfig>(loadLocalConfig())
const isSorting = ref(false)
const configDialogOpen = ref(false)
const pageActive = ref(true)
const topbarReady = ref(false)

const dragRowId = ref<DashboardRowId | null>(null)
const dragOverRowId = ref<DashboardRowId | null>(null)
const dragCard = ref<{ rowId: DashboardRowId; cardId: DashboardWidgetId } | null>(null)
const dragOverCard = ref<DashboardWidgetId | null>(null)

let remoteSaveTimer: ReturnType<typeof setTimeout> | null = null

const visibleRows = computed(() =>
  config.value.rowOrder
    .map(rowId => {
      const meta = DASHBOARD_ROWS[rowId]
      const cards = (config.value.rowCardOrder[rowId] ?? meta.defaultCards).filter(cid => config.value.enabled[cid])
      return { meta, cards }
    })
    .filter(entry => entry.cards.length > 0),
)

function loadLocalConfig(): AdaptiveDashboardConfig {
  try {
    const raw = localStorage.getItem(DASHBOARD_CONFIG_STORAGE_KEY)
    if (!raw) return createDefaultDashboardConfig('balanced')
    return normalizeDashboardConfig(JSON.parse(raw))
  } catch {
    return createDefaultDashboardConfig('balanced')
  }
}

function persistConfig(next: AdaptiveDashboardConfig) {
  try {
    localStorage.setItem(DASHBOARD_CONFIG_STORAGE_KEY, JSON.stringify(next))
  } catch {
    // Ignore localStorage quota errors.
  }
  if (remoteSaveTimer) clearTimeout(remoteSaveTimer)
  remoteSaveTimer = setTimeout(() => {
    void api.post(`user/config/${DASHBOARD_CONFIG_REMOTE_KEY}`, next, { feedback: 'silent' }).catch(() => {})
  }, 450)
}

async function hydrateRemoteConfig() {
  try {
    const res = await api.get<{ value?: unknown }>(`user/config/${DASHBOARD_CONFIG_REMOTE_KEY}`, {
      feedback: 'silent',
    })
    if (res && res.value && typeof res.value === 'object') {
      config.value = normalizeDashboardConfig(res.value)
      try {
        localStorage.setItem(DASHBOARD_CONFIG_STORAGE_KEY, JSON.stringify(config.value))
      } catch {
        // Ignore storage errors.
      }
    }
  } catch {
    // Keep local snapshot if backend has no saved config yet.
  }
}

function widgetProps(id: DashboardWidgetId): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  if (REFRESH_PROP_WIDGETS.has(id)) out.allowRefresh = pageActive.value
  if (id === 'mediaRecommend') out.lockHeight = true
  return out
}

function rowGridStyle(kind: string, cards: DashboardWidgetId[]): Record<string, string> {
  if (kind === 'full' || cards.length <= 1) return { '--ym-row-cols': 'minmax(0, 1fr)' }
  if (kind === 'stage' && cards.length === 2) {
    const firstWide = cards[0] === 'mediaRecommend'
    return {
      '--ym-row-cols': firstWide ? 'minmax(0, 8fr) minmax(0, 4fr)' : 'minmax(0, 4fr) minmax(0, 8fr)',
    }
  }
  return { '--ym-row-cols': `repeat(${Math.min(3, cards.length)}, minmax(0, 1fr))` }
}

function toggleWidget(id: DashboardWidgetId) {
  config.value = {
    ...config.value,
    enabled: { ...config.value.enabled, [id]: !config.value.enabled[id] },
  }
  persistConfig(config.value)
}

function applyPreset(presetId: DashboardPresetId) {
  const preset = DASHBOARD_PRESETS.find(p => p.id === presetId) ?? DASHBOARD_PRESETS[0]
  config.value = {
    ...config.value,
    preset: preset.id,
    rowOrder: [...preset.rowOrder],
  }
  persistConfig(config.value)
}

const confirmingReset = ref(false)
let resetConfirmTimer: ReturnType<typeof setTimeout> | null = null

const widgetGroups = computed(() => {
  const order: string[] = []
  const map = new Map<string, typeof DASHBOARD_WIDGETS>()
  for (const item of DASHBOARD_WIDGETS) {
    if (!map.has(item.group)) {
      order.push(item.group)
      map.set(item.group, [])
    }
    map.get(item.group)!.push(item)
  }
  return order.map(group => ({ group, items: map.get(group)! }))
})

function resetDefault() {
  if (!confirmingReset.value) {
    confirmingReset.value = true
    if (resetConfirmTimer) clearTimeout(resetConfirmTimer)
    resetConfirmTimer = setTimeout(() => {
      confirmingReset.value = false
    }, 3500)
    return
  }
  confirmingReset.value = false
  if (resetConfirmTimer) {
    clearTimeout(resetConfirmTimer)
    resetConfirmTimer = null
  }
  config.value = createDefaultDashboardConfig('balanced')
  persistConfig(config.value)
}

function stepRowCard(rowId: DashboardRowId, cardId: DashboardWidgetId, delta: -1 | 1) {
  const row = visibleRows.value.find(r => r.meta.id === rowId)
  if (!row) return
  const pos = row.cards.indexOf(cardId)
  const targetPos = pos + delta
  if (pos < 0 || targetPos < 0 || targetPos >= row.cards.length) return
  swapRowCards(rowId, cardId, row.cards[targetPos])
}

function moveRowOrder(fromId: DashboardRowId, toId: DashboardRowId) {
  if (fromId === toId) return
  const arr = [...config.value.rowOrder]
  const fromIdx = arr.indexOf(fromId)
  const toIdx = arr.indexOf(toId)
  if (fromIdx < 0 || toIdx < 0) return
  const [moved] = arr.splice(fromIdx, 1)
  arr.splice(toIdx, 0, moved)
  config.value = { ...config.value, rowOrder: arr }
  persistConfig(config.value)
}

function stepVisibleRow(rowId: DashboardRowId, delta: -1 | 1) {
  const visibleIds = visibleRows.value.map(r => r.meta.id)
  const pos = visibleIds.indexOf(rowId)
  const targetPos = pos + delta
  if (pos < 0 || targetPos < 0 || targetPos >= visibleIds.length) return
  moveRowOrder(rowId, visibleIds[targetPos])
}

function swapRowCards(rowId: DashboardRowId, fromCard: DashboardWidgetId, toCard: DashboardWidgetId) {
  if (fromCard === toCard) return
  const list = [...(config.value.rowCardOrder[rowId] ?? DASHBOARD_ROWS[rowId].defaultCards)]
  const i1 = list.indexOf(fromCard)
  const i2 = list.indexOf(toCard)
  if (i1 < 0 || i2 < 0) return
  ;[list[i1], list[i2]] = [list[i2], list[i1]]
  config.value = {
    ...config.value,
    rowCardOrder: { ...config.value.rowCardOrder, [rowId]: list },
  }
  persistConfig(config.value)
}

function onRowDragStart(rowId: DashboardRowId, e: DragEvent) {
  if (dragCard.value) return
  dragRowId.value = rowId
  if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move'
}

function onRowDrop(targetRowId: DashboardRowId) {
  if (dragRowId.value && dragRowId.value !== targetRowId) {
    moveRowOrder(dragRowId.value, targetRowId)
  }
  dragRowId.value = null
  dragOverRowId.value = null
}

function onCardDragStart(rowId: DashboardRowId, cardId: DashboardWidgetId, e: DragEvent) {
  e.stopPropagation()
  dragCard.value = { rowId, cardId }
  if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move'
}

function onCardDrop(rowId: DashboardRowId, targetCardId: DashboardWidgetId, e: DragEvent) {
  if (!dragCard.value || dragCard.value.rowId !== rowId || dragCard.value.cardId === targetCardId) return
  e.preventDefault()
  e.stopPropagation()
  swapRowCards(rowId, dragCard.value.cardId, targetCardId)
  dragCard.value = null
  dragOverCard.value = null
}

function clearDragState() {
  dragRowId.value = null
  dragOverRowId.value = null
  dragCard.value = null
  dragOverCard.value = null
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

onBeforeUnmount(() => {
  if (remoteSaveTimer) clearTimeout(remoteSaveTimer)
  if (resetConfirmTimer) clearTimeout(resetConfirmTimer)
})
</script>

<template>
  <div class="ym-adaptive-dashboard">
    <!-- Clean Icon-Only Topbar Actions (Zero Text Noise) -->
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

    <!-- Adaptive Symmetric Rows -->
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

    <!-- Centered Adaptive Dashboard Config Modal -->
    <VDialog v-model="configDialogOpen" max-width="720" scrollable>
      <VCard class="ym-config-modal">
        <div class="ym-modal-head">
          <h3>自定义仪表盘</h3>
          <div class="ym-modal-head-actions">
            <button
              type="button"
              class="ym-pill-btn"
              :class="{ 'ym-pill-btn--danger': confirmingReset }"
              @click="resetDefault"
            >
              {{ confirmingReset ? '确认恢复默认？' : '恢复默认' }}
            </button>
            <button type="button" class="ym-pill-btn ym-pill-btn--primary" @click="confirmingReset = false; configDialogOpen = false">
              关闭
            </button>
          </div>
        </div>

        <VCardText class="ym-modal-body">
          <!-- 1-Click Curated Presets -->
          <div class="ym-modal-section">
            <div class="ym-modal-sec-title">布局预设</div>
            <div class="ym-preset-grid">
              <button
                v-for="p in DASHBOARD_PRESETS"
                :key="p.id"
                type="button"
                class="ym-preset-card"
                :class="{ 'is-active': config.preset === p.id }"
                @click="applyPreset(p.id)"
              >
                <strong>{{ p.title }}</strong>
                <span>{{ p.desc }}</span>
              </button>
            </div>
          </div>

          <!-- Visible Row Order (Drag or Step ↑↓) -->
          <div class="ym-modal-section">
            <div class="ym-modal-sec-title">板块顺序</div>
            <div class="ym-order-list">
              <div
                v-for="(row, idx) in visibleRows"
                :key="row.meta.id"
                class="ym-order-row"
                draggable="true"
                @dragstart="dragRowId = row.meta.id"
                @dragover.prevent
                @drop.prevent="onRowDrop(row.meta.id)"
                @dragend="clearDragState"
              >
                <span class="ym-order-name">
                  <VIcon icon="mdi-drag" size="16" class="text-medium-emphasis" />
                  {{ row.meta.title }}
                </span>
                <div class="ym-row-handle-btns">
                  <button type="button" class="ym-step-btn" aria-label="上移" :disabled="idx === 0" @click="stepVisibleRow(row.meta.id, -1)">
                    <VIcon icon="mdi-arrow-up" size="13" />
                  </button>
                  <button
                    type="button"
                    class="ym-step-btn"
                    aria-label="下移"
                    :disabled="idx === visibleRows.length - 1"
                    @click="stepVisibleRow(row.meta.id, 1)"
                  >
                    <VIcon icon="mdi-arrow-down" size="13" />
                  </button>
                </div>
              </div>
            </div>
          </div>

          <!-- Grouped 2-Column Compact Card Toggles -->
          <div class="ym-modal-section">
            <div class="ym-modal-sec-title">卡片显示（即时保存）</div>
            <div class="ym-modal-groups">
              <div v-for="grp in widgetGroups" :key="grp.group" class="ym-modal-group">
                <div class="ym-modal-group-title">{{ grp.group }}</div>
                <div class="ym-modal-grid">
                  <button
                    v-for="item in grp.items"
                    :key="item.id"
                    type="button"
                    role="switch"
                    :aria-checked="config.enabled[item.id]"
                    class="ym-modal-row"
                    @click="toggleWidget(item.id)"
                  >
                    <span class="ym-modal-row-name">{{ item.label }}</span>
                    <span
                      class="ym-modal-switch"
                      :class="{ 'is-on': config.enabled[item.id] }"
                      aria-hidden="true"
                    />
                  </button>
                </div>
              </div>
            </div>
          </div>
        </VCardText>
      </VCard>
    </VDialog>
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

.ym-config-modal {
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-modal, 22px);
  background: var(--ym-surface);
  overflow: hidden;
}

.ym-modal-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 16px 20px 14px;
  border-block-end: 1px solid var(--ym-border);

  h3 {
    margin: 0;
    color: var(--ym-ink);
    font-size: 16px;
    font-weight: 720;
  }
}

.ym-modal-head-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ym-pill-btn {
  padding: 6px 12px;
  border: 1px solid var(--ym-border-strong);
  border-radius: 8px;
  background: var(--ym-surface-2);
  color: var(--ym-ink);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  transition: border-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ym-primary);
    color: var(--ym-primary);
  }

  &--primary {
    border-color: var(--ym-primary);
    background: var(--ym-primary);
    color: var(--ym-primary-ink);

    &:hover {
      color: var(--ym-primary-ink);
      filter: brightness(1.08);
    }
  }

  &--danger {
    border-color: var(--ym-danger);
    background: var(--ym-danger-soft);
    color: var(--ym-danger);

    &:hover {
      border-color: var(--ym-danger);
      color: var(--ym-danger);
    }
  }
}

.ym-modal-body {
  display: flex;
  flex-direction: column;
  gap: 18px;
  padding: 16px 20px 20px;
}

.ym-modal-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ym-modal-sec-title {
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-sm, 13px);
  font-weight: 700;
}

.ym-preset-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.ym-preset-card {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 11px 13px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-surface-2);
  text-align: left;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease;

  strong {
    color: var(--ym-ink);
    font-size: var(--ym-text-base, 14px);
    font-weight: 700;
  }

  span {
    color: var(--ym-ink-muted);
    font-size: var(--ym-text-xs, 12px);
    line-height: 1.4;
  }

  &:hover {
    border-color: var(--ym-primary);
  }

  &.is-active {
    border-color: var(--ym-primary);
    background: var(--ym-primary-soft);
  }
}

.ym-order-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.ym-order-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 11px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-surface-2);
  cursor: grab;
}

.ym-order-name {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--ym-ink);
  font-size: var(--ym-text-base, 14px);
  font-weight: 600;
}

.ym-modal-groups {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.ym-modal-group {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.ym-modal-group-title {
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 600;
}

.ym-modal-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}

.ym-modal-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  inline-size: 100%;
  padding: 10px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-surface-2);
  font: inherit;
  text-align: start;
  cursor: pointer;

  &:hover {
    border-color: var(--ym-border-strong);
  }
}

.ym-modal-row-name {
  overflow: hidden;
  color: var(--ym-ink);
  font-size: var(--ym-text-base, 14px);
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-modal-switch {
  position: relative;
  flex-shrink: 0;
  inline-size: 38px;
  block-size: 21px;
  padding: 0;
  border: 1px solid var(--ym-border-strong);
  border-radius: 999px;
  background: var(--ym-surface);
  cursor: pointer;
  transition: background-color 150ms ease, border-color 150ms ease;

  &::after {
    content: '';
    position: absolute;
    inset-block-start: 2px;
    inset-inline-start: 2px;
    inline-size: 15px;
    block-size: 15px;
    border-radius: 999px;
    background: var(--ym-ink);
    transition: transform 150ms ease, background-color 150ms ease;
  }

  &.is-on {
    border-color: var(--ym-primary);
    background: var(--ym-primary);

    &::after {
      background: var(--ym-primary-ink);
      transform: translateX(17px);
    }
  }
}

@media (max-width: 1279px) {
  .ym-row-grid {
    grid-template-columns: 1fr;

    &--stage > .ym-card-cell,
    &--tri > .ym-card-cell,
    &--ops > .ym-card-cell {
      block-size: auto;
      min-block-size: 260px;
    }
  }
}

@media (max-width: 680px) {
  .ym-preset-grid,
  .ym-modal-grid {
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

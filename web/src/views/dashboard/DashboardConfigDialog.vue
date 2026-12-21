<script setup lang="ts">
import {
  DASHBOARD_PRESETS,
  type AdaptiveDashboardConfig,
  type DashboardPresetId,
  type DashboardRowId,
  type DashboardRowMeta,
  type DashboardWidgetId,
  type DashboardWidgetMeta,
} from './dashboardGridConfig'

const props = defineProps<{
  modelValue: boolean
  config: AdaptiveDashboardConfig
  strmEnabled?: boolean
  visibleRows: Array<{ meta: DashboardRowMeta; cards: DashboardWidgetId[] }>
  widgetGroups: Array<{ group: string; items: DashboardWidgetMeta[] }>
  confirmingReset: boolean
}>()

const presetItems = computed(() =>
  DASHBOARD_PRESETS.map(p => {
    if (props.strmEnabled !== false) return p
    if (p.id === 'balanced') return { ...p, desc: '资产 → 推荐 · 追剧 → 最近添加 → 下载与监控' }
    if (p.id === 'ops') return { ...p, desc: '存储、下载任务与宿主机监控置顶' }
    return p
  }),
)

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  'reset-default': []
  'cancel-reset': []
  'apply-preset': [presetId: DashboardPresetId]
  'toggle-widget': [id: DashboardWidgetId]
  'step-row': [rowId: DashboardRowId, delta: -1 | 1]
  'drag-row-start': [rowId: DashboardRowId]
  'drop-row': [targetRowId: DashboardRowId]
  'drag-end': []
}>()

const dialogOpen = computed({
  get: () => props.modelValue,
  set: (v: boolean) => emit('update:modelValue', v),
})

function closeModal() {
  emit('cancel-reset')
  dialogOpen.value = false
}
</script>

<template>
  <VDialog v-model="dialogOpen" max-width="720" scrollable>
    <VCard class="ym-config-modal">
      <div class="ym-modal-head">
        <h3>自定义仪表盘</h3>
        <div class="ym-modal-head-actions">
          <button
            type="button"
            class="ym-pill-btn"
            :class="{ 'ym-pill-btn--danger': confirmingReset }"
            @click="emit('reset-default')"
          >
            {{ confirmingReset ? '确认恢复默认？' : '恢复默认' }}
          </button>
          <button type="button" class="ym-pill-btn ym-pill-btn--primary" @click="closeModal">
            关闭
          </button>
        </div>
      </div>

      <VCardText class="ym-modal-body">
        <div class="ym-modal-section">
          <div class="ym-modal-sec-title">布局预设</div>
          <div class="ym-preset-grid">
            <button
              v-for="p in presetItems"
              :key="p.id"
              type="button"
              class="ym-preset-card"
              :class="{ 'is-active': config.preset === p.id }"
              @click="emit('apply-preset', p.id)"
            >
              <strong>{{ p.title }}</strong>
              <span>{{ p.desc }}</span>
            </button>
          </div>
        </div>

        <div class="ym-modal-section">
          <div class="ym-modal-sec-title">板块顺序</div>
          <div class="ym-order-list">
            <div
              v-for="(row, idx) in visibleRows"
              :key="row.meta.id"
              class="ym-order-row"
              draggable="true"
              @dragstart="emit('drag-row-start', row.meta.id)"
              @dragover.prevent
              @drop.prevent="emit('drop-row', row.meta.id)"
              @dragend="emit('drag-end')"
            >
              <span class="ym-order-name">
                <VIcon icon="mdi-drag" size="16" class="text-medium-emphasis" />
                {{ row.meta.title }}
              </span>
              <div class="ym-row-handle-btns">
                <button
                  type="button"
                  class="ym-step-btn"
                  aria-label="上移"
                  :disabled="idx === 0"
                  @click="emit('step-row', row.meta.id, -1)"
                >
                  <VIcon icon="mdi-arrow-up" size="13" />
                </button>
                <button
                  type="button"
                  class="ym-step-btn"
                  aria-label="下移"
                  :disabled="idx === visibleRows.length - 1"
                  @click="emit('step-row', row.meta.id, 1)"
                >
                  <VIcon icon="mdi-arrow-down" size="13" />
                </button>
              </div>
            </div>
          </div>
        </div>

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
                  @click="emit('toggle-widget', item.id)"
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
</template>

<style lang="scss" scoped>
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

@media (max-width: 680px) {
  .ym-preset-grid,
  .ym-modal-grid {
    grid-template-columns: 1fr;
  }
}
</style>

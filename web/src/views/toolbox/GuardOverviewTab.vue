<script setup lang="ts">
import type { GuardStatusResponse, GuardWatchItem } from './toolboxTypes'

const props = defineProps<{
  status: GuardStatusResponse
  busy: boolean
}>()

const emit = defineEmits<{
  'item-action': [item: GuardWatchItem]
}>()

const activeFilter = ref<'all' | 'paused' | 'pending' | 'wash' | 'blacklist'>('all')

const filterOptions = computed(() => {
  const list = props.status.watchlist ?? []
  return [
    { key: 'all' as const, label: '全部受控项', count: list.length },
    { key: 'paused' as const, label: '自动暂停', count: list.filter(i => i.kind === 'paused').length },
    { key: 'pending' as const, label: '观察 / 待定', count: list.filter(i => i.kind === 'pending').length },
    { key: 'wash' as const, label: '洗版中', count: list.filter(i => i.kind === 'wash').length },
    { key: 'blacklist' as const, label: '坏种黑名单', count: list.filter(i => i.kind === 'blacklist').length },
  ]
})

const filteredItems = computed(() => {
  const list = props.status.watchlist ?? []
  if (activeFilter.value === 'all') return list
  return list.filter(item => item.kind === activeFilter.value)
})

function chipColor(tone: GuardWatchItem['badge_tone']): string {
  if (tone === 'warning') return 'warning'
  if (tone === 'success') return 'success'
  if (tone === 'danger') return 'error'
  return 'primary'
}
</script>

<template>
  <div class="ym-guard-overview">
    <div class="ym-kpi-grid">
      <div class="ym-kpi-card ym-kpi-card--success">
        <div class="ym-kpi-label">活跃守护 (R)</div>
        <div class="ym-kpi-val tabular-nums">{{ status.stats.active_total }}</div>
        <div class="ym-kpi-sub tabular-nums">
          剧集 {{ status.stats.active_tv }} · 电影 {{ status.stats.active_movie }}
        </div>
      </div>

      <div class="ym-kpi-card ym-kpi-card--warning">
        <div class="ym-kpi-label">自动暂停 (S)</div>
        <div class="ym-kpi-val tabular-nums">{{ status.stats.paused_total }}</div>
        <div class="ym-kpi-sub tabular-nums">
          未开播 {{ status.stats.paused_pre_air }} · 停播 {{ status.stats.paused_air_gap }} · 休眠 {{ status.stats.paused_idle }}
        </div>
      </div>

      <div class="ym-kpi-card ym-kpi-card--primary">
        <div class="ym-kpi-label">观察 / 待定 (P)</div>
        <div class="ym-kpi-val tabular-nums">{{ status.stats.pending_total }}</div>
        <div class="ym-kpi-sub tabular-nums">
          完结观察 {{ status.stats.pending_observe }} · 下载待定 {{ status.stats.pending_download }}
        </div>
      </div>

      <div class="ym-kpi-card ym-kpi-card--danger">
        <div class="ym-kpi-label">坏种防重黑名单</div>
        <div class="ym-kpi-val tabular-nums">{{ status.stats.blacklist_total }}</div>
        <div class="ym-kpi-sub tabular-nums">
          洗版中 {{ status.stats.wash_active }} · 完结快照 {{ status.stats.snapshots_total }}
        </div>
      </div>
    </div>

    <div class="ym-watch-toolbar">
      <div class="ym-pill-row">
        <button
          v-for="opt in filterOptions"
          :key="opt.key"
          type="button"
          class="ym-pill-btn tabular-nums"
          :class="{ 'is-active': activeFilter === opt.key }"
          @click="activeFilter = opt.key"
        >
          {{ opt.label }} ({{ opt.count }})
        </button>
      </div>
      <span class="ym-watch-hint">支持单条快捷干预，无需修改全局策略</span>
    </div>

    <div v-if="filteredItems.length === 0" class="ym-watch-empty">
      当前筛选分类下暂无受控订阅或坏种黑名单记录。
    </div>

    <div v-else class="ym-watch-list">
      <div v-for="item in filteredItems" :key="item.id" class="ym-watch-row">
        <div class="ym-watch-main">
          <div class="ym-watch-title">{{ item.title }}</div>
          <div class="ym-watch-sub tabular-nums">{{ item.subtitle }}</div>
        </div>
        <VChip size="x-small" :color="chipColor(item.badge_tone)" variant="tonal">
          {{ item.badge }}
        </VChip>
        <div class="ym-watch-reason">{{ item.reason }}</div>
        <VBtn
          size="x-small"
          color="default"
          variant="outlined"
          :disabled="busy"
          @click="emit('item-action', item)"
        >
          {{ item.action_text }}
        </VBtn>
      </div>
    </div>
  </div>
</template>

<style scoped lang="scss">
.ym-guard-overview {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.ym-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.ym-kpi-card {
  position: relative;
  padding: 13px 15px;
  border: 1px solid var(--ym-border);
  border-radius: 14px;
  background: var(--ym-bg-subtle);

  &::before {
    position: absolute;
    inset-block: 12px;
    inset-inline-start: 0;
    inline-size: 2.5px;
    border-radius: 999px;
    background: var(--ym-primary);
    content: '';
  }

  &--success::before {
    background: var(--ym-success);
  }

  &--warning::before {
    background: var(--ym-warning);
  }

  &--danger::before {
    background: var(--ym-danger);
  }
}

.ym-kpi-label {
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}

.ym-kpi-val {
  margin-top: 3px;
  color: var(--ym-ink);
  font-size: 1.375rem;
  font-weight: 700;
  line-height: 1.2;
}

.ym-kpi-sub {
  margin-top: 4px;
  color: var(--ym-ink-muted);
  font-size: 0.725rem;
}

.ym-watch-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.ym-pill-row {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.ym-pill-btn {
  padding: 4px 10px;
  border: 1px solid var(--ym-border);
  border-radius: 999px;
  background: var(--ym-surface);
  color: var(--ym-ink-muted);
  cursor: pointer;
  font-size: 0.75rem;
  transition: border-color 150ms var(--ym-ease, ease), color 150ms var(--ym-ease, ease), background-color 150ms var(--ym-ease, ease);

  &:hover {
    border-color: var(--ym-border-strong);
    color: var(--ym-ink);
  }

  &.is-active {
    border-color: var(--ym-primary);
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
  }
}

.ym-watch-hint {
  color: var(--ym-ink-muted);
  font-size: 0.73rem;
}

.ym-watch-empty {
  padding: 28px 16px;
  border: 1px dashed var(--ym-border);
  border-radius: 12px;
  color: var(--ym-ink-muted);
  font-size: 0.8125rem;
  text-align: center;
}

.ym-watch-list {
  overflow: hidden;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-surface);
}

.ym-watch-row {
  display: grid;
  grid-template-columns: minmax(0, 1.35fr) auto minmax(0, 1.3fr) auto;
  align-items: center;
  gap: 12px;
  padding: 11px 14px;
  border-bottom: 1px solid var(--ym-border);

  &:last-child {
    border-bottom: none;
  }
}

.ym-watch-main {
  min-inline-size: 0;
}

.ym-watch-title {
  overflow: hidden;
  color: var(--ym-ink);
  font-size: 0.825rem;
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-watch-sub {
  margin-top: 2px;
  color: var(--ym-ink-muted);
  font-size: 0.725rem;
}

.ym-watch-reason {
  color: var(--ym-ink-secondary);
  font-size: 0.775rem;
  line-height: 1.45;
}

@media (max-width: 820px) {
  .ym-kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .ym-watch-row {
    grid-template-columns: 1fr;
    gap: 6px;
  }
}
</style>

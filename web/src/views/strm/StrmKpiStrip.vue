<script setup lang="ts">
const props = defineProps<{
  totalStrmCount: number
  cacheHits: number
  cacheMisses: number
  readyChannels: number
  totalChannels: number
  pendingDeletes: number
}>()

const emit = defineEmits<{
  'open-accounts': []
  'open-ops': []
}>()

const hitRateText = computed(() => {
  const sum = props.cacheHits + props.cacheMisses
  if (sum <= 0) return '0 / 0'
  return `${((props.cacheHits / sum) * 100).toFixed(1)}%`
})
</script>

<template>
  <div class="ym-strm-kpis">
    <div class="ym-strm-kpi">
      <div>
        <div class="ym-strm-kpi__label">
          <span class="ym-dot ym-dot--c3" />
          <span>STRM 索引</span>
        </div>
        <div class="ym-strm-kpi__val tabular-nums">{{ totalStrmCount.toLocaleString() }}</div>
      </div>
    </div>

    <div class="ym-strm-kpi">
      <div>
        <div class="ym-strm-kpi__label">
          <span class="ym-dot ym-dot--c4" />
          <span>302 命中</span>
        </div>
        <div class="ym-strm-kpi__val tabular-nums">{{ hitRateText }}</div>
      </div>
      <span class="ym-strm-kpi__sub ym-mono tabular-nums">{{ cacheHits }} / {{ cacheHits + cacheMisses }}</span>
    </div>

    <button
      type="button"
      class="ym-strm-kpi ym-strm-kpi--click"
      :aria-label="`在线网盘 ${readyChannels} / ${totalChannels}，${readyChannels > 0 ? '就绪' : '待配置'}，点击查看网盘与 302 详情`"
      @click="emit('open-accounts')"
    >
      <div>
        <div class="ym-strm-kpi__label">
          <span class="ym-dot ym-dot--c2" />
          <span>在线网盘</span>
        </div>
        <div class="ym-strm-kpi__val tabular-nums">{{ readyChannels }} / {{ totalChannels }}</div>
      </div>
      <span class="ym-strm-kpi__badge" :class="readyChannels > 0 ? 'ym-strm-kpi__badge--ok' : ''">
        {{ readyChannels > 0 ? '就绪' : '待配置' }}
      </span>
    </button>

    <button
      type="button"
      class="ym-strm-kpi ym-strm-kpi--click"
      :aria-label="`待删队列 ${pendingDeletes} 项，${pendingDeletes > 0 ? '可撤销' : '空闲'}，点击查看待删队列与维护工具`"
      @click="emit('open-ops')"
    >
      <div>
        <div class="ym-strm-kpi__label">
          <span class="ym-dot ym-dot--c1" />
          <span>待删队列</span>
        </div>
        <div class="ym-strm-kpi__val tabular-nums">{{ pendingDeletes }}</div>
      </div>
      <span class="ym-strm-kpi__badge" :class="pendingDeletes > 0 ? 'ym-strm-kpi__badge--warn' : ''">
        {{ pendingDeletes > 0 ? '可撤销' : '空闲' }}
      </span>
    </button>
  </div>
</template>

<style lang="scss" scoped>
.ym-strm-kpis {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.ym-strm-kpi {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 0.75rem;
  padding: 1.25rem 1.375rem;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card, 14px);
  background: var(--ym-surface);
  min-inline-size: 0;

  &--click {
    inline-size: 100%;
    font: inherit;
    text-align: start;
    cursor: pointer;
    transition: border-color 140ms ease;

    &:hover {
      border-color: var(--ym-border-strong);
    }

    &:focus-visible {
      border-color: var(--ym-primary);
      outline: 2px solid var(--ym-primary);
      outline-offset: 2px;
    }
  }
}

.ym-strm-kpi__label {
  display: flex;
  align-items: center;
  gap: 7px;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-sm, 13px);
}

.ym-strm-kpi__val {
  margin-block-start: 6px;
  color: var(--ym-ink);
  font-size: var(--ym-text-kpi, 26px);
  font-weight: 760;
  letter-spacing: -0.02em;
  line-height: 1.15;
}

.ym-strm-kpi__sub {
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  white-space: nowrap;
}

.ym-strm-kpi__badge {
  padding: 3px 9px;
  border-radius: 999px;
  background: var(--ym-surface-2);
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 600;
  white-space: nowrap;

  &--ok {
    background: color-mix(in srgb, var(--ym-success) 14%, transparent);
    color: var(--ym-success);
  }

  &--warn {
    background: color-mix(in srgb, var(--ym-warning) 14%, transparent);
    color: var(--ym-warning);
  }
}

.ym-dot {
  inline-size: 8px;
  block-size: 8px;
  border-radius: 999px;
  flex-shrink: 0;

  &--c1 { background: var(--ym-col-1, var(--ym-ink)); }
  &--c2 { background: var(--ym-col-2, var(--ym-ink-muted)); }
  &--c3 { background: var(--ym-col-3, var(--ym-success)); }
  &--c4 { background: var(--ym-col-4, var(--ym-primary)); }
}

@media (max-width: 960px) {
  .ym-strm-kpis {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 560px) {
  .ym-strm-kpis {
    grid-template-columns: 1fr;
  }
}
</style>

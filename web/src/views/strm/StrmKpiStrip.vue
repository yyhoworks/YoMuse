<script setup lang="ts">
defineProps<{
  totalStrmCount: number
  cacheHits: number
  cacheMisses: number
  readyChannels: number
  totalChannels: number
  pendingDeletes: number
}>()
</script>

<template>
  <div class="ym-strm-kpis">
    <div class="ym-strm-kpi">
      <div class="ym-strm-kpi__label">
        <span>STRM 索引总计</span>
        <span class="ym-dot" style="background: var(--ym-col-3)" />
      </div>
      <div class="ym-strm-kpi__val tabular-nums">{{ totalStrmCount }}</div>
    </div>
    <div class="ym-strm-kpi">
      <div class="ym-strm-kpi__label">
        <span>302 缓存命中</span>
        <span class="ym-dot" style="background: var(--ym-col-4)" />
      </div>
      <div class="ym-strm-kpi__val tabular-nums">{{ cacheHits }} / {{ cacheHits + cacheMisses }}</div>
    </div>
    <div class="ym-strm-kpi">
      <div class="ym-strm-kpi__label">
        <span>接入网盘通道</span>
        <span class="ym-dot" style="background: var(--ym-col-2)" />
      </div>
      <div class="ym-strm-kpi__val tabular-nums">{{ readyChannels }} / {{ totalChannels }}</div>
    </div>
    <div class="ym-strm-kpi">
      <div class="ym-strm-kpi__label">
        <span>待执行联动删除</span>
        <span class="ym-dot" style="background: var(--ym-col-1)" />
      </div>
      <div class="ym-strm-kpi__val tabular-nums">{{ pendingDeletes }}</div>
    </div>
  </div>
</template>

<style lang="scss" scoped>
.ym-strm-kpis {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.ym-strm-kpi {
  padding: 14px 16px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card, 14px);
  background: var(--ym-surface);
}

.ym-strm-kpi__label {
  display: flex;
  align-items: center;
  justify-content: space-between;
  color: var(--ym-ink-muted);
  font-size: 12px;
}

.ym-strm-kpi__val {
  margin-block-start: 6px;
  color: var(--ym-ink);
  font-size: 22px;
  font-weight: 760;
  letter-spacing: -0.02em;
}

.ym-dot {
  inline-size: 7px;
  block-size: 7px;
  border-radius: 999px;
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

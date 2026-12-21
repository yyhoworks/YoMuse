<script setup lang="ts">
import type { ButlerStatusResponse, ButlerWatchItem } from './toolboxTypes'

const props = defineProps<{
  status: ButlerStatusResponse
}>()

const statusFilter = ref<'all' | 'seeding' | 'site_block' | 'ready' | 'error'>('all')
const expandedKey = ref('')

const filterOptions = computed(() => {
  const items = props.status.watchlist?.items ?? []
  return [
    { key: 'all' as const, label: '全部', count: items.length },
    { key: 'seeding' as const, label: '做种保护', count: items.filter(i => i.status_key === 'seeding' || i.status_key === 'downloading' || i.status_key === 'disabled').length },
    { key: 'site_block' as const, label: '站方拦截', count: items.filter(i => i.status_key === 'site_block').length },
    { key: 'ready' as const, label: '已达标待清', count: items.filter(i => i.status_key === 'ready').length },
    { key: 'error' as const, label: '异常/暂停', count: items.filter(i => i.status_key === 'error').length },
  ]
})

const filteredWatchlist = computed(() => {
  const items = props.status.watchlist?.items ?? []
  if (statusFilter.value === 'all') return items
  if (statusFilter.value === 'seeding') {
    return items.filter(i => i.status_key === 'seeding' || i.status_key === 'downloading' || i.status_key === 'disabled')
  }
  return items.filter(i => i.status_key === statusFilter.value)
})

function rowKey(item: ButlerWatchItem, idx: number): string {
  return `${item.hash || item.name}-${idx}`
}

function toggleExpand(key: string) {
  expandedKey.value = expandedKey.value === key ? '' : key
}

function chipColor(item: ButlerWatchItem): string {
  if (item.status_key === 'site_block' || item.status_key === 'error') return 'error'
  if (item.status_key === 'ready') return 'success'
  if (item.status_key === 'seeding') return 'warning'
  if (item.status_key === 'downloading' || item.status_key === 'disabled') return 'info'
  return 'default'
}

function barTone(item: ButlerWatchItem): string {
  if (item.status_key === 'site_block' || item.status_key === 'error') return 'is-danger'
  if (item.status_key === 'ready') return 'is-success'
  return 'is-warn'
}
</script>

<template>
  <div class="ym-butler-stack">
    <!-- 4-column Swiss KPI row -->
    <div class="ym-butler-kpi-grid">
      <article class="ym-butler-kpi ym-butler-kpi--warn">
        <div class="ym-butler-kpi-label">H&amp;R 保护中</div>
        <div class="ym-butler-kpi-val tabular-nums">{{ status.stats.protected_total }}</div>
        <div class="ym-butler-kpi-sub tabular-nums">
          做种 {{ status.stats.seeding_count }} · 站方拦截 {{ status.stats.site_blocked_count }} · 待清 {{ status.stats.ready_count }}
        </div>
      </article>
      <article class="ym-butler-kpi ym-butler-kpi--ok">
        <div class="ym-butler-kpi-label">近期自动清理</div>
        <div class="ym-butler-kpi-val tabular-nums">{{ status.stats.recent_cleaned_count }}</div>
        <div class="ym-butler-kpi-sub">保留最近 50 条真实清理记录</div>
      </article>
      <article class="ym-butler-kpi ym-butler-kpi--sky">
        <div class="ym-butler-kpi-label">详情页核验站点</div>
        <div class="ym-butler-kpi-val tabular-nums">{{ status.stats.verify_site_count }}</div>
        <div class="ym-butler-kpi-sub">
          {{ status.policy.hr_detail_verify_enabled ? '入库查 1 次详情页 · 异常保守保护' : '详情页核验未开启' }}
        </div>
      </article>
      <article class="ym-butler-kpi ym-butler-kpi--slate">
        <div class="ym-butler-kpi-label">上次清孤儿标签</div>
        <div class="ym-butler-kpi-val tabular-nums">{{ status.stats.last_unused_tags_removed }}</div>
        <div class="ym-butler-kpi-sub">
          {{ status.policy.clean_unused_tags ? '自动保护内置与豁免/H&R 标签' : '孤儿空标签清理未开启' }}
        </div>
      </article>
    </div>

    <!-- H&R Protection Watchlist -->
    <section class="ym-butler-card">
      <div class="ym-butler-card-head">
        <div>
          <h3 class="ym-butler-card-title">H&amp;R 做种保护队列</h3>
          <p class="ym-butler-card-desc">
            实时展示真实累计做种进度（含 {{ status.policy.hr_buffer_hours }} 小时缓冲）与站方核验状态；点击任意行可展开完整判定说明
          </p>
        </div>
        <div class="ym-filter-pills">
          <button
            v-for="f in filterOptions"
            :key="f.key"
            type="button"
            class="ym-filter-pill tabular-nums"
            :class="{ 'is-active': statusFilter === f.key }"
            @click="statusFilter = f.key"
          >
            {{ f.label }} ({{ f.count }})
          </button>
        </div>
      </div>

      <div v-if="filteredWatchlist.length" class="ym-butler-table-wrap">
        <table class="ym-butler-table">
          <thead>
            <tr>
              <th>任务名称</th>
              <th>站点 / 识别来源</th>
              <th>做种进度</th>
              <th>分享率</th>
              <th>当前状态</th>
            </tr>
          </thead>
          <tbody>
            <template v-for="(item, idx) in filteredWatchlist" :key="rowKey(item, idx)">
              <tr class="is-clickable" @click="toggleExpand(rowKey(item, idx))">
                <td>
                  <div class="ym-t-name" :title="item.name">{{ item.name }}</div>
                  <div class="ym-t-meta">{{ item.rule || 'H&R 考核' }} · 点击查看判定说明</div>
                </td>
                <td>
                  <div class="ym-t-site">{{ item.site || '未知站点' }}</div>
                  <div class="ym-t-meta">{{ item.source || 'H&R' }}</div>
                </td>
                <td class="ym-prog-cell">
                  <div class="ym-prog-top tabular-nums">
                    <span>{{ item.progress_text || '-' }}</span>
                    <span>{{ item.progress_pct ?? 0 }}%</span>
                  </div>
                  <div class="ym-prog-track">
                    <div class="ym-prog-fill" :class="barTone(item)" :style="{ width: `${item.progress_pct ?? 0}%` }" />
                  </div>
                </td>
                <td class="tabular-nums">{{ item.ratio_text || '-' }}</td>
                <td>
                  <VChip size="x-small" :color="chipColor(item)" variant="tonal">
                    {{ item.status_label }}
                  </VChip>
                </td>
              </tr>
              <tr v-if="expandedKey === rowKey(item, idx)" class="ym-detail-row">
                <td colspan="5">
                  <div class="ym-reason-box">
                    <strong>判定说明：</strong>{{ item.reason || '按当前 H&R 规则安全保护中' }}
                  </div>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
      <div v-else class="ym-butler-empty">
        {{ status.watchlist.total ? '当前筛选条件下没有匹配任务。' : '当前无保护中的 H&R 任务（点击右上角「模拟演练」可立即同步最新队列）。' }}
      </div>
    </section>

    <!-- Recent Clean History -->
    <section class="ym-butler-card">
      <div class="ym-butler-card-head">
        <div>
          <h3 class="ym-butler-card-title">最近自动清理记录</h3>
          <p class="ym-butler-card-desc">仅记录真实移除的 qBittorrent 任务摘要，模拟演练不写入历史</p>
        </div>
        <VChip size="x-small" color="default" variant="tonal" class="tabular-nums">
          共 {{ status.clean_history.length }} 条
        </VChip>
      </div>
      <div v-if="status.clean_history.length" class="ym-butler-table-wrap">
        <table class="ym-butler-table">
          <thead>
            <tr>
              <th>时间</th>
              <th>任务名称</th>
              <th>站点</th>
              <th>放行原因</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(entry, idx) in status.clean_history" :key="`${entry.time}-${entry.name}-${idx}`">
              <td class="ym-t-meta tabular-nums">{{ entry.time }}</td>
              <td>
                <div class="ym-t-name" :title="entry.name">{{ entry.name }}</div>
              </td>
              <td>{{ entry.site || '未知站点' }}</td>
              <td>
                <VChip size="x-small" :color="entry.is_hr ? 'primary' : 'success'" variant="tonal">
                  {{ entry.reason }}
                </VChip>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else class="ym-butler-empty">
        暂无清理记录（演练模式不写入历史，下次真实清理后将在此展示）。
      </div>
    </section>
  </div>
</template>

<style scoped lang="scss">
.ym-butler-stack {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.ym-butler-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.ym-butler-kpi {
  position: relative;
  padding: 14px 16px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card);
  background: var(--ym-bg-subtle);

  &::before {
    position: absolute;
    inset-block: 12px;
    inset-inline-start: 0;
    inline-size: 3px;
    border-radius: 0 3px 3px 0;
    content: '';
  }

  &--warn::before { background: var(--ym-warning); }
  &--ok::before { background: var(--ym-success); }
  &--sky::before { background: var(--ym-primary); }
  &--slate::before { background: var(--ym-col-2); }
}

.ym-butler-kpi-label {
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
  font-weight: 600;
}

.ym-butler-kpi-val {
  margin-top: 4px;
  color: var(--ym-ink);
  font-size: 1.5rem;
  font-weight: 700;
  line-height: 1.2;
}

.ym-butler-kpi-sub {
  margin-top: 4px;
  color: var(--ym-ink-muted);
  font-size: 0.72rem;
  line-height: 1.35;
}

.ym-butler-card {
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card);
  background: var(--ym-bg-subtle);
  overflow: hidden;
}

.ym-butler-card-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 14px 16px;
  border-bottom: 1px solid var(--ym-border);
}

.ym-butler-card-title {
  margin: 0;
  color: var(--ym-ink);
  font-size: 0.875rem;
  font-weight: 650;
}

.ym-butler-card-desc {
  margin: 3px 0 0;
  color: var(--ym-ink-muted);
  font-size: 0.74rem;
}

.ym-filter-pills {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.ym-filter-pill {
  padding: 4px 10px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-pill);
  background: transparent;
  color: var(--ym-ink-secondary);
  cursor: pointer;
  font-size: 0.72rem;
  transition: background var(--ym-duration) var(--ym-ease), border-color var(--ym-duration) var(--ym-ease);

  &:hover {
    background: var(--ym-surface-hover);
  }

  &.is-active {
    border-color: var(--ym-primary);
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
    font-weight: 600;
  }
}

.ym-butler-table-wrap {
  overflow-x: auto;
}

.ym-butler-table {
  inline-size: 100%;
  border-collapse: collapse;
  font-size: 0.78rem;

  th {
    padding: 9px 14px;
    border-bottom: 1px solid var(--ym-border);
    color: var(--ym-ink-muted);
    font-size: 0.72rem;
    font-weight: 600;
    text-align: left;
    white-space: nowrap;
  }

  td {
    padding: 10px 14px;
    border-bottom: 1px solid var(--ym-border);
    color: var(--ym-ink);
    vertical-align: middle;
  }

  tbody tr:last-child td {
    border-bottom: none;
  }

  tbody tr.is-clickable {
    cursor: pointer;
    transition: background var(--ym-duration) var(--ym-ease);

    &:hover {
      background: var(--ym-surface-hover);
    }
  }
}

.ym-t-name {
  max-inline-size: 290px;
  overflow: hidden;
  color: var(--ym-ink);
  font-weight: 550;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-t-site {
  color: var(--ym-ink);
  font-weight: 550;
}

.ym-t-meta {
  color: var(--ym-ink-muted);
  font-size: 0.71rem;
}

.ym-prog-cell {
  min-inline-size: 148px;
}

.ym-prog-top {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 4px;
  color: var(--ym-ink-secondary);
  font-size: 0.72rem;
}

.ym-prog-track {
  block-size: 5px;
  border-radius: var(--ym-radius-pill);
  background: var(--ym-border);
  overflow: hidden;
}

.ym-prog-fill {
  block-size: 100%;
  border-radius: var(--ym-radius-pill);

  &.is-warn { background: var(--ym-warning); }
  &.is-success { background: var(--ym-success); }
  &.is-danger { background: var(--ym-danger); }
}

.ym-detail-row td {
  padding: 8px 14px 12px;
  background: var(--ym-surface);
}

.ym-reason-box {
  padding: 8px 12px;
  border-inline-start: 2px solid var(--ym-primary);
  border-radius: 6px;
  background: var(--ym-bg-subtle);
  color: var(--ym-ink-secondary);
  font-size: 0.76rem;
  line-height: 1.5;
}

.ym-butler-empty {
  padding: 24px 16px;
  color: var(--ym-ink-muted);
  font-size: 0.8rem;
  text-align: center;
}

@media (max-width: 820px) {
  .ym-butler-kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>

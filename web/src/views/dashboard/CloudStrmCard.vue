<script setup lang="ts">
import api from '@/api'
import { formatFileSize } from '@/@core/utils/formatters'
import { useBackground } from '@/composables/useBackground'

interface CloudSummary {
  id: string
  name?: string
  provider?: string
  disabled?: boolean
}

interface CloudQuota {
  total?: number
  used?: number
}

interface StrmOverviewResp {
  total_strm?: number
  strm_total?: number
  accounts?: CloudSummary[]
  quotas?: Record<string, CloudQuota>
  cache?: { hits?: number; misses?: number }
  linked_delete_pending?: number
}

const props = withDefaults(defineProps<{ allowRefresh?: boolean }>(), { allowRefresh: true })
const { useDataRefresh } = useBackground()

const overview = ref<StrmOverviewResp>({})

const clouds = computed(() => overview.value.accounts ?? [])
const onlineCount = computed(() => clouds.value.filter(c => !c.disabled).length)
const strmTotal = computed(() => overview.value.total_strm ?? overview.value.strm_total ?? 0)
const pendingDelete = computed(() => overview.value.linked_delete_pending ?? 0)
const hitRateText = computed(() => {
  const hits = overview.value.cache?.hits ?? 0
  const misses = overview.value.cache?.misses ?? 0
  const sum = hits + misses
  if (sum === 0) return '待命中'
  return `${((hits / sum) * 100).toFixed(1)}%`
})

const loadFailed = ref(false)

const cloudTiles = computed(() => {
  const quotas = overview.value.quotas ?? {}
  const mapped = clouds.value.map((acc, idx) => {
    const q = acc.id ? quotas[acc.id] : undefined
    const total = Number(q?.total ?? 0)
    const used = Number(q?.used ?? 0)
    const free = Math.max(0, total - used)
    const hasQuota = total > 0
    const percent = hasQuota ? Math.min(100, Math.round((used / total) * 100)) : 0
    const tone = percent >= 95 ? 'danger' : percent >= 82 ? 'warn' : 'primary'
    const priority = acc.disabled ? 0 : tone === 'danger' ? 1 : tone === 'warn' ? 2 : 3
    return {
      key: acc.id || `${acc.name}-${idx}`,
      label: formatCloudName(acc),
      online: !acc.disabled,
      hasQuota,
      free,
      total,
      percent,
      tone,
      priority,
      idx,
    }
  })
  return mapped
    .sort((a, b) => a.priority - b.priority || a.idx - b.idx)
    .slice(0, 2)
})

const hiddenCloudCount = computed(() => Math.max(0, clouds.value.length - 2))

function formatCloudName(c: CloudSummary) {
  if (c.name?.trim()) return c.name.trim()
  const p = (c.provider ?? '').toLowerCase()
  if (p.includes('quark')) return '夸克网盘'
  if (p.includes('139') || p.includes('cmcc') || p.includes('mobile')) return '移动云盘'
  if (p.includes('115')) return '115 网盘'
  if (p.includes('ali')) return '阿里云盘'
  return c.provider || '网盘'
}

async function loadCloudSummary() {
  if (!props.allowRefresh) return
  try {
    const data = await api.get<StrmOverviewResp>('strm/overview', { feedback: 'silent' })
    if (data && typeof data === 'object') {
      overview.value = data
      loadFailed.value = false
    }
  } catch {
    loadFailed.value = true
  }
}

useDataRefresh('dashboard-cloud-strm', loadCloudSummary, 30000, true)
</script>

<template>
  <VCard class="ym-strm-card dashboard-grid-fill">
    <VCardItem class="pb-1">
      <VCardTitle class="d-flex align-center justify-space-between gap-2">
        <span class="text-h6 font-weight-semibold">网盘空间与 302</span>
        <VBtn size="small" variant="text" color="primary" to="/strm" class="tabular-nums">
          STRM {{ strmTotal.toLocaleString() }} · {{ hitRateText }} →
        </VBtn>
      </VCardTitle>
    </VCardItem>

    <VCardText class="ym-strm-body">
      <!-- Zero-Bar Pure Typographic Cloud Quota Tiles -->
      <div v-if="cloudTiles.length > 0" class="ym-cloud-grid tabular-nums" :class="{ 'is-single': cloudTiles.length === 1 }">
        <div v-for="tile in cloudTiles" :key="tile.key" class="ym-cloud-tile">
          <div class="ym-cloud-tile-top">
            <span class="ym-cloud-name">
              <i class="ym-strm-dot" :class="{ 'ym-strm-dot--on': tile.online }" />
              {{ tile.label }}
            </span>
            <span v-if="tile.hasQuota" class="ym-pct-pill" :class="`ym-pct-pill--${tile.tone}`">
              {{ tile.percent }}%
            </span>
            <span v-else class="ym-pct-pill ym-pct-pill--muted">{{ tile.online ? '在线' : '停用' }}</span>
          </div>

          <div v-if="tile.hasQuota" class="ym-cloud-main">
            <strong :class="{ 'is-warn': tile.tone === 'danger' || tile.tone === 'warn' }">
              {{ formatFileSize(tile.free) }}
            </strong>
            <span>可用</span>
          </div>
          <div v-else class="ym-cloud-main">
            <strong>302</strong>
            <span>直连就绪</span>
          </div>

          <div class="ym-cloud-sub">
            <template v-if="tile.hasQuota">总计 {{ formatFileSize(tile.total) }}</template>
            <template v-else>{{ tile.online ? '通道在线' : '已停用' }}</template>
          </div>
        </div>
      </div>

      <div v-else-if="loadFailed" class="ym-strm-empty">
        <span>网盘与 302 状态拉取失败</span>
        <VBtn size="x-small" variant="tonal" color="primary" class="mt-2" @click="loadCloudSummary">重试</VBtn>
      </div>

      <div v-else class="ym-strm-empty">
        暂未配置网盘账号，前往工作台接入 115 / 移动 / 夸克 / 阿里网盘。
      </div>

      <div class="ym-strm-footer tabular-nums">
        <span>
          通道 {{ onlineCount }} / {{ clouds.length }} 在线
          <template v-if="hiddenCloudCount > 0"> · 另有 {{ hiddenCloudCount }} 盘</template>
        </span>
        <VBtn
          v-if="loadFailed && cloudTiles.length > 0"
          size="x-small"
          variant="text"
          color="warning"
          class="px-1"
          @click="loadCloudSummary"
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
  gap: 0.625rem;
  padding-block: 0.375rem 0.875rem;
}

.ym-cloud-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0.75rem;
  flex: 1 1 auto;

  &.is-single {
    grid-template-columns: 1fr;
  }
}

.ym-cloud-tile {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 0.3125rem;
  padding: 0.6875rem 0.8125rem;
  border: 1px solid var(--ym-border);
  border-radius: 0.6875rem;
  background: var(--ym-surface-2);
  min-inline-size: 0;
}

.ym-cloud-tile-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.ym-cloud-name {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--ym-ink);
  font-size: var(--ym-text-sm, 13px);
  font-weight: 650;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.ym-pct-pill {
  padding: 2px 7px;
  border-radius: 999px;
  font-size: var(--ym-text-xs, 12px);
  font-weight: 700;
  flex-shrink: 0;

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
    background: var(--ym-surface);
    color: var(--ym-ink-muted);
  }
}

.ym-cloud-main {
  display: flex;
  align-items: baseline;
  gap: 0.3125rem;

  strong {
    color: var(--ym-ink);
    font-size: 1.375rem;
    font-weight: 760;
    letter-spacing: -0.025em;
    line-height: 1.15;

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
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.ym-strm-dot {
  inline-size: 7px;
  block-size: 7px;
  border-radius: 999px;
  background: var(--ym-ink-muted);
  flex-shrink: 0;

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
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
}

.ym-strm-pending--warn {
  color: var(--ym-warning);
  font-weight: 600;
}
</style>

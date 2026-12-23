<script setup lang="ts">
import api, { isApiRequestCancellation } from '@/api'
import { useKeepAliveRefresh } from '@/composables/useKeepAliveRefresh'
import { getProxyImageUrl } from '@/utils/imageUtils'
import noImage from '@images/no-image.jpeg'
import DashboardCardError from './DashboardCardError.vue'

interface SubscribeSummary {
  id: number
  name: string
  year?: string
  type?: string
  season?: number
  poster?: string
  total_episode?: number
  lack_episode?: number
  state?: string
}

const items = ref<SubscribeSummary[]>([])
const loading = ref(true)
const hasLoaded = ref(false)
const loadFailed = ref(false)
const retrying = ref(false)

const sortedItems = computed(() => {
  const rank = (s?: string) => (s === 'R' ? 0 : s === 'N' ? 1 : s === 'S' ? 2 : 3)
  return [...items.value]
    .sort((a, b) => rank(a.state) - rank(b.state))
    .slice(0, 6)
})

const activeCount = computed(() => items.value.filter(i => i.state === 'R' || i.state === 'N').length)

function posterSrc(item: SubscribeSummary) {
  if (!item.poster) return noImage
  return getProxyImageUrl(item.poster, { maxWidth: 120, quality: 80 })
}

function progressInfo(item: SubscribeSummary) {
  const total = Number(item.total_episode ?? 0)
  const lack = Math.max(0, Number(item.lack_episode ?? 0))
  if (item.type === '电影') {
    return {
      label: item.state === 'R' ? '检索中' : '已订阅',
      percent: item.state === 'C' ? 100 : null,
    }
  }
  if (total <= 0) {
    return { label: '连载中', percent: null }
  }
  const done = Math.max(0, total - lack)
  return {
    label: `${done} / ${total} 集`,
    percent: Math.min(100, Math.round((done / total) * 100)),
  }
}

function stateLabel(state?: string) {
  if (state === 'R') return '追更'
  if (state === 'N') return '新剧'
  if (state === 'P' || state === 'S') return '休眠'
  return '待命'
}

async function loadSubscribes() {
  retrying.value = loadFailed.value
  try {
    const res = await api.get<SubscribeSummary[]>('subscribe/', { feedback: 'silent' })
    items.value = Array.isArray(res) ? res : []
    hasLoaded.value = true
    loadFailed.value = false
  } catch (error) {
    if (isApiRequestCancellation(error)) return
    loadFailed.value = true
  } finally {
    loading.value = false
    retrying.value = false
  }
}

const { refresh } = useKeepAliveRefresh(loadSubscribes)
onMounted(refresh)
</script>

<template>
  <VCard class="ym-sub-card">
    <div class="ym-sub-head">
      <div class="ym-sub-title-wrap">
        <span class="ym-sub-title">追剧订阅进度</span>
        <span v-if="hasLoaded" class="ym-sub-count tabular-nums">{{ activeCount }} / {{ items.length }}</span>
        <span v-else class="ym-sub-count tabular-nums">—</span>
      </div>
      <div class="d-flex align-center gap-2">
        <DashboardCardError
          v-if="loadFailed && hasLoaded"
          mode="stale"
          :loading="retrying"
          @retry="loadSubscribes"
        />
        <VBtn size="small" variant="text" color="primary" to="/subscribe/tv">管理</VBtn>
      </div>
    </div>

    <div class="ym-sub-body">
      <!-- Zero-Bar Clean Typographic List with Percentage Badge -->
      <template v-if="sortedItems.length > 0">
        <RouterLink
          v-for="item in sortedItems"
          :key="item.id"
          :to="item.type === '电影' ? '/subscribe/movie' : '/subscribe/tv'"
          class="ym-sub-row"
        >
          <div class="ym-sub-left">
            <VImg :src="posterSrc(item)" :alt="item.name" class="ym-sub-poster" cover />
            <div class="ym-sub-info">
              <div class="ym-sub-name-row">
                <span class="ym-sub-name">{{ item.name }}</span>
                <span v-if="item.season && item.season > 0" class="ym-sub-season">
                  S{{ String(item.season).padStart(2, '0') }}
                </span>
              </div>
              <div class="ym-sub-ep tabular-nums">{{ progressInfo(item).label }}</div>
            </div>
          </div>

          <div class="ym-sub-right tabular-nums">
            <span v-if="progressInfo(item).percent !== null" class="ym-sub-pct">
              {{ progressInfo(item).percent }}%
            </span>
            <span class="ym-sub-state" :class="{ 'is-active': item.state === 'R' || item.state === 'N' }">
              {{ stateLabel(item.state) }}
            </span>
          </div>
        </RouterLink>
      </template>

      <DashboardCardError
        v-else-if="loadFailed && !hasLoaded"
        title="订阅列表加载失败"
        subtitle="暂未拉取到追剧进度，点击重试恢复"
        :loading="retrying"
        @retry="loadSubscribes"
      />

      <div v-else-if="!loading" class="ym-sub-empty">
        <VIcon icon="mdi-television-classic" size="26" class="mb-1" />
        <span>暂无订阅</span>
        <VBtn size="small" variant="tonal" color="primary" to="/discover" class="mt-1">去探索发现</VBtn>
      </div>
    </div>
  </VCard>
</template>

<style lang="scss" scoped>
.ym-sub-card {
  display: flex;
  flex-direction: column;
  block-size: 100%;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card, 14px);
  background: var(--ym-surface);
  overflow: hidden;
  min-inline-size: 0;
}

.ym-sub-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 13px 16px 10px;
  border-block-end: 1px solid var(--ym-border);
}

.ym-sub-title-wrap {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ym-sub-title {
  color: var(--ym-ink);
  font-size: var(--ym-text-md, 15px);
  font-weight: 700;
}

.ym-sub-count {
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-sm, 13px);
}

.ym-sub-body {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  padding: 6px 14px 10px;
  overflow-y: auto;
  min-block-size: 0;
}

.ym-sub-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
  padding: 0.5625rem 0.375rem;
  border-block-end: 1px solid var(--ym-border);
  border-radius: 0;
  background: transparent;
  color: inherit;
  text-decoration: none;
  transition: background-color 140ms ease;

  &:last-child {
    border-block-end: 0;
  }

  &:hover {
    background: var(--ym-surface-hover);
    border-radius: 0.5rem;
  }

  &:focus-visible {
    outline: 2px solid var(--ym-primary);
    outline-offset: -2px;
    border-radius: 0.5rem;
  }
}

.ym-sub-left {
  display: flex;
  align-items: center;
  gap: 0.6875rem;
  min-inline-size: 0;
}

.ym-sub-poster {
  flex-shrink: 0;
  inline-size: 2.125rem;
  block-size: 2.875rem;
  border-radius: 0.375rem;
  background: var(--ym-surface);
}

.ym-sub-info {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-inline-size: 0;
}

.ym-sub-name-row {
  display: flex;
  align-items: baseline;
  gap: 6px;
  min-inline-size: 0;
}

.ym-sub-name {
  overflow: hidden;
  color: var(--ym-ink);
  font-size: var(--ym-text-base, 14px);
  font-weight: 650;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-sub-season {
  flex-shrink: 0;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
}

.ym-sub-ep {
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
}

.ym-sub-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.ym-sub-pct {
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--ym-primary-soft);
  color: var(--ym-primary);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 700;
}

.ym-sub-state {
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);

  &.is-active {
    color: var(--ym-success);
    font-weight: 600;
  }
}

.ym-sub-empty {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-base, 14px);
}
</style>

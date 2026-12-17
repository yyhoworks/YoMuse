<script setup lang="ts">
import { useWindowSize } from '@vueuse/core'
import { isMusicEnabled } from '@/utils/musicFeature'
import api from '@/api'
import type { TransferHistory } from '@/api/types'
import noImage from '@images/no-image.jpeg'
import { formatDateDifference, formatFileSize } from '@/@core/utils/formatters'
import { useI18n } from 'vue-i18n'
import { formatMusicAudioSpecs } from '@/utils/music'
import { useKeepAliveRefresh } from '@/composables/useKeepAliveRefresh'
import { getProxyImageUrl } from '@/utils/imageUtils'

const props = withDefaults(defineProps<{ failedCount?: number }>(), { failedCount: 0 })
const musicEnabled = computed(isMusicEnabled)
const { t } = useI18n()
const { width: viewportWidth } = useWindowSize()

// 拉取最新 10 条入库记录，按视口宽度自适应单行 10 / 8 / 6 列紧凑海报墙。
const RECENT_IMPORT_LIMIT = 10

const recentImports = ref<TransferHistory[]>([])

const gridColumns = computed(() => {
  const w = viewportWidth.value
  if (w >= 1280) return 8
  if (w >= 900) return 6
  if (w >= 600) return 3
  return 2
})

const displayLimit = computed(() => (viewportWidth.value >= 900 ? gridColumns.value : 6))

const visibleImports = computed(() =>
  recentImports.value
    .filter(item => musicEnabled.value || item.type !== '音乐')
    .slice(0, displayLimit.value),
)

const posterGridStyle = computed(() => ({
  gridTemplateColumns: `repeat(${gridColumns.value}, minmax(0, 1fr))`,
}))

async function loadRecentImports() {
  try {
    const response = await api.get<{ list?: TransferHistory[] }>('history/transfer', {
      params: { page: 1, count: RECENT_IMPORT_LIMIT, status: true },
    })
    recentImports.value = (response.list ?? []).slice(0, RECENT_IMPORT_LIMIT)
  } catch (error) {
    console.error(error)
  }
}

function getPosterUrl(item: TransferHistory) {
  if (!item.image) return noImage

  return getProxyImageUrl(item.image, { maxWidth: 260, quality: 82 })
}

function getImportMeta(item: TransferHistory) {
  const values = [item.type, item.seasons, item.episodes]
  if (item.type === '音乐') values.push(formatMusicAudioSpecs(item))
  const fileSize = Number(item.src_fileitem?.size ?? 0)
  if (fileSize > 0) values.push(formatFileSize(fileSize))

  return values.filter(Boolean).join(' · ')
}

const { refresh: refreshRecentImports } = useKeepAliveRefresh(loadRecentImports)

onMounted(refreshRecentImports)
</script>

<template>
  <VCard class="ym-recent-wall">
    <div class="ym-recent-head">
      <div class="ym-recent-title-wrap">
        <span class="ym-recent-title">{{ t('dashboard.recentImports') }}</span>
        <span v-if="visibleImports.length > 0" class="ym-recent-count tabular-nums">{{ visibleImports.length }}</span>
        <RouterLink v-if="props.failedCount > 0" to="/history" class="ym-recent-alert tabular-nums">
          {{ props.failedCount }} 失败待处理
        </RouterLink>
      </div>
      <VBtn size="x-small" variant="text" color="primary" to="/history">{{ t('dashboard.viewAll') }}</VBtn>
    </div>

    <div class="ym-recent-body">
      <div v-if="visibleImports.length > 0" class="ym-poster-grid" :style="posterGridStyle">
        <RouterLink
          v-for="item in visibleImports"
          :key="item.id"
          to="/history"
          class="ym-poster-card"
        >
          <div class="ym-poster-frame">
            <VImg :src="getPosterUrl(item)" :alt="item.title" class="ym-poster-img" cover />
            <span v-if="item.episodes || item.seasons" class="ym-poster-badge ym-mono tabular-nums">
              {{ [item.seasons, item.episodes].filter(Boolean).join('') }}
            </span>
          </div>
          <div class="ym-poster-info">
            <div class="ym-poster-name" :title="item.title">
              {{ item.title }}<span v-if="item.year"> ({{ item.year }})</span>
            </div>
            <div class="ym-poster-meta">{{ getImportMeta(item) }}</div>
            <div class="ym-poster-time">
              <span>{{ item.date ? formatDateDifference(item.date) : '' }}</span>
              <VIcon icon="mdi-check-circle" color="success" size="12" />
            </div>
          </div>
        </RouterLink>
      </div>

      <div v-else class="ym-recent-empty">
        <VIcon icon="mdi-movie-open-plus-outline" size="26" />
        <span>{{ t('dashboard.noRecentImports') }}</span>
      </div>
    </div>
  </VCard>
</template>

<style lang="scss" scoped>
.ym-recent-wall {
  display: flex;
  flex-direction: column;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card, 14px);
  background: var(--ym-surface);
  overflow: hidden;
  min-inline-size: 0;
}

.ym-recent-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 11px 16px 9px;
  border-block-end: 1px solid var(--ym-border);
}

.ym-recent-title-wrap {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ym-recent-title {
  color: var(--ym-ink);
  font-size: var(--ym-text-md, 15px);
  font-weight: 700;
}

.ym-recent-count {
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--ym-surface-2);
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 600;
}

.ym-recent-alert {
  padding: 2px 9px;
  border-radius: 999px;
  background: color-mix(in srgb, var(--ym-warning) 16%, transparent);
  color: var(--ym-warning);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 600;
  text-decoration: none;
  transition: background-color 140ms ease;

  &:hover {
    background: color-mix(in srgb, var(--ym-warning) 24%, transparent);
  }
}

.ym-recent-body {
  padding: 12px 16px 14px;
}

.ym-poster-grid {
  display: grid;
  gap: 12px;
}

.ym-poster-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  color: inherit;
  text-decoration: none;
  min-inline-size: 0;
  transition: transform 160ms cubic-bezier(0.22, 1, 0.36, 1);

  &:hover {
    transform: translateY(-2px);

    .ym-poster-frame {
      border-color: var(--ym-primary);
    }
  }
}

.ym-poster-frame {
  position: relative;
  aspect-ratio: 2 / 3;
  border: 1px solid var(--ym-border);
  border-radius: 9px;
  background: var(--ym-surface-2);
  overflow: hidden;
  transition: border-color 150ms ease;
}

.ym-poster-img {
  inline-size: 100%;
  block-size: 100%;
}

.ym-poster-badge {
  position: absolute;
  inset-inline-end: 6px;
  inset-block-end: 6px;
  padding: 2px 6px;
  border-radius: 5px;
  background: var(--ym-glass);
  color: var(--ym-ink);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 650;
  backdrop-filter: blur(8px);
}

.ym-poster-info {
  min-inline-size: 0;
}

.ym-poster-name {
  overflow: hidden;
  color: var(--ym-ink);
  font-size: var(--ym-text-sm, 13px);
  font-weight: 650;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-poster-meta {
  overflow: hidden;
  margin-block-start: 2px;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-poster-time {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-block-start: 2px;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
}

.ym-recent-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  flex-direction: column;
  gap: 8px;
  min-block-size: 120px;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-base, 14px);
}
</style>

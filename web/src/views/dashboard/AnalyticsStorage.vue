<script setup lang="ts">
import api from '@/api'
import type { Storage } from '@/api/types'
import { formatDashboardFileSize, useAnimatedDashboardNumber } from '@/composables/useDashboardMotion'
import { useI18n } from 'vue-i18n'
import { useKeepAliveRefresh } from '@/composables/useKeepAliveRefresh'
import DashboardCardError from './DashboardCardError.vue'

interface StorageVolumeItem {
  label: string
  path: string
  total: number
  used: number
  free: number
  percent: number
}

interface StorageWithVolumes extends Storage {
  free_storage?: number
  volumes?: StorageVolumeItem[]
}

const { t } = useI18n()

const storage = ref(0)
const used = ref(0)
const volumes = ref<StorageVolumeItem[]>([])
const hasLoaded = ref(false)
const loadFailed = ref(false)
const retrying = ref(false)

const usedPercent = computed(() => {
  const percent = Math.round((used.value / (storage.value || 1)) * 1000) / 10
  return Math.min(Math.max(percent, 0), 100)
})

const animatedStorage = useAnimatedDashboardNumber(storage, { duration: 900 })
const animatedUsed = useAnimatedDashboardNumber(used, { delay: 60, duration: 820 })
const animatedUsedPercent = useAnimatedDashboardNumber(usedPercent, { delay: 80, duration: 780 })

const animatedStorageText = computed(() => formatDashboardFileSize(animatedStorage.value, 2, storage.value))
const animatedUsedText = computed(() => formatDashboardFileSize(animatedUsed.value, 2, used.value))
const available = computed(() => Math.max(0, storage.value - used.value))
const availableText = computed(() => formatDashboardFileSize(available.value, 2, available.value))
const animatedUsedPercentValue = computed(() => Math.round(animatedUsedPercent.value * 10) / 10)
const animatedUsedPercentText = computed(() => animatedUsedPercentValue.value.toFixed(1))

// SVG ring geometry (r = 36, circumference ≈ 226.19)
const RING_CIRC = 2 * Math.PI * 36
const ringDashOffset = computed(() => (RING_CIRC * (1 - animatedUsedPercentValue.value / 100)).toFixed(1))
const ringToneClass = computed(() => {
  if (animatedUsedPercentValue.value >= 92) return 'is-danger'
  if (animatedUsedPercentValue.value >= 82) return 'is-warn'
  return 'is-primary'
})

async function getStorage() {
  retrying.value = loadFailed.value
  try {
    const res: StorageWithVolumes = await api.get('dashboard/storage', { feedback: 'silent' })
    storage.value = Number(res.total_storage) || 0
    used.value = Number(res.used_storage) || 0
    volumes.value = Array.isArray(res.volumes) ? res.volumes.slice(0, 5) : []
    hasLoaded.value = true
    loadFailed.value = false
  } catch {
    loadFailed.value = true
  } finally {
    retrying.value = false
  }
}

const { refresh: refreshStorage } = useKeepAliveRefresh(getStorage)
onMounted(refreshStorage)
</script>

<template>
  <VCard class="ym-storage-card dashboard-grid-fill">
    <VCardItem class="pb-1">
      <VCardTitle class="d-flex align-center justify-space-between gap-2">
        <span>{{ t('dashboard.storage') }}</span>
        <DashboardCardError
          v-if="loadFailed && hasLoaded"
          mode="stale"
          :loading="retrying"
          @retry="getStorage"
        />
        <span v-else-if="loadFailed" class="ym-storage-meta">状态异常</span>
        <span v-else class="ym-storage-meta tabular-nums">{{ t('storage.usedPercent', { percent: animatedUsedPercentText }) }}</span>
      </VCardTitle>
    </VCardItem>

    <VCardText class="ym-storage-body">
      <DashboardCardError
        v-if="loadFailed && !hasLoaded"
        title="存储卷状态拉取失败"
        subtitle="暂未获取到磁盘容量，点击重试恢复"
        :loading="retrying"
        @retry="getStorage"
      />
      <div v-else class="ym-storage-ring-layout">
        <svg class="ym-storage-ring" viewBox="0 0 90 90" aria-hidden="true">
          <circle cx="45" cy="45" r="36" class="ym-ring-track" />
          <circle
            cx="45"
            cy="45"
            r="36"
            class="ym-ring-arc"
            :class="ringToneClass"
            :stroke-dasharray="RING_CIRC.toFixed(1)"
            :stroke-dashoffset="ringDashOffset"
            transform="rotate(-90 45 45)"
          />
          <text x="45" y="50" text-anchor="middle" class="ym-ring-text tabular-nums">
            {{ Math.round(animatedUsedPercentValue) }}%
          </text>
        </svg>

        <div class="ym-storage-info">
          <h5 class="ym-storage-value tabular-nums">{{ animatedStorageText }}</h5>
          <div class="ym-storage-caption tabular-nums">
            {{
              t('dashboard.storageSummary', {
                available: availableText,
                total: animatedStorageText,
                used: animatedUsedText,
              })
            }}
          </div>
          <div v-if="volumes.length > 1" class="ym-storage-vols tabular-nums">
            <span
              v-for="vol in volumes"
              :key="vol.path"
              class="ym-vol-chip"
              :class="{ 'is-warn': vol.percent >= 82 }"
              :title="`${vol.path}：可用 ${formatDashboardFileSize(vol.free, 1, vol.free)} / 总计 ${formatDashboardFileSize(vol.total, 1, vol.total)}`"
            >
              {{ vol.label }} {{ Math.round(vol.percent) }}%
            </span>
          </div>
        </div>
      </div>
    </VCardText>
  </VCard>
</template>

<style lang="scss" scoped>
.ym-storage-card {
  display: flex;
  flex-direction: column;
  block-size: 100%;
  min-block-size: 11rem;
}

.ym-storage-meta {
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-sm, 0.8125rem);
  font-weight: 500;
}

.ym-storage-body {
  display: flex;
  flex: 1 1 auto;
  align-items: center;
  padding-block: 0.375rem 0.875rem;
}

.ym-storage-ring-layout {
  display: flex;
  align-items: center;
  gap: 1.125rem;
  inline-size: 100%;
  min-inline-size: 0;
}

.ym-storage-ring {
  flex-shrink: 0;
  inline-size: 5.75rem;
  block-size: 5.75rem;
}

.ym-ring-track {
  fill: none;
  stroke: var(--ym-surface-2);
  stroke-width: 8;
}

.ym-ring-arc {
  fill: none;
  stroke-linecap: round;
  stroke-width: 8;
  transition: stroke-dashoffset 280ms ease;

  &.is-primary { stroke: var(--ym-primary); }
  &.is-warn { stroke: var(--ym-warning); }
  &.is-danger { stroke: var(--ym-danger); }
}

.ym-ring-text {
  fill: var(--ym-ink);
  font-size: 17px;
  font-weight: 780;
}

.ym-storage-info {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  gap: 6px;
  min-inline-size: 0;
}

.ym-storage-value {
  margin: 0;
  color: var(--ym-ink);
  font-size: clamp(1.55rem, 1.85vw, 1.9rem);
  font-weight: 760;
  line-height: 1.15;
}

.ym-storage-caption {
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-sm, 13px);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.ym-storage-vols {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-block-start: 3px;
}

.ym-vol-chip {
  padding: 2px 8px;
  border: 1px solid var(--ym-border);
  border-radius: 6px;
  background: var(--ym-surface-2);
  color: var(--ym-ink-secondary);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 550;
  white-space: nowrap;

  &.is-warn {
    border-color: color-mix(in srgb, var(--ym-warning) 45%, var(--ym-border));
    color: var(--ym-warning);
  }
}
</style>

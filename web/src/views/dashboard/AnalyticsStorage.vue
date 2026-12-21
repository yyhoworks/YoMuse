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
const selectedVolumePath = ref<string | null>(null)
const hasLoaded = ref(false)
const loadFailed = ref(false)
const retrying = ref(false)

const activeVolume = computed(() =>
  selectedVolumePath.value ? volumes.value.find(v => v.path === selectedVolumePath.value) ?? null : null,
)
const displayTotal = computed(() => (activeVolume.value ? activeVolume.value.total : storage.value))
const displayUsed = computed(() => (activeVolume.value ? activeVolume.value.used : used.value))

const usedPercent = computed(() => {
  const percent = Math.round((displayUsed.value / (displayTotal.value || 1)) * 1000) / 10
  return Math.min(Math.max(percent, 0), 100)
})

const animatedStorage = useAnimatedDashboardNumber(displayTotal, { duration: 900 })
const animatedUsed = useAnimatedDashboardNumber(displayUsed, { delay: 60, duration: 820 })
const animatedUsedPercent = useAnimatedDashboardNumber(usedPercent, { delay: 80, duration: 780 })

const animatedStorageText = computed(() => formatDashboardFileSize(animatedStorage.value, 2, displayTotal.value))
const animatedUsedText = computed(() => formatDashboardFileSize(animatedUsed.value, 2, displayUsed.value))
const available = computed(() => Math.max(0, displayTotal.value - displayUsed.value))
const availableText = computed(() => formatDashboardFileSize(available.value, 2, available.value))
const animatedUsedPercentValue = computed(() => Math.round(animatedUsedPercent.value * 10) / 10)
const animatedUsedPercentText = computed(() => animatedUsedPercentValue.value.toFixed(1))

// Precision 28-tick outer dial + inner SVG ring (viewBox 96x96, r = 34)
const RING_RADIUS = 34
const RING_CIRC = 2 * Math.PI * RING_RADIUS
const TICK_COUNT = 28
const ringTicks = Array.from({ length: TICK_COUNT }, (_, idx) => {
  const rad = ((-90 + (idx * 360) / TICK_COUNT) * Math.PI) / 180
  return {
    idx,
    x1: (48 + Math.cos(rad) * 42.5).toFixed(1),
    y1: (48 + Math.sin(rad) * 42.5).toFixed(1),
    x2: (48 + Math.cos(rad) * 45.6).toFixed(1),
    y2: (48 + Math.sin(rad) * 45.6).toFixed(1),
  }
})

const litTickCount = computed(() => Math.round((animatedUsedPercentValue.value / 100) * TICK_COUNT))
const ringDashOffset = computed(() => (RING_CIRC * (1 - animatedUsedPercentValue.value / 100)).toFixed(1))
const ringToneClass = computed(() => {
  if (animatedUsedPercentValue.value >= 92) return 'is-danger'
  if (animatedUsedPercentValue.value >= 82) return 'is-warn'
  return 'is-primary'
})

function toggleVolume(path: string) {
  selectedVolumePath.value = selectedVolumePath.value === path ? null : path
}

async function getStorage() {
  retrying.value = loadFailed.value
  try {
    const res: StorageWithVolumes = await api.get('dashboard/storage', { feedback: 'silent' })
    storage.value = Number(res.total_storage) || 0
    used.value = Number(res.used_storage) || 0
    volumes.value = Array.isArray(res.volumes) ? res.volumes.slice(0, 5) : []
    if (selectedVolumePath.value && !volumes.value.some(v => v.path === selectedVolumePath.value)) {
      selectedVolumePath.value = null
    }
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
        <span v-else class="ym-storage-meta tabular-nums">
          {{ t('storage.usedPercent', { percent: animatedUsedPercentText }) }}
        </span>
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
        <svg class="ym-storage-ring" viewBox="0 0 96 96" aria-hidden="true">
          <line
            v-for="tick in ringTicks"
            :key="tick.idx"
            :x1="tick.x1"
            :y1="tick.y1"
            :x2="tick.x2"
            :y2="tick.y2"
            class="ym-ring-tick"
            :class="tick.idx < litTickCount ? ringToneClass : ''"
          />
          <circle cx="48" cy="48" :r="RING_RADIUS" class="ym-ring-track" />
          <circle
            cx="48"
            cy="48"
            :r="RING_RADIUS"
            class="ym-ring-arc"
            :class="ringToneClass"
            :stroke-dasharray="RING_CIRC.toFixed(1)"
            :stroke-dashoffset="ringDashOffset"
            transform="rotate(-90 48 48)"
          />
          <text x="48" y="51" text-anchor="middle" class="ym-ring-text tabular-nums">
            {{ Math.round(animatedUsedPercentValue) }}%
          </text>
          <text v-if="activeVolume" x="48" y="62" text-anchor="middle" class="ym-ring-sub">
            {{ activeVolume.label }}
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
            <button
              v-for="vol in volumes"
              :key="vol.path"
              type="button"
              class="ym-vol-chip"
              :class="{
                'is-warn': vol.percent >= 82,
                'is-active': selectedVolumePath === vol.path,
              }"
              :aria-pressed="selectedVolumePath === vol.path"
              :title="`${vol.path}：可用 ${formatDashboardFileSize(vol.free, 1, vol.free)} / 总计 ${formatDashboardFileSize(vol.total, 1, vol.total)}（点击聚焦单卷，再次点击恢复总计）`"
              @click="toggleVolume(vol.path)"
            >
              {{ vol.label }} {{ Math.round(vol.percent) }}%
            </button>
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
  inline-size: 6rem;
  block-size: 6rem;
}

.ym-ring-tick {
  stroke: var(--ym-border-strong);
  stroke-width: 1.2;
  stroke-linecap: round;
  opacity: 0.55;

  &.is-primary {
    stroke: var(--ym-primary);
    opacity: 0.88;
  }

  &.is-warn {
    stroke: var(--ym-warning);
    opacity: 0.92;
  }

  &.is-danger {
    stroke: var(--ym-danger);
    opacity: 0.95;
  }
}

.ym-ring-track {
  fill: none;
  stroke: var(--ym-surface-2);
  stroke-width: 7.5;
}

.ym-ring-arc {
  fill: none;
  stroke-linecap: round;
  stroke-width: 7.5;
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

.ym-ring-sub {
  fill: var(--ym-ink-muted);
  font-size: 8.5px;
  font-weight: 600;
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
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ym-border-strong);
    color: var(--ym-ink);
  }

  &:focus-visible {
    outline: 2px solid var(--ym-primary);
    outline-offset: 2px;
  }

  &.is-active {
    border-color: color-mix(in srgb, var(--ym-primary) 50%, var(--ym-border));
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
  }

  &.is-warn {
    border-color: color-mix(in srgb, var(--ym-warning) 45%, var(--ym-border));
    color: var(--ym-warning);
  }
}
</style>

<script setup lang="ts">
import api from '@/api'
import type { DownloaderInfo } from '@/api/types'
import { formatDashboardFileSize, useAnimatedDashboardNumber } from '@/composables/useDashboardMotion'
import { useI18n } from 'vue-i18n'
import { useBackground } from '@/composables/useBackground'

// 国际化
const { t } = useI18n()
const { useDataRefresh } = useBackground()

// 输入参数
const props = defineProps({
  // 是否允许刷新数据
  allowRefresh: {
    type: Boolean,
    default: true,
  },
})

// 下载器信息
const downloadInfo = ref<DownloaderInfo>({
  // 下载速度
  download_speed: 0,

  // 上传速度
  upload_speed: 0,

  // 下载量
  download_size: 0,

  // 上传量
  upload_size: 0,

  // 剩余空间
  free_space: 0,
})

const animatedUploadSpeed = useAnimatedDashboardNumber(
  computed(() => downloadInfo.value.upload_speed),
  {
    duration: 520,
  },
)

const animatedDownloadSpeed = useAnimatedDashboardNumber(
  computed(() => downloadInfo.value.download_speed),
  {
    duration: 520,
  },
)

const animatedUploadSize = useAnimatedDashboardNumber(
  computed(() => downloadInfo.value.upload_size),
  {
    delay: 80,
    duration: 760,
  },
)

const animatedDownloadSize = useAnimatedDashboardNumber(
  computed(() => downloadInfo.value.download_size),
  {
    delay: 130,
    duration: 760,
  },
)

const animatedFreeSpace = useAnimatedDashboardNumber(
  computed(() => downloadInfo.value.free_space),
  {
    delay: 180,
    duration: 760,
  },
)

const uploadSpeedText = computed(
  () => `${formatDashboardFileSize(animatedUploadSpeed.value, 2, downloadInfo.value.upload_speed)}/s`,
)
const downloadSpeedText = computed(
  () => `${formatDashboardFileSize(animatedDownloadSpeed.value, 2, downloadInfo.value.download_speed)}/s`,
)

// 显示项
const infoItems = computed(() => [
  {
    avatar: 'mdi-cloud-upload',
    title: t('dashboard.speed.totalUpload'),
    amount: formatDashboardFileSize(animatedUploadSize.value, 2, downloadInfo.value.upload_size),
  },
  {
    avatar: 'mdi-download-box',
    title: t('dashboard.speed.totalDownload'),
    amount: formatDashboardFileSize(animatedDownloadSize.value, 2, downloadInfo.value.download_size),
  },
  {
    avatar: 'mdi-content-save',
    title: t('dashboard.speed.freeSpace'),
    amount: formatDashboardFileSize(animatedFreeSpace.value, 2, downloadInfo.value.free_space),
  },
])

const MAX_SPEED_SAMPLES = 16
const uploadSamples = ref<number[]>([0, 0, 0, 0, 0, 0])
const downloadSamples = ref<number[]>([0, 0, 0, 0, 0, 0])

function buildSparklinePoints(values: number[], width = 84, height = 24): string {
  const max = Math.max(...values, 1)
  const min = Math.min(...values, 0)
  const span = Math.max(max - min, 1)
  return values
    .map((v, idx) => {
      const x = (idx / Math.max(values.length - 1, 1)) * (width - 4) + 2
      const y = height - 3 - ((v - min) / span) * (height - 6)
      return `${x.toFixed(1)},${y.toFixed(1)}`
    })
    .join(' ')
}

const uploadSparkPoints = computed(() => buildSparklinePoints(uploadSamples.value))
const downloadSparkPoints = computed(() => buildSparklinePoints(downloadSamples.value))

// 调用API查询下载器数据
async function loadDownloaderInfo() {
  if (!props.allowRefresh) {
    return
  }

  try {
    const res: DownloaderInfo = await api.get('dashboard/downloader')

    const nextDown = Number(res.download_speed) || 0
    const nextUp = Number(res.upload_speed) || 0

    downloadInfo.value = {
      download_speed: nextDown,
      upload_speed: nextUp,
      download_size: Number(res.download_size) || 0,
      upload_size: Number(res.upload_size) || 0,
      free_space: Number(res.free_space) || 0,
    }

    uploadSamples.value = [...uploadSamples.value.slice(-(MAX_SPEED_SAMPLES - 1)), nextUp]
    downloadSamples.value = [...downloadSamples.value.slice(-(MAX_SPEED_SAMPLES - 1)), nextDown]
  } catch (e) {
    console.log(e)
  }
}

// 使用数据刷新定时器
const { loading } = useDataRefresh(
  'analytics-speed',
  loadDownloaderInfo,
  5000, // 下载概况每五秒更新，首次加载仍立即执行。
  true, // 立即执行
)
</script>

<template>
  <VCard class="dashboard-work-card dashboard-grid-fill">
    <VCardItem>
      <VCardTitle>{{ t('dashboard.realTimeSpeed') }}</VCardTitle>
    </VCardItem>

    <VCardText class="dashboard-work-content">
      <div class="dashboard-speed-overview">
        <div class="dashboard-speed-rate">
          <div class="dashboard-speed-copy">
            <VIcon icon="mdi-arrow-up" color="success" size="22" />
            <div>
              <strong class="dashboard-speed-number">{{ uploadSpeedText }}</strong>
              <span class="dashboard-speed-label">{{ t('dashboard.uploadSpeed') }}</span>
            </div>
          </div>
          <svg class="dashboard-speed-spark is-up" viewBox="0 0 84 24" aria-hidden="true">
            <polyline fill="none" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" :points="uploadSparkPoints" />
          </svg>
        </div>
        <div class="dashboard-speed-rate">
          <div class="dashboard-speed-copy">
            <VIcon icon="mdi-arrow-down" color="primary" size="22" />
            <div>
              <strong class="dashboard-speed-number">{{ downloadSpeedText }}</strong>
              <span class="dashboard-speed-label">{{ t('dashboard.downloadSpeed') }}</span>
            </div>
          </div>
          <svg class="dashboard-speed-spark is-down" viewBox="0 0 84 24" aria-hidden="true">
            <polyline fill="none" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" :points="downloadSparkPoints" />
          </svg>
        </div>
      </div>
      <VDivider class="my-3" />
      <VList class="card-list">
        <VListItem v-for="item in infoItems" :key="item.title">
          <template #prepend>
            <VIcon rounded :icon="item.avatar" />
          </template>

          <VListItemTitle class="text-sm font-weight-medium mb-1">
            {{ item.title }}
          </VListItemTitle>

          <template #append>
            <div>
              <h6 class="dashboard-speed-number text-sm font-weight-medium mb-2">
                {{ item.amount }}
              </h6>
            </div>
          </template>
        </VListItem>
      </VList>
    </VCardText>
  </VCard>
</template>

<style lang="scss" scoped>
.dashboard-work-card {
  display: flex;
  flex-direction: column;
  block-size: auto;
  min-block-size: 0;
}

.card-list {
  --v-card-list-gap: 0.15rem;

  border-radius: 0;
  flex: 1 1 auto;
  min-block-size: 0;
  overflow: auto;
}

.dashboard-work-content {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  min-block-size: 0;
  overflow: hidden;
}

.dashboard-speed-number {
  display: block;
  font-variant-numeric: tabular-nums;
}

.dashboard-speed-overview {
  display: flex;
  flex-direction: column;
  gap: 0.7rem;
}

.dashboard-speed-rate {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.65rem;
}

.dashboard-speed-copy {
  display: flex;
  align-items: center;
  gap: 0.55rem;
  min-inline-size: 0;
}

.dashboard-speed-rate strong {
  font-size: 1.3rem;
  font-weight: 740;
  line-height: 1.25;
}

.dashboard-speed-label {
  display: block;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 0.75rem);
  font-weight: 500;
}

.dashboard-speed-spark {
  flex-shrink: 0;
  inline-size: 84px;
  block-size: 24px;

  &.is-up polyline {
    stroke: var(--ym-success);
  }

  &.is-down polyline {
    stroke: var(--ym-primary);
  }
}
</style>

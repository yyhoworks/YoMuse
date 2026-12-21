<script setup lang="ts">
import api from '@/api'
import type { ScheduleInfo, TransferQueue, TransferQueuePage } from '@/api/types'
import { useI18n } from 'vue-i18n'
import { useBackground } from '@/composables/useBackground'
import {
  getScheduleName,
  getScheduleNextRunText,
  getScheduleProvider,
  getScheduleStatusText,
  isScheduleRunning,
  useScheduleProgress,
} from '@/composables/useScheduleProgress'
import { getSchedulerVisual } from '@/utils/schedulerVisual'
import DashboardCardError from './DashboardCardError.vue'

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

// 定时服务列表
const schedulerList = ref<ScheduleInfo[]>([])
const transferQueue = ref<TransferQueue[]>([])
const hasLoaded = ref(false)
const loadFailed = ref(false)
const retrying = ref(false)
const { getScheduleProgressText, getScheduleProgressValue } = useScheduleProgress(
  schedulerList,
  'dashboard-scheduler-progress',
)

interface BackgroundTaskItem {
  color: string
  icon: string
  id: string
  progress?: number
  status: string
  subtitle: string
  title: string
}

const BACKGROUND_TASK_RUNNING_ICON = 'mdi-loading'
const BACKGROUND_TASK_WAITING_ICON = 'mdi-clock-outline'

// 将正在运行的服务和整理队列排在前面，再补充最近即将执行的定时任务。
const backgroundTasks = computed<BackgroundTaskItem[]>(() => {
  const runningSchedulers = schedulerList.value.filter(isScheduleRunning)
  const waitingSchedulers = schedulerList.value.filter(item => !isScheduleRunning(item))
  const schedulerTasks = [...runningSchedulers, ...waitingSchedulers].map(item => {
    const isRunning = isScheduleRunning(item)
    const visual = getSchedulerVisual(item)

    return {
      id: `schedule-${item.id}`,
      title: getScheduleName(item) || t('dashboard.scheduler'),
      subtitle:
        (isRunning && getScheduleProgressText(item)) || getScheduleProvider(item) || getScheduleNextRunText(item),
      status: isRunning ? t('dashboard.taskRunning') : getScheduleStatusText(item) || t('dashboard.taskWaiting'),
      icon: visual.icon,
      color: visual.color,
      progress: isRunning ? getScheduleProgressValue(item) : undefined,
    }
  })
  const transferTasks = transferQueue.value.map((item, index) => {
    const tasks = item.tasks ?? []
    const completed = tasks.filter(task => task.state === 'completed').length
    const progress = tasks.length ? Math.round((completed / tasks.length) * 100) : 0
    const isRunning = tasks.some(task => task.state === 'running')

    return {
      id: `transfer-${item.media?.media_source ?? 'unknown'}-${item.media?.media_id ?? index}-${item.season ?? ''}`,
      title: item.media?.title_year || item.media?.title || t('dashboard.transferQueue'),
      subtitle: t('dashboard.transferProgress', { completed, total: tasks.length }),
      status: isRunning ? t('dashboard.taskRunning') : t('dashboard.taskWaiting'),
      icon: 'mdi-folder-sync-outline',
      color: 'warning',
      progress: isRunning ? progress : undefined,
    }
  })

  return [...transferTasks, ...schedulerTasks]
})

// 调用API加载定时服务列表
async function loadSchedulerList() {
  if (!props.allowRefresh) {
    return
  }
  retrying.value = loadFailed.value
  try {
    const [schedulers, queue] = await Promise.all([
      api.get('dashboard/schedule', { feedback: 'silent' }),
      api.get<TransferQueuePage | TransferQueue[]>('transfer/queue/page', {
        params: {
          page: 1,
          count: 20,
        },
        feedback: 'silent',
      }),
    ])
    schedulerList.value = schedulers as unknown as ScheduleInfo[]
    transferQueue.value = Array.isArray(queue) ? queue : queue.items
    hasLoaded.value = true
    loadFailed.value = false
  } catch {
    loadFailed.value = true
  } finally {
    retrying.value = false
  }
}

// 使用数据刷新定时器
useDataRefresh(
  'dashboard-scheduler',
  loadSchedulerList,
  10000, // 任务清单每十秒更新，运行中进度继续由独立轮询刷新。
  true, // 立即执行
)
</script>

<template>
  <VCard class="dashboard-work-card dashboard-grid-fill">
    <VCardItem>
      <VCardTitle class="d-flex align-center justify-space-between gap-2">
        <span>{{ t('dashboard.scheduler') }}</span>
        <DashboardCardError
          v-if="loadFailed && hasLoaded"
          mode="stale"
          :loading="retrying"
          @retry="loadSchedulerList"
        />
      </VCardTitle>
    </VCardItem>

    <VCardText class="dashboard-work-content">
      <DashboardCardError
        v-if="loadFailed && !hasLoaded"
        title="后台任务状态拉取失败"
        subtitle="暂未获取到定时任务与整理队列，点击重试恢复"
        :loading="retrying"
        @retry="loadSchedulerList"
      />
      <VList v-else class="card-list">
        <VListItem v-for="item in backgroundTasks" :key="item.id" class="background-task-item">
          <template #prepend>
            <span class="background-task-icon-box me-3">
              <VIcon :icon="item.icon" :color="item.color" size="16" />
            </span>
          </template>

          <div class="background-task-body">
            <div class="background-task-summary">
              <div class="background-task-copy">
                <VListItemTitle class="background-task-title">
                  {{ item.title }}
                </VListItemTitle>
                <VListItemSubtitle class="background-task-subtitle">
                  {{ item.subtitle }}
                </VListItemSubtitle>
              </div>

              <div class="background-task-state tabular-nums">
                <span class="background-task-status">
                  {{ item.progress !== undefined ? `${Math.round(item.progress)}% · ${item.status}` : item.status }}
                </span>
                <VIcon
                  :icon="item.progress === undefined ? BACKGROUND_TASK_WAITING_ICON : BACKGROUND_TASK_RUNNING_ICON"
                  :color="item.progress === undefined ? undefined : 'primary'"
                  :class="{
                    'background-task-running-icon': item.progress !== undefined,
                    'text-medium-emphasis': item.progress === undefined,
                  }"
                  size="15"
                />
              </div>
            </div>
          </div>
        </VListItem>
        <VListItem v-if="backgroundTasks.length === 0">
          <VListItemTitle class="text-center"> {{ t('dashboard.noSchedulers') }} </VListItemTitle>
        </VListItem>
      </VList>
    </VCardText>
  </VCard>
</template>

<style lang="scss" scoped>
.dashboard-work-card {
  display: flex;
  flex-direction: column;
  block-size: 100%;
  min-block-size: 0;
}

.card-list {
  --v-card-list-gap: 0;

  overflow: hidden auto;
  flex: 1 1 auto;
  min-block-size: 0;
  overscroll-behavior: contain;
  scrollbar-width: none;
}

.background-task-item {
  border-radius: 0;
  border-block-end: 1px solid var(--ym-border);
  padding-inline: 2px;

  &:last-child {
    border-block-end: 0;
  }
}

.background-task-icon-box {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  inline-size: 30px;
  block-size: 30px;
  border: 1px solid var(--ym-border);
  border-radius: 8px;
  background: var(--ym-surface-2);
  flex-shrink: 0;
}

.background-task-body,
.background-task-copy {
  min-inline-size: 0;
}

.background-task-body {
  inline-size: 100%;
}

.background-task-summary {
  display: grid;
  align-items: center;
  gap: 0.75rem;
  grid-template-columns: minmax(0, 1fr) auto;
}

.background-task-state {
  display: flex;
  align-items: center;
}

.background-task-title {
  font-size: 0.82rem;
  font-weight: 600;
}

.background-task-subtitle,
.background-task-status {
  color: rgba(var(--v-theme-on-surface), var(--v-medium-emphasis-opacity));
  font-size: 0.68rem;
}

.background-task-status {
  margin-inline-end: 0.35rem;
  white-space: nowrap;
}

.background-task-progress {
  margin-block-start: 0.4rem;
}

.background-task-running-icon {
  animation: background-task-rotate 1s linear infinite;
}

.dashboard-work-content {
  display: flex;
  overflow: hidden;
  flex: 1 1 auto;
  flex-direction: column;
  min-block-size: 0;
}

@supports not (scrollbar-width: none) {
  .card-list::-webkit-scrollbar {
    display: none;
  }
}

@keyframes background-task-rotate {
  from {
    transform: rotate(0deg);
  }

  to {
    transform: rotate(360deg);
  }
}
</style>

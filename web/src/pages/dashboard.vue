<script setup lang="ts">
import api from '@/api'
import { useToast } from 'vue-toastification'
import { useRouter } from 'vue-router'
import { globalLoadingStateManager } from '@/utils/loadingStateManager'
import { formatFileSize } from '@/@core/utils/formatters'
import DashboardPosterWall, { type PosterWallItem } from '@/views/dashboard/DashboardPosterWall.vue'
import DashboardPipelinePanel, {
  type CloudChannelRow,
  type PipelineStepRow,
  type SchedulerJobRow,
} from '@/views/dashboard/DashboardPipelinePanel.vue'

interface StatisticPayload {
  movie_count?: number
  tv_count?: number
  episode_count?: number
  strm_count?: number
  active_subscribe_count?: number
  failed_transfer_count?: number
}

interface StrmOverviewPayload {
  total_strm?: number
  strm_total?: number
  linked_delete_pending?: number
  cache?: { hits?: number; misses?: number; entries?: number }
  accounts?: Array<{ id: string; name: string; provider: string; allow_proxy: boolean; disabled: boolean }>
  rules?: Array<{ id: string; enabled: boolean }>
  job?: { active: boolean; mode: string; target: string; progress: number; created: number; failed: number }
}

interface RecentImportItem {
  id: number | string
  title: string
  year?: string
  type?: string
  season?: string
  episode?: string
  mode?: string
  status?: boolean
  created_at?: string
}

interface TorrentRow {
  hash?: string
  name?: string
  title?: string
  state?: string
  progress?: number
}

interface TrendingMedia {
  tmdb_id?: number | string
  id?: number | string
  title?: string
  year?: string
  type?: string
  poster_path?: string
  vote_average?: number
}

interface ScheduleItem {
  id: string
  name: string
  status: string
  last_run?: string
}

const router = useRouter()
const toast = useToast()

const initialLoading = ref(true)
const actionBusy = ref('')
const stats = ref<StatisticPayload>({})
const strm = ref<StrmOverviewPayload>({})
const recentImports = ref<RecentImportItem[]>([])
const torrents = ref<TorrentRow[]>([])
const trending = ref<TrendingMedia[]>([])
const schedules = ref<ScheduleItem[]>([])
const dlSpeed = ref(0)
const ulSpeed = ref(0)
const freeSpace = ref(0)

let refreshTimer: ReturnType<typeof setInterval> | null = null

const numberFmt = new Intl.NumberFormat('en-US')

const totalLibraryCount = computed(() => (stats.value.movie_count ?? 0) + (stats.value.tv_count ?? 0))
const activeSubscribeCount = computed(() => stats.value.active_subscribe_count ?? 0)
const effectiveStrmCount = computed(() => stats.value.strm_count || strm.value.total_strm || strm.value.strm_total || 0)

const cacheHits = computed(() => strm.value.cache?.hits ?? 0)
const cacheMisses = computed(() => strm.value.cache?.misses ?? 0)
const cacheEntries = computed(() => strm.value.cache?.entries ?? 0)
const cacheHitDisplay = computed(() => {
  const total = cacheHits.value + cacheMisses.value
  if (total <= 0) return cacheEntries.value > 0 ? `${cacheEntries.value}` : '--'
  return `${((cacheHits.value / total) * 100).toFixed(1)}%`
})

const readyCloudAccounts = computed(() => (strm.value.accounts ?? []).filter(a => !a.disabled).length)
const enabledRuleCount = computed(() => (strm.value.rules ?? []).filter(r => r.enabled).length)

const posterItems = computed<PosterWallItem[]>(() => {
  const items: PosterWallItem[] = []
  const seen = new Set<string>()

  for (const media of trending.value) {
    const id = String(media.tmdb_id || media.id || '')
    const title = media.title?.trim()
    if (!title || seen.has(title)) continue
    seen.add(title)
    const isTv = media.type === '电视剧' || media.type === 'tv'
    const score = media.vote_average ? `${Number(media.vote_average).toFixed(1)}` : 'TMDB'
    const mediaType = media.type || (isTv ? '电视剧' : '电影')
    const query = new URLSearchParams({
      media_source: 'tmdb',
      media_id: String(id ?? ''),
      type: mediaType,
      title,
    })
    if (media.year) query.set('year', String(media.year))
    items.push({
      id: `trending-${id || title}`,
      title,
      subtitle: [media.year, isTv ? '剧集' : '电影'].filter(Boolean).join(' · ') || '热门片源',
      posterPath: media.poster_path,
      typeTag: isTv ? 'SERIES' : 'MOVIE',
      sourceTag: `★ ${score}`,
      statusText: '可订阅',
      statusTone: 'primary',
      to: id ? `/media?${query.toString()}` : '/discover',
    })
    if (items.length >= 4) break
  }

  if (items.length < 4) {
    for (const imp of recentImports.value) {
      if (!imp.title || seen.has(imp.title)) continue
      seen.add(imp.title)
      items.push({
        id: `imp-${imp.id}`,
        title: imp.title,
        subtitle: [imp.year, imp.season, imp.episode].filter(Boolean).join(' ') || imp.mode || '自动整理',
        typeTag: imp.type === '电视剧' ? 'SERIES' : 'MOVIE',
        sourceTag: (imp.mode || 'LINK').toUpperCase(),
        statusText: imp.status === false ? '待重试' : '已入库',
        statusTone: imp.status === false ? 'muted' : 'success',
        to: '/history',
      })
      if (items.length >= 4) break
    }
  }

  return items
})

const pipelineRows = computed<PipelineStepRow[]>(() => {
  const rows: PipelineStepRow[] = []

  if (strm.value.job?.active) {
    rows.push({
      id: 'strm-active',
      title: `STRM 生成 · ${strm.value.job.target || '全部规则'}`,
      statusText: `${Math.round(strm.value.job.progress || 0)}% · 已生成 ${strm.value.job.created}`,
      tone: 'primary',
      steps: ['done', 'done', 'done', 'active'],
    })
  }

  for (const t of torrents.value.slice(0, 2)) {
    const rawProgress = Number(t.progress ?? 0)
    const pct = Math.min(100, Math.max(0, Math.round(rawProgress > 1 ? rawProgress : rawProgress * 100)))
    const isComplete = pct >= 100 || /seeding|up|completed/i.test(t.state || '')
    rows.push({
      id: `dl-${t.hash || t.name || rows.length}`,
      title: t.title || t.name || '下载任务',
      statusText: isComplete ? '等待入库整理' : `下载中 ${pct}%`,
      tone: 'primary',
      steps: isComplete ? ['done', 'done', 'active', 'idle'] : ['done', 'active', 'idle', 'idle'],
    })
  }

  for (const imp of recentImports.value.slice(0, 3)) {
    const label = [imp.title, imp.season, imp.episode].filter(Boolean).join(' · ')
    rows.push({
      id: `imp-${imp.id}`,
      title: label,
      statusText: imp.status === false ? '整理异常' : '已完成 · 已通知 Emby',
      tone: imp.status === false ? 'danger' : 'success',
      steps: imp.status === false ? ['done', 'done', 'error', 'idle'] : ['done', 'done', 'done', 'done'],
    })
  }

  return rows.slice(0, 4)
})

const cloudRows = computed<CloudChannelRow[]>(() =>
  (strm.value.accounts ?? []).map(acc => ({
    id: acc.id,
    name: acc.name,
    provider: acc.provider,
    modeText: acc.disabled ? '已停用' : acc.allow_proxy ? '代理中转' : '原文件 302',
    disabled: acc.disabled,
    tone: acc.disabled ? 'warning' : acc.allow_proxy ? 'primary' : 'success',
  })),
)

const jobRows = computed<SchedulerJobRow[]>(() =>
  schedules.value.slice(0, 4).map(j => ({
    id: j.id,
    name: j.name,
    status: j.status,
    lastRun: j.last_run ? j.last_run.slice(11, 19) : '',
  })),
)

async function loadDashboard() {
  try {
    const [statRes, strmRes, impRes, dlRes, torRes, schedRes, trendRes] = await Promise.allSettled([
      api.get<StatisticPayload>('dashboard/statistic'),
      api.get<StrmOverviewPayload>('strm/overview'),
      api.get<RecentImportItem[]>('dashboard/recent_imports'),
      api.get<{ download_speed?: number; upload_speed?: number; free_space?: number }>('dashboard/downloader'),
      api.get<TorrentRow[]>('download/'),
      api.get<ScheduleItem[]>('dashboard/schedule'),
      api.get<TrendingMedia[]>('recommend/tmdb_trending'),
    ])

    if (statRes.status === 'fulfilled' && statRes.value) stats.value = statRes.value
    if (strmRes.status === 'fulfilled' && strmRes.value) strm.value = strmRes.value
    if (impRes.status === 'fulfilled' && Array.isArray(impRes.value)) recentImports.value = impRes.value
    if (dlRes.status === 'fulfilled' && dlRes.value) {
      dlSpeed.value = dlRes.value.download_speed ?? 0
      ulSpeed.value = dlRes.value.upload_speed ?? 0
      freeSpace.value = dlRes.value.free_space ?? 0
    }
    if (torRes.status === 'fulfilled' && Array.isArray(torRes.value)) torrents.value = torRes.value
    if (schedRes.status === 'fulfilled' && Array.isArray(schedRes.value)) schedules.value = schedRes.value
    if (trendRes.status === 'fulfilled' && Array.isArray(trendRes.value)) trending.value = trendRes.value
  } finally {
    initialLoading.value = false
    globalLoadingStateManager.setLoadingState('dashboard-initial-content', false)
  }
}

function getErrorMessage(err: unknown, fallback: string) {
  if (err && typeof err === 'object' && 'message' in err && typeof err.message === 'string' && err.message) {
    return err.message
  }
  return fallback
}

async function runAction(kind: 'rss' | 'transfer' | 'strm', endpoint: string, body: unknown, okText: string) {
  actionBusy.value = kind
  try {
    await api.post(endpoint, body)
    toast.success(okText)
    await loadDashboard()
  } catch (err: unknown) {
    toast.error(getErrorMessage(err, '触发任务失败'))
  } finally {
    actionBusy.value = ''
  }
}

async function runSchedulerJob(jobId: string) {
  try {
    await api.post('system/runscheduler', null, { params: { jobid: jobId } })
    toast.success('已提交后台任务执行')
    await loadDashboard()
  } catch (err: unknown) {
    toast.error(getErrorMessage(err, '启动调度任务失败'))
  }
}

onMounted(() => {
  globalLoadingStateManager.setLoadingState('dashboard-initial-content', true)
  void loadDashboard()
  refreshTimer = setInterval(() => void loadDashboard(), 15_000)
})

onBeforeUnmount(() => {
  globalLoadingStateManager.setLoadingState('dashboard-initial-content', false)
  if (refreshTimer) {
    clearInterval(refreshTimer)
    refreshTimer = null
  }
})
</script>

<template>
  <div class="ym-dashboard">
    <!-- 4-Column Swiss KPI Strip -->
    <section class="ym-kpi-grid">
      <div class="ym-kpi-card" @click="router.push('/history')">
        <div class="ym-kpi-label">
          <span>片库总藏量</span>
          <span class="ym-pillar-dot" style="background: var(--ym-col-1)" />
        </div>
        <div class="ym-kpi-val tabular-nums">{{ numberFmt.format(totalLibraryCount) }}</div>
        <div class="ym-kpi-delta tabular-nums">
          电影 {{ stats.movie_count ?? 0 }} · 剧集 {{ stats.tv_count ?? 0 }} ({{ stats.episode_count ?? 0 }} 集)
        </div>
      </div>

      <div class="ym-kpi-card" @click="router.push('/subscribe/tv')">
        <div class="ym-kpi-label">
          <span>活跃追更订阅</span>
          <span class="ym-pillar-dot" style="background: var(--ym-col-2)" />
        </div>
        <div class="ym-kpi-val tabular-nums">{{ numberFmt.format(activeSubscribeCount) }}</div>
        <div class="ym-kpi-delta tabular-nums">
          {{ torrents.length }} 个下载队列 · {{ stats.failed_transfer_count ?? 0 }} 待排查
        </div>
      </div>

      <div class="ym-kpi-card" @click="router.push('/strm')">
        <div class="ym-kpi-label">
          <span>有效 STRM 索引</span>
          <span class="ym-pillar-dot" style="background: var(--ym-col-3)" />
        </div>
        <div class="ym-kpi-val tabular-nums">{{ numberFmt.format(effectiveStrmCount) }}</div>
        <div class="ym-kpi-delta is-success tabular-nums">
          {{ enabledRuleCount }} 条规则 · {{ strm.linked_delete_pending ?? 0 }} 待联动删
        </div>
      </div>

      <div class="ym-kpi-card" @click="router.push('/strm')">
        <div class="ym-kpi-label">
          <span>{{ cacheHits + cacheMisses > 0 ? '302 直链命中率' : '302 缓存索引' }}</span>
          <span class="ym-pillar-dot" style="background: var(--ym-col-4)" />
        </div>
        <div class="ym-kpi-val tabular-nums">{{ cacheHitDisplay }}</div>
        <div class="ym-kpi-delta is-primary tabular-nums">
          命中 {{ cacheHits }} · 缓存 {{ cacheEntries }} · {{ readyCloudAccounts }} 通道
        </div>
      </div>
    </section>

    <!-- 2:3 Poster Wall Grid -->
    <DashboardPosterWall :items="posterItems" :loading="initialLoading" />

    <!-- Bottom Dual Operational Split -->
    <DashboardPipelinePanel
      :pipeline-rows="pipelineRows"
      :cloud-rows="cloudRows"
      :jobs="jobRows"
      :dl-speed-text="`${formatFileSize(dlSpeed)}/s`"
      :ul-speed-text="`${formatFileSize(ulSpeed)}/s`"
      :free-space-text="freeSpace > 0 ? formatFileSize(freeSpace) : '--'"
      :action-busy="actionBusy"
      @trigger-rss-match="runAction('rss', 'subscribe/rss-match', {}, '已执行 RSS 订阅匹配')"
      @trigger-auto-transfer="runAction('transfer', 'transfer/auto', {}, '已触发完工种子整理')"
      @trigger-strm-incremental="runAction('strm', 'strm/generate', { mode: 'incremental' }, '已启动增量 STRM 同步')"
      @run-job="runSchedulerJob"
    />
  </div>
</template>

<style lang="scss" scoped>
.ym-dashboard {
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.ym-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.ym-kpi-card {
  padding: 15px 16px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card, 14px);
  background: var(--ym-surface);
  cursor: pointer;
  transition: border-color var(--ym-duration) var(--ym-ease);

  &:hover {
    border-color: var(--ym-border-strong);
  }
}

.ym-kpi-label {
  display: flex;
  align-items: center;
  justify-content: space-between;
  color: var(--ym-ink-muted);
  font-size: 12px;
  font-weight: 550;
}

.ym-pillar-dot {
  inline-size: 7px;
  block-size: 7px;
  border-radius: 999px;
}

.ym-kpi-val {
  margin-block: 7px 4px;
  color: var(--ym-ink);
  font-size: 25px;
  font-weight: 760;
  letter-spacing: -0.03em;
  line-height: 1.15;
}

.ym-kpi-delta {
  color: var(--ym-ink-muted);
  font-size: 11.5px;

  &.is-success {
    color: var(--ym-success);
  }

  &.is-primary {
    color: var(--ym-primary);
  }
}

@media (max-width: 1100px) {
  .ym-kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 560px) {
  .ym-kpi-grid {
    grid-template-columns: 1fr;
  }
}
</style>

import api from '@/api'
import { getCurrentScope, onScopeDispose } from 'vue'

export interface CloudSummary {
  id: string
  name?: string
  provider?: string
  disabled?: boolean
}

export interface CloudQuota {
  total?: number
  used?: number
}

export interface StrmRuleSummary {
  id: string
  account_id?: string
  name?: string
  enabled?: boolean
}

export interface StrmActivityCounts {
  total?: number
  generation?: number
  playback?: number
  maintenance?: number
  issues?: number
}

export interface StrmJobSummary {
  active?: boolean
  mode?: string
  target?: string
  created?: number
  updated?: number
  skipped?: number
  failed?: number
  progress?: number
}

export interface StrmOverviewResp {
  total_strm?: number
  strm_total?: number
  accounts?: CloudSummary[]
  quotas?: Record<string, CloudQuota>
  rules?: StrmRuleSummary[]
  rule_counts?: Record<string, number>
  cache?: { entries?: number; hits?: number; misses?: number }
  activity_counts?: StrmActivityCounts
  job?: StrmJobSummary
  linked_delete_pending?: number
}

export interface CloudDriveOption {
  id: string
  label: string
  online: boolean
  hasQuota: boolean
  total: number
  used: number
  free: number
  percent: number
  tone: 'primary' | 'warn' | 'danger'
  strmCount: number
  ruleCount: number
}

const overview = ref<StrmOverviewResp>({})
const selectedCloudId = ref<string>('all')
const loadFailed = ref(false)
const hasLoaded = ref(false)

const SHARED_POLL_INTERVAL_MS = 30000
const activeConsumers = new Set<() => boolean>()
let pollTimer: ReturnType<typeof setInterval> | null = null
let inflight: Promise<void> | null = null
let lastFetchedAt = 0

function ensureSharedPolling() {
  if (pollTimer !== null) return
  pollTimer = setInterval(() => {
    for (const allow of activeConsumers) {
      if (allow()) {
        void fetchSharedOverview(false)
        break
      }
    }
  }, SHARED_POLL_INTERVAL_MS)
}

function stopSharedPollingIfIdle() {
  if (activeConsumers.size === 0 && pollTimer !== null) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

export function formatCloudName(c: CloudSummary): string {
  if (c.name?.trim()) return c.name.trim()
  const p = (c.provider ?? '').toLowerCase()
  if (p.includes('quark')) return '夸克网盘'
  if (p.includes('139') || p.includes('cmcc') || p.includes('mobile')) return '移动云盘'
  if (p.includes('115')) return '115 网盘'
  if (p.includes('ali')) return '阿里云盘'
  return c.provider || '网盘'
}

export function computeCloudOptions(data: StrmOverviewResp): CloudDriveOption[] {
  const accounts = data.accounts ?? []
  const quotas = data.quotas ?? {}
  const rules = data.rules ?? []
  const ruleCounts = data.rule_counts ?? {}

  return accounts.map((acc, idx) => {
    const q = acc.id ? quotas[acc.id] : undefined
    const total = Math.max(0, Number(q?.total ?? 0))
    const used = Math.max(0, Number(q?.used ?? 0))
    const free = Math.max(0, total - used)
    const hasQuota = total > 0
    const percent = hasQuota ? Math.min(100, Math.round((used / total) * 100)) : 0
    const tone: CloudDriveOption['tone'] = percent >= 95 ? 'danger' : percent >= 82 ? 'warn' : 'primary'

    const accRules = rules.filter(r => r.account_id === acc.id)
    const strmCount = accRules.reduce((sum, r) => sum + Math.max(0, Number(ruleCounts[r.id] ?? 0)), 0)

    return {
      id: acc.id || `${acc.name || acc.provider || 'cloud'}-${idx}`,
      label: formatCloudName(acc),
      online: !acc.disabled,
      hasQuota,
      total,
      used,
      free,
      percent,
      tone,
      strmCount,
      ruleCount: accRules.length,
    }
  })
}

export function computeAggregateScope(data: StrmOverviewResp, drives: CloudDriveOption[], scopeId: string) {
  const target = scopeId !== 'all' ? drives.find(d => d.id === scopeId) : undefined
  const totalRules = (data.rules ?? []).length
  const totalStrm = Math.max(0, Number(data.total_strm ?? data.strm_total ?? 0))

  if (target) {
    return {
      isAll: false,
      scopeLabel: target.label,
      online: target.online,
      hasQuota: target.hasQuota,
      total: target.total,
      used: target.used,
      free: target.free,
      percent: target.percent,
      tone: target.tone,
      strmCount: target.strmCount,
      ruleCount: target.ruleCount,
    }
  }

  const quotaDrives = drives.filter(d => d.hasQuota)
  const total = quotaDrives.reduce((sum, d) => sum + d.total, 0)
  const used = quotaDrives.reduce((sum, d) => sum + d.used, 0)
  const free = Math.max(0, total - used)
  const hasQuota = total > 0
  const percent = hasQuota ? Math.min(100, Math.round((used / total) * 100)) : 0
  const tone: CloudDriveOption['tone'] = percent >= 95 ? 'danger' : percent >= 82 ? 'warn' : 'primary'

  return {
    isAll: true,
    scopeLabel: drives.length > 0 ? `全部 ${drives.length} 盘` : '全部网盘',
    online: drives.some(d => d.online),
    hasQuota,
    total,
    used,
    free,
    percent,
    tone,
    strmCount: totalStrm,
    ruleCount: totalRules,
  }
}

export function computeCacheMetrics(data: StrmOverviewResp) {
  const entries = Math.max(0, Number(data.cache?.entries ?? 0))
  const hits = Math.max(0, Number(data.cache?.hits ?? 0))
  const misses = Math.max(0, Number(data.cache?.misses ?? 0))
  const total = hits + misses
  const hitRate = total > 0 ? (hits / total) * 100 : null
  return {
    entries,
    hits,
    misses,
    hitRate,
    hitRateText: hitRate === null ? '待命中' : `${hitRate.toFixed(1)}%`,
  }
}

async function fetchSharedOverview(force = false): Promise<void> {
  if (!force && hasLoaded.value && Date.now() - lastFetchedAt < 4000) return
  if (inflight) return inflight

  inflight = api
    .get<StrmOverviewResp>('strm/overview', { feedback: 'silent' })
    .then(data => {
      if (data && typeof data === 'object') {
        overview.value = data
        hasLoaded.value = true
        loadFailed.value = false
        lastFetchedAt = Date.now()

        const ids = new Set((data.accounts ?? []).map(a => a.id).filter(Boolean))
        if (selectedCloudId.value !== 'all' && !ids.has(selectedCloudId.value)) {
          selectedCloudId.value = 'all'
        }
      }
    })
    .catch(() => {
      loadFailed.value = true
    })
    .finally(() => {
      inflight = null
    })

  return inflight
}

export function resetDashboardCloudOverviewForTest() {
  overview.value = {}
  selectedCloudId.value = 'all'
  loadFailed.value = false
  hasLoaded.value = false
  lastFetchedAt = 0
  inflight = null
  activeConsumers.clear()
  if (pollTimer !== null) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

export function getActiveCloudOverviewConsumerCount(): number {
  return activeConsumers.size
}

export function useDashboardCloudOverview(allowRefresh: () => boolean) {
  const drives = computed(() => computeCloudOptions(overview.value))
  const activeScope = computed(() => computeAggregateScope(overview.value, drives.value, selectedCloudId.value))
  const cacheMetrics = computed(() => computeCacheMetrics(overview.value))
  const onlineCount = computed(() => drives.value.filter(d => d.online).length)
  const pendingDelete = computed(() => Math.max(0, Number(overview.value.linked_delete_pending ?? 0)))
  const activity = computed(() => ({
    total: Math.max(0, Number(overview.value.activity_counts?.total ?? 0)),
    generation: Math.max(0, Number(overview.value.activity_counts?.generation ?? 0)),
    playback: Math.max(0, Number(overview.value.activity_counts?.playback ?? 0)),
    maintenance: Math.max(0, Number(overview.value.activity_counts?.maintenance ?? 0)),
    issues: Math.max(0, Number(overview.value.activity_counts?.issues ?? 0)),
  }))
  const latestJob = computed(() => overview.value.job ?? {})

  function selectCloud(id: string) {
    selectedCloudId.value = id === 'all' || selectedCloudId.value === id ? 'all' : id
  }

  async function refresh(force = false) {
    if (!allowRefresh() && !force) return
    await fetchSharedOverview(force)
  }

  activeConsumers.add(allowRefresh)
  ensureSharedPolling()
  if (allowRefresh()) {
    void fetchSharedOverview(false)
  }
  if (getCurrentScope()) {
    onScopeDispose(() => {
      activeConsumers.delete(allowRefresh)
      stopSharedPollingIfIdle()
    })
  }

  return {
    overview,
    drives,
    selectedCloudId,
    activeScope,
    cacheMetrics,
    onlineCount,
    pendingDelete,
    activity,
    latestJob,
    hasLoaded,
    loadFailed,
    selectCloud,
    refresh,
  }
}

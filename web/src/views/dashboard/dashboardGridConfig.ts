export type DashboardWidgetId =
  | 'storage'
  | 'mediaStatistic'
  | 'cloudStrm'
  | 'mediaRecommend'
  | 'subscribeProgress'
  | 'library'
  | 'latest'
  | 'playing'
  | 'recentImports'
  | 'speed'
  | 'weeklyOverview'
  | 'scheduler'
  | 'cpu'
  | 'memory'
  | 'systemInfo'
  | 'network'
  | 'quickActions'
  | 'processes'

export type DashboardRowId =
  | 'assets'
  | 'stage'
  | 'playing'
  | 'library'
  | 'latest'
  | 'recentImports'
  | 'auto'
  | 'telemetry'
  | 'utilities'

export type DashboardPresetId = 'balanced' | 'cinema' | 'ops'

export interface DashboardWidgetMeta {
  id: DashboardWidgetId
  rowId: DashboardRowId
  label: string
  group: string
  defaultEnabled: boolean
}

export interface DashboardRowMeta {
  id: DashboardRowId
  title: string
  kind: 'equal' | 'stage' | 'full' | 'tri' | 'ops'
  defaultCards: DashboardWidgetId[]
}

export type WidgetEnabledMap = Record<DashboardWidgetId, boolean>
export type RowCardOrderMap = Record<DashboardRowId, DashboardWidgetId[]>

export interface AdaptiveDashboardConfig {
  preset: DashboardPresetId
  rowOrder: DashboardRowId[]
  rowCardOrder: RowCardOrderMap
  enabled: WidgetEnabledMap
}

export const DASHBOARD_CONFIG_STORAGE_KEY = 'YM_ADAPTIVE_DASHBOARD_V1'
export const DASHBOARD_CONFIG_REMOTE_KEY = 'YomuseAdaptiveDashboardV1'

export const DASHBOARD_PRESETS: Array<{ id: DashboardPresetId; title: string; desc: string; rowOrder: DashboardRowId[] }> = [
  {
    id: 'balanced',
    title: '经典均衡',
    desc: '资产 → 推荐 · 追剧 → 片库 → 监控',
    rowOrder: ['assets', 'stage', 'playing', 'library', 'latest', 'recentImports', 'auto', 'telemetry', 'utilities'],
  },
  {
    id: 'cinema',
    title: '影院优先',
    desc: '推荐与最新入库置顶',
    rowOrder: ['stage', 'playing', 'latest', 'library', 'assets', 'recentImports', 'auto', 'telemetry', 'utilities'],
  },
  {
    id: 'ops',
    title: '运维优先',
    desc: '存储、速率与监控置顶',
    rowOrder: ['assets', 'auto', 'telemetry', 'stage', 'playing', 'library', 'latest', 'recentImports', 'utilities'],
  },
]

export const DASHBOARD_ROWS: Record<DashboardRowId, DashboardRowMeta> = {
  assets: { id: 'assets', title: '核心资产', kind: 'equal', defaultCards: ['storage', 'mediaStatistic', 'cloudStrm'] },
  stage: { id: 'stage', title: '推荐与追剧', kind: 'stage', defaultCards: ['mediaRecommend', 'subscribeProgress'] },
  playing: { id: 'playing', title: '正在播放', kind: 'full', defaultCards: ['playing'] },
  library: { id: 'library', title: '我的媒体库', kind: 'full', defaultCards: ['library'] },
  latest: { id: 'latest', title: '最近添加', kind: 'full', defaultCards: ['latest'] },
  recentImports: { id: 'recentImports', title: '近期整理', kind: 'full', defaultCards: ['recentImports'] },
  auto: { id: 'auto', title: '下载与任务', kind: 'tri', defaultCards: ['speed', 'weeklyOverview', 'scheduler'] },
  telemetry: { id: 'telemetry', title: '宿主机监控', kind: 'ops', defaultCards: ['cpu', 'memory', 'systemInfo', 'network'] },
  utilities: { id: 'utilities', title: '扩展工具', kind: 'full', defaultCards: ['quickActions', 'processes'] },
}

export const DASHBOARD_WIDGETS: DashboardWidgetMeta[] = [
  { id: 'storage', rowId: 'assets', label: '本地存储空间', group: '核心资产', defaultEnabled: true },
  { id: 'mediaStatistic', rowId: 'assets', label: '媒体统计', group: '核心资产', defaultEnabled: true },
  { id: 'cloudStrm', rowId: 'assets', label: '网盘空间与 302', group: '核心资产', defaultEnabled: true },
  { id: 'mediaRecommend', rowId: 'stage', label: '推荐媒体', group: '推荐与追剧', defaultEnabled: true },
  { id: 'subscribeProgress', rowId: 'stage', label: '追剧订阅进度', group: '推荐与追剧', defaultEnabled: true },
  { id: 'library', rowId: 'library', label: '我的媒体库', group: 'Emby', defaultEnabled: true },
  { id: 'latest', rowId: 'latest', label: '最近添加', group: 'Emby', defaultEnabled: true },
  { id: 'playing', rowId: 'playing', label: '正在播放', group: 'Emby', defaultEnabled: false },
  { id: 'recentImports', rowId: 'recentImports', label: '近期整理', group: 'Emby', defaultEnabled: false },
  { id: 'speed', rowId: 'auto', label: '实时速率', group: '下载与任务', defaultEnabled: true },
  { id: 'weeklyOverview', rowId: 'auto', label: '每周入库', group: '下载与任务', defaultEnabled: true },
  { id: 'scheduler', rowId: 'auto', label: '后台服务', group: '下载与任务', defaultEnabled: true },
  { id: 'cpu', rowId: 'telemetry', label: 'CPU 曲线', group: '宿主机监控', defaultEnabled: true },
  { id: 'memory', rowId: 'telemetry', label: '内存曲线', group: '宿主机监控', defaultEnabled: true },
  { id: 'systemInfo', rowId: 'telemetry', label: '系统信息', group: '宿主机监控', defaultEnabled: true },
  { id: 'network', rowId: 'telemetry', label: '网络流量', group: '宿主机监控', defaultEnabled: false },
  { id: 'quickActions', rowId: 'utilities', label: '快捷操作', group: '扩展工具', defaultEnabled: false },
  { id: 'processes', rowId: 'utilities', label: '进程监控', group: '扩展工具', defaultEnabled: false },
]

export function createDefaultDashboardConfig(preset: DashboardPresetId = 'balanced'): AdaptiveDashboardConfig {
  const presetObj = DASHBOARD_PRESETS.find(p => p.id === preset) ?? DASHBOARD_PRESETS[0]
  const enabled = {} as WidgetEnabledMap
  for (const w of DASHBOARD_WIDGETS) enabled[w.id] = w.defaultEnabled
  const rowCardOrder = {} as RowCardOrderMap
  for (const row of Object.values(DASHBOARD_ROWS)) {
    rowCardOrder[row.id] = [...row.defaultCards]
  }
  return {
    preset: presetObj.id,
    rowOrder: [...presetObj.rowOrder],
    rowCardOrder,
    enabled,
  }
}

export function normalizeDashboardConfig(raw: unknown): AdaptiveDashboardConfig {
  const base = createDefaultDashboardConfig('balanced')
  if (!raw || typeof raw !== 'object') return base
  const obj = raw as Partial<{
    preset?: string
    rowOrder?: string[]
    rowCardOrder?: Record<string, string[]>
    enabled?: Record<string, unknown>
  }>

  if (obj.preset === 'balanced' || obj.preset === 'cinema' || obj.preset === 'ops') {
    base.preset = obj.preset
  }

  if (Array.isArray(obj.rowOrder)) {
    const validRows = new Set<DashboardRowId>(Object.keys(DASHBOARD_ROWS) as DashboardRowId[])
    const seen = new Set<DashboardRowId>()
    const nextOrder: DashboardRowId[] = []
    for (const id of obj.rowOrder) {
      if (validRows.has(id as DashboardRowId) && !seen.has(id as DashboardRowId)) {
        seen.add(id as DashboardRowId)
        nextOrder.push(id as DashboardRowId)
      }
    }
    for (const id of base.rowOrder) {
      if (!seen.has(id)) nextOrder.push(id)
    }
    base.rowOrder = nextOrder
  }

  if (obj.rowCardOrder && typeof obj.rowCardOrder === 'object') {
    for (const row of Object.values(DASHBOARD_ROWS)) {
      const saved = obj.rowCardOrder[row.id]
      if (!Array.isArray(saved)) continue
      const allowed = new Set<DashboardWidgetId>(row.defaultCards)
      const seen = new Set<DashboardWidgetId>()
      const nextCards: DashboardWidgetId[] = []
      for (const cid of saved) {
        if (allowed.has(cid as DashboardWidgetId) && !seen.has(cid as DashboardWidgetId)) {
          seen.add(cid as DashboardWidgetId)
          nextCards.push(cid as DashboardWidgetId)
        }
      }
      for (const cid of row.defaultCards) {
        if (!seen.has(cid)) nextCards.push(cid)
      }
      base.rowCardOrder[row.id] = nextCards
    }
  }

  if (obj.enabled && typeof obj.enabled === 'object') {
    for (const w of DASHBOARD_WIDGETS) {
      if (typeof obj.enabled[w.id] === 'boolean') {
        base.enabled[w.id] = obj.enabled[w.id] as boolean
      }
    }
  }

  return base
}

import { getActivePinia } from 'pinia'
import { useGlobalSettingsStore } from '@/stores/global'
import type { DashboardRowId, DashboardWidgetId } from '@/views/dashboard/dashboardGridConfig'

export const STRM_DASHBOARD_WIDGET_IDS = new Set<DashboardWidgetId>([
  'cloudStrm',
  'kpiStrm',
  'kpiDirect',
  'kpiUrlCache',
  'kpiCloudOps',
])

export const STRM_DASHBOARD_ROW_IDS = new Set<DashboardRowId>(['cloudKpi'])

function parseFlag(value: unknown): boolean {
  if (typeof value === 'boolean') return value
  if (typeof value === 'string') {
    const trimmed = value.trim().toLowerCase()
    if (trimmed === 'false' || trimmed === '0') return false
    if (trimmed === 'true' || trimmed === '1') return true
  }
  if (typeof value === 'number') return value !== 0
  return true
}

/**
 * 读取全局 STRM 与网盘模块总开关（默认开启）。
 * 支持显式传入 settings 对象，或在组件/composable 中直接响应式读取 globalSettingsStore。
 */
export function isStrmEnabled(settings?: Record<string, unknown> | null): boolean {
  if (settings && Object.prototype.hasOwnProperty.call(settings, 'ENABLE_STRM')) {
    return parseFlag(settings.ENABLE_STRM)
  }
  if (!getActivePinia()) return true
  const store = useGlobalSettingsStore()
  if (Object.prototype.hasOwnProperty.call(store.data, 'ENABLE_STRM')) {
    return parseFlag(store.data.ENABLE_STRM)
  }
  return true
}

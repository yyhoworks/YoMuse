import api from '@/api'
import { useToast } from 'vue-toastification'
import {
  DEFAULT_SUBSCRIBE_GUARD_CONFIG,
  DEFAULT_SUBSCRIBE_GUARD_STATUS,
  type GuardRunSummary,
  type GuardStatusResponse,
  type GuardWatchItem,
  type SubscribeGuardConfig,
} from './toolboxTypes'

function unwrapData<T>(res: unknown): T | null {
  if (!res || typeof res !== 'object') return null
  if ('data' in res && (res as { data?: unknown }).data !== undefined) {
    return (res as { data: T }).data
  }
  return res as T
}

export function normalizeGuardConfig(raw?: Partial<SubscribeGuardConfig> | null): SubscribeGuardConfig {
  return {
    ...DEFAULT_SUBSCRIBE_GUARD_CONFIG,
    ...(raw ?? {}),
    tracker_error_keywords: Array.isArray(raw?.tracker_error_keywords)
      ? [...raw.tracker_error_keywords]
      : [...DEFAULT_SUBSCRIBE_GUARD_CONFIG.tracker_error_keywords],
    exclude_tags: Array.isArray(raw?.exclude_tags)
      ? [...raw.exclude_tags]
      : [...DEFAULT_SUBSCRIBE_GUARD_CONFIG.exclude_tags],
  }
}

export function useToolboxGuard(deps: { busy: Ref<boolean> }) {
  const toast = useToast()

  const guardBusyAction = ref<'' | 'dry' | 'run' | 'save' | 'item'>('')
  const guardDryReport = ref<GuardRunSummary | null>(null)
  const guardStatus = ref<GuardStatusResponse>({
    ...DEFAULT_SUBSCRIBE_GUARD_STATUS,
    config: normalizeGuardConfig(),
    stats: { ...DEFAULT_SUBSCRIBE_GUARD_STATUS.stats },
    last_run: { ...DEFAULT_SUBSCRIBE_GUARD_STATUS.last_run },
  })
  const subscribeGuardConfig = ref<SubscribeGuardConfig>(normalizeGuardConfig())

  function applyGuardStatus(data: GuardStatusResponse | null) {
    if (!data || typeof data !== 'object') return
    const cfg = normalizeGuardConfig(data.config)
    guardStatus.value = {
      ...DEFAULT_SUBSCRIBE_GUARD_STATUS,
      ...data,
      config: cfg,
      stats: { ...DEFAULT_SUBSCRIBE_GUARD_STATUS.stats, ...(data.stats ?? {}) },
      watchlist: Array.isArray(data.watchlist) ? data.watchlist : [],
      blacklist: Array.isArray(data.blacklist) ? data.blacklist : [],
      last_run: { ...DEFAULT_SUBSCRIBE_GUARD_STATUS.last_run, ...(data.last_run ?? {}) },
    }
    subscribeGuardConfig.value = cfg
  }

  async function loadGuardStatus() {
    try {
      const res = await api.get<GuardStatusResponse>('toolbox/subscribe-guard/status', { feedback: 'silent' })
      applyGuardStatus(unwrapData<GuardStatusResponse>(res))
    } catch {
      // Keep safe fallback defaults if backend endpoint is unavailable.
    }
  }

  async function handleSaveSubscribeGuard(cfg: SubscribeGuardConfig) {
    deps.busy.value = true
    guardBusyAction.value = 'save'
    try {
      const normalized = normalizeGuardConfig(cfg)
      const res = await api.post<GuardStatusResponse>('toolbox/subscribe-guard/config', normalized, {
        feedback: 'silent',
      })
      const data = unwrapData<GuardStatusResponse>(res)
      if (data && 'stats' in data) {
        applyGuardStatus(data)
      } else {
        subscribeGuardConfig.value = normalized
        await loadGuardStatus()
      }
      toast.success('追剧保护助手策略已保存')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '保存追剧保护策略失败')
    } finally {
      deps.busy.value = false
      guardBusyAction.value = ''
    }
  }

  async function handleDryRunGuard(cfg: SubscribeGuardConfig) {
    deps.busy.value = true
    guardBusyAction.value = 'dry'
    try {
      const res = await api.post<GuardRunSummary>('toolbox/subscribe-guard/dry-run', normalizeGuardConfig(cfg), {
        feedback: 'silent',
      })
      const report = unwrapData<GuardRunSummary>(res)
      if (report) {
        guardDryReport.value = report
        toast.info(report.summary || '模拟演练完成')
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '模拟演练失败')
    } finally {
      deps.busy.value = false
      guardBusyAction.value = ''
    }
  }

  async function handleRunGuardNow() {
    deps.busy.value = true
    guardBusyAction.value = 'run'
    try {
      const res = await api.post<{ report?: GuardRunSummary; status?: GuardStatusResponse }>(
        'toolbox/subscribe-guard/run',
        {},
        { feedback: 'silent' },
      )
      const data = unwrapData<{ report?: GuardRunSummary; status?: GuardStatusResponse }>(res)
      if (data?.status) {
        applyGuardStatus(data.status)
      } else {
        await loadGuardStatus()
      }
      if (data?.report) {
        guardDryReport.value = data.report
        toast.success(data.report.summary || '追剧保护巡检完成')
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '执行追剧保护巡检失败')
    } finally {
      deps.busy.value = false
      guardBusyAction.value = ''
    }
  }

  async function handleGuardItemAction(item: GuardWatchItem) {
    deps.busy.value = true
    guardBusyAction.value = 'item'
    try {
      const res = await api.post<GuardStatusResponse>(
        'toolbox/subscribe-guard/item-action',
        {
          action: item.action_key,
          sub_id: item.sub_id ?? '',
          blacklist_key: item.id,
        },
        { feedback: 'silent' },
      )
      const data = unwrapData<GuardStatusResponse>(res)
      if (data) applyGuardStatus(data)
      else await loadGuardStatus()
      toast.success(`已执行「${item.action_text}」`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '操作执行失败')
    } finally {
      deps.busy.value = false
      guardBusyAction.value = ''
    }
  }

  return {
    guardStatus,
    guardBusyAction,
    guardDryReport,
    subscribeGuardConfig,
    applyGuardStatus,
    loadGuardStatus,
    handleSaveSubscribeGuard,
    handleDryRunGuard,
    handleRunGuardNow,
    handleGuardItemAction,
  }
}

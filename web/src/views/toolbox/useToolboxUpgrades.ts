import api from '@/api'
import { useToast } from 'vue-toastification'
import {
  DEFAULT_LINKED_DELETE_WORKBENCH,
  DEFAULT_REMOTE_IDENTIFIERS,
  DEFAULT_SITE_SIGNIN_STATUS,
  type AutoSignInConfig,
  type DownloaderClientInfo,
  type LinkedDeleteDualConfig,
  type LinkedDeleteWorkbenchResponse,
  type RemoteIdentifiersConfig,
  type RemoteIdentifiersResponse,
  type SiteSignInStatusResponse,
  type TrackerReplaceReport,
  type TrackerReplaceRequestPayload,
} from './toolboxUpgradeTypes'

function unwrap<T>(res: unknown): T | null {
  if (!res || typeof res !== 'object') return null
  if ('data' in res && (res as { data?: unknown }).data !== undefined) {
    return (res as { data: T }).data
  }
  return res as T
}

export function useToolboxUpgrades(opts: { busy: Ref<boolean>; onAfterMutate?: () => Promise<void> }) {
  const toast = useToast()

  const linkedWorkbench = ref<LinkedDeleteWorkbenchResponse>(structuredClone(DEFAULT_LINKED_DELETE_WORKBENCH))
  const signInStatus = ref<SiteSignInStatusResponse>(structuredClone(DEFAULT_SITE_SIGNIN_STATUS))
  const remoteIdentData = ref<RemoteIdentifiersResponse>(structuredClone(DEFAULT_REMOTE_IDENTIFIERS))
  const downloaderClients = ref<DownloaderClientInfo[]>([])
  const trackerReport = ref<TrackerReplaceReport | null>(null)
  const upgradeBusyAction = ref('')

  async function loadLinkedWorkbench() {
    try {
      const res = await api.get<LinkedDeleteWorkbenchResponse>('strm/linked-delete/workbench', { feedback: 'silent' })
      const data = unwrap<LinkedDeleteWorkbenchResponse>(res)
      if (data && data.config) {
        linkedWorkbench.value = {
          ...DEFAULT_LINKED_DELETE_WORKBENCH,
          ...data,
          config: {
            local: {
              ...DEFAULT_LINKED_DELETE_WORKBENCH.config.local,
              ...data.config.local,
              path_mappings: Array.isArray(data.config.local?.path_mappings) ? data.config.local.path_mappings : [],
              exclude_paths: Array.isArray(data.config.local?.exclude_paths) ? data.config.local.exclude_paths : [],
            },
            cloud: {
              ...DEFAULT_LINKED_DELETE_WORKBENCH.config.cloud,
              ...data.config.cloud,
            },
          },
          strm_rules: Array.isArray(data.strm_rules) ? data.strm_rules : [],
          queue: Array.isArray(data.queue) ? data.queue : [],
          history: Array.isArray(data.history) ? data.history : [],
          downloaders: Array.isArray(data.downloaders) ? data.downloaders : [],
          stats: { ...DEFAULT_LINKED_DELETE_WORKBENCH.stats, ...(data.stats ?? {}) },
        }
      }
    } catch {
      // Keep graceful default
    }
  }

  async function saveLinkedWorkbenchConfig(config: LinkedDeleteDualConfig, webhookSecret: string) {
    opts.busy.value = true
    upgradeBusyAction.value = 'linked_save'
    try {
      await api.post('strm/linked-delete/config', { config, webhook_secret: webhookSecret })
      toast.success('Emby 联动删除配置已保存')
      await loadLinkedWorkbench()
      if (opts.onAfterMutate) await opts.onAfterMutate()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '保存失败')
    } finally {
      opts.busy.value = false
      upgradeBusyAction.value = ''
    }
  }

  async function undoLinkedDeleteItem(id: string) {
    opts.busy.value = true
    upgradeBusyAction.value = `undo:${id}`
    try {
      await api.post(`strm/linked-delete/${encodeURIComponent(id)}/undo`, {})
      toast.success('已撤销该条联动删除任务')
      await loadLinkedWorkbench()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '撤销失败')
    } finally {
      opts.busy.value = false
      upgradeBusyAction.value = ''
    }
  }

  async function deleteLinkedDeleteRecord(id: string) {
    opts.busy.value = true
    upgradeBusyAction.value = `del:${id}`
    try {
      await api.delete(`strm/linked-delete/${encodeURIComponent(id)}`)
      toast.success('已移除该条历史记录')
      await loadLinkedWorkbench()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '删除历史失败')
    } finally {
      opts.busy.value = false
      upgradeBusyAction.value = ''
    }
  }

  async function loadSignInStatus() {
    try {
      const res = await api.get<SiteSignInStatusResponse>('site/signin/status', { feedback: 'silent' })
      const data = unwrap<SiteSignInStatusResponse>(res)
      if (data && data.config) {
        signInStatus.value = {
          ...DEFAULT_SITE_SIGNIN_STATUS,
          ...data,
          config: {
            ...DEFAULT_SITE_SIGNIN_STATUS.config,
            ...data.config,
            sign_sites: Array.isArray(data.config.sign_sites) ? data.config.sign_sites : [],
            login_sites: Array.isArray(data.config.login_sites) ? data.config.login_sites : [],
            site_adapters: data.config.site_adapters ?? {},
          },
          sites: Array.isArray(data.sites) ? data.sites : [],
          history: Array.isArray(data.history) ? data.history : [],
          random_times: Array.isArray(data.random_times) ? data.random_times : [],
          today_stats: { ...DEFAULT_SITE_SIGNIN_STATUS.today_stats, ...(data.today_stats ?? {}) },
        }
      }
    } catch {
      // Keep graceful default
    }
  }

  async function saveSignInConfig(cfg: AutoSignInConfig) {
    opts.busy.value = true
    upgradeBusyAction.value = 'signin_save'
    try {
      await api.post('site/signin/config', cfg)
      toast.success('站点自动签到策略已保存')
      await loadSignInStatus()
      if (opts.onAfterMutate) await opts.onAfterMutate()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '保存签到策略失败')
    } finally {
      opts.busy.value = false
      upgradeBusyAction.value = ''
    }
  }

  async function runSignInBatch(siteId = '', force = false) {
    opts.busy.value = true
    upgradeBusyAction.value = siteId ? `signin:${siteId}` : 'signin_run'
    try {
      await api.post('site/signin/run', { site_id: siteId, force })
      toast.success(siteId ? '单站重签已完成' : '批量签到与保号已完成')
      await loadSignInStatus()
      if (opts.onAfterMutate) await opts.onAfterMutate()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '签到执行失败')
    } finally {
      opts.busy.value = false
      upgradeBusyAction.value = ''
    }
  }

  async function clearSignInTodayCache() {
    opts.busy.value = true
    upgradeBusyAction.value = 'signin_cache'
    try {
      await api.post('site/signin/clear-cache', {})
      toast.success('已清理本日签到缓存')
      await loadSignInStatus()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '清理缓存失败')
    } finally {
      opts.busy.value = false
      upgradeBusyAction.value = ''
    }
  }

  async function loadRemoteIdentifiers() {
    try {
      const res = await api.get<RemoteIdentifiersResponse>('system/remote-identifiers', { feedback: 'silent' })
      const data = unwrap<RemoteIdentifiersResponse>(res)
      if (data && data.config) {
        remoteIdentData.value = {
          ...DEFAULT_REMOTE_IDENTIFIERS,
          ...data,
          config: { ...DEFAULT_REMOTE_IDENTIFIERS.config, ...data.config },
          status: {
            ...DEFAULT_REMOTE_IDENTIFIERS.status,
            ...(data.status ?? {}),
            sources: Array.isArray(data.status?.sources) ? data.status.sources : [],
          },
          preview: {
            ...DEFAULT_REMOTE_IDENTIFIERS.preview,
            ...(data.preview ?? {}),
            local_words: Array.isArray(data.preview?.local_words) ? data.preview.local_words : [],
            remote_words: Array.isArray(data.preview?.remote_words) ? data.preview.remote_words : [],
          },
          recommended_urls: Array.isArray(data.recommended_urls) ? data.recommended_urls : [],
        }
      }
    } catch {
      // Keep graceful default
    }
  }

  async function saveRemoteIdentifiersConfig(cfg: RemoteIdentifiersConfig) {
    opts.busy.value = true
    upgradeBusyAction.value = 'remote_save'
    try {
      await api.post('system/remote-identifiers/config', cfg)
      toast.success('远程识别词配置已保存')
      await loadRemoteIdentifiers()
      if (opts.onAfterMutate) await opts.onAfterMutate()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '保存失败')
    } finally {
      opts.busy.value = false
      upgradeBusyAction.value = ''
    }
  }

  async function syncRemoteIdentifiersNow(cfg?: RemoteIdentifiersConfig) {
    opts.busy.value = true
    upgradeBusyAction.value = 'remote_sync'
    try {
      if (cfg) {
        await api.post('system/remote-identifiers/config', cfg)
      }
      const res = await api.post<{ message?: string }>('system/remote-identifiers/sync', {})
      const msg =
        (res && typeof res === 'object' && 'message' in res && typeof res.message === 'string' && res.message) ||
        '远端识别词同步完成并已热加载 WASM'
      toast.success(msg)
      await loadRemoteIdentifiers()
      if (opts.onAfterMutate) await opts.onAfterMutate()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '同步失败')
    } finally {
      opts.busy.value = false
      upgradeBusyAction.value = ''
    }
  }

  async function loadDownloaderClients() {
    try {
      const res = await api.get<DownloaderClientInfo[]>('download/clients', { feedback: 'silent' })
      const list = unwrap<DownloaderClientInfo[]>(res)
      if (Array.isArray(list)) {
        downloaderClients.value = list
      }
    } catch {
      // Ignore gracefully
    }
  }

  async function runTrackerReplaceDetailed(payload: TrackerReplaceRequestPayload) {
    opts.busy.value = true
    upgradeBusyAction.value = payload.dry_run ? 'tracker_dry' : 'tracker_run'
    try {
      const res = await api.post<TrackerReplaceReport>('download/tracker-replace', payload)
      const rep = unwrap<TrackerReplaceReport>(res)
      if (rep) {
        trackerReport.value = rep
        if (rep.dry_run) {
          toast.info(`模拟预览完成：扫描 ${rep.scanned} 个种子，命中 ${rep.matched} 条 Tracker`)
        } else {
          toast.success(`批量替换完成：成功 ${rep.updated} 条${rep.failed > 0 ? `，失败 ${rep.failed} 条` : ''}`)
        }
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Tracker 替换失败')
    } finally {
      opts.busy.value = false
      upgradeBusyAction.value = ''
    }
  }

  return {
    linkedWorkbench,
    signInStatus,
    remoteIdentData,
    downloaderClients,
    trackerReport,
    upgradeBusyAction,
    loadLinkedWorkbench,
    saveLinkedWorkbenchConfig,
    undoLinkedDeleteItem,
    deleteLinkedDeleteRecord,
    loadSignInStatus,
    saveSignInConfig,
    runSignInBatch,
    clearSignInTodayCache,
    loadRemoteIdentifiers,
    saveRemoteIdentifiersConfig,
    syncRemoteIdentifiersNow,
    loadDownloaderClients,
    runTrackerReplaceDetailed,
  }
}

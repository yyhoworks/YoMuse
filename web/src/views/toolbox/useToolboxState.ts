import api from '@/api'
import { getActivePinia } from 'pinia'
import { useGlobalSettingsStore } from '@/stores/global'
import { isStrmEnabled } from '@/utils/strmFeature'
import { useToast } from 'vue-toastification'
import { normalizePolicyFromServer } from './butlerHelpers'
import {
  DEFAULT_AUTO_CLEAN_POLICY,
  DEFAULT_SUBSCRIBE_GUARD_CONFIG,
  DEFAULT_TOOLBOX_REGISTRY,
  type AutoCleanPolicy,
  type AutoCleanReport,
  type ButlerStatusResponse,
  type LinkedDeleteConfig,
  type SchedulerJobInfo,
  type SiteSignInItem,
  type SubscribeGuardConfig,
  type ToolboxDialogKind,
  type ToolboxPresetId,
  type ToolboxRegistryItem,
  type ToolboxRegistryResponse,
  type ToolResultRecord,
} from './toolboxTypes'

function nowClock(): string {
  return new Date().toLocaleTimeString('zh-CN', { hour12: false })
}

function unwrapData<T>(res: unknown): T | null {
  if (!res || typeof res !== 'object') return null
  if ('data' in res && (res as { data?: unknown }).data !== undefined) {
    return (res as { data: T }).data
  }
  return res as T
}

export function useToolboxState() {
  const toast = useToast()

  const loading = ref(false)
  const busy = ref(false)
  const runningToolId = ref<string | null>(null)
  const savingToolId = ref<string | null>(null)
  const activeDialog = ref<ToolboxDialogKind>(null)
  const managerDialogOpen = ref(false)
  const activeResultToolId = ref<string | null>(null)
  const activePreset = ref<string>('full')
  const registryTools = ref<ToolboxRegistryItem[]>(DEFAULT_TOOLBOX_REGISTRY.map(item => ({ ...item })))
  const strmEnabledFallback = ref(true)

  const strmEnabled = computed(() => {
    if (getActivePinia()) return isStrmEnabled()
    return strmEnabledFallback.value
  })

  function syncGlobalStrmFlag(enabled: boolean) {
    strmEnabledFallback.value = enabled
    if (getActivePinia()) {
      const store = useGlobalSettingsStore()
      store.setData({ ...store.getData, ENABLE_STRM: enabled })
    }
  }

  function applyRegistrySnapshot(snap: ToolboxRegistryResponse | null) {
    if (!snap || typeof snap !== 'object') return
    if (typeof snap.preset === 'string' && snap.preset.trim()) {
      activePreset.value = snap.preset.trim()
    }
    if (typeof snap.strm_enabled === 'boolean') {
      syncGlobalStrmFlag(snap.strm_enabled)
    }
    if (Array.isArray(snap.tools) && snap.tools.length > 0) {
      registryTools.value = snap.tools
    }
  }

  function isToolEnabled(id: string): boolean {
    return registryTools.value.find(item => item.id === id)?.enabled ?? true
  }

  function isToolVisible(id: string): boolean {
    return registryTools.value.find(item => item.id === id)?.visible ?? true
  }

  const visibleToolCount = computed(() => registryTools.value.filter(item => item.visible).length)
  const disabledToolCount = computed(() => registryTools.value.filter(item => !item.enabled).length)

  const cleanPolicy = ref<AutoCleanPolicy>({ ...DEFAULT_AUTO_CLEAN_POLICY })
  const cleanReport = ref<AutoCleanReport | null>(null)
  const butlerBusyAction = ref<'' | 'refresh' | 'dry' | 'run' | 'save'>('')
  const butlerStatus = ref<ButlerStatusResponse>({
    version: '1.4.3',
    policy: { ...DEFAULT_AUTO_CLEAN_POLICY },
    warnings: [],
    last_run: {
      time: '',
      dry_run: true,
      scanned: 0,
      deleted: 0,
      hr_protected: 0,
      hr_released: 0,
      site_blocked: 0,
      site_tags_added: 0,
      hr_tags_added: 0,
      unused_tags_removed: 0,
      summary: '',
    },
    watchlist: { total: 0, items: [] },
    clean_history: [],
    stats: {
      protected_total: 0,
      seeding_count: 0,
      site_blocked_count: 0,
      ready_count: 0,
      error_count: 0,
      recent_cleaned_count: 0,
      verify_site_count: 0,
      last_unused_tags_removed: 0,
    },
    sites: [],
    qb_connected: false,
  })
  const subscribeGuardConfig = ref<SubscribeGuardConfig>({ ...DEFAULT_SUBSCRIBE_GUARD_CONFIG })
  const linkedDeleteConfig = ref<LinkedDeleteConfig>({
    delay_seconds: 600,
    webhook_secret: '',
    secret_configured: false,
  })
  const jobs = ref<SchedulerJobInfo[]>([])
  const excludedSignInSites = ref<string[]>([])
  const resultMap = reactive<Record<string, ToolResultRecord>>({})

  const activeResultRecord = computed(() =>
    activeResultToolId.value ? (resultMap[activeResultToolId.value] ?? null) : null,
  )

  const webhookUrl = computed(() => {
    const origin = typeof window !== 'undefined' ? window.location.origin : 'http://192.168.1.10:8798'
    const tokenHint = linkedDeleteConfig.value.secret_configured ? '<你的Webhook密钥>' : '<你的Emby_API_Key>'
    return `${origin}/api/v1/webhook/emby?secret=${tokenHint}`
  })

  function findJob(id: string): SchedulerJobInfo | undefined {
    return jobs.value.find(item => item.id === id)
  }

  function formatJobState(id: string): string {
    const rec = resultMap[id]
    if (rec) return `${rec.time.slice(0, 5)} · ${rec.shortSummary}`
    const job = findJob(id)
    if (!job) return '等待调度'
    if (job.status === '正在运行') return '正在运行…'
    if (job.last_err) return `上次失败：${job.last_err}`
    if (job.last_run) return `上次执行：${job.last_run.slice(5, 16)}`
    return job.status || '等待调度'
  }

  async function loadButlerStatus() {
    try {
      const res = await api.get<ButlerStatusResponse>('download/butler/status', { feedback: 'silent' })
      const data = unwrapData<ButlerStatusResponse>(res)
      if (data && typeof data === 'object' && data.stats) {
        butlerStatus.value = {
          ...butlerStatus.value,
          ...data,
          policy: normalizePolicyFromServer(data.policy),
          warnings: Array.isArray(data.warnings) ? data.warnings : [],
          watchlist: data.watchlist ?? { total: 0, items: [] },
          clean_history: Array.isArray(data.clean_history) ? data.clean_history : [],
          sites: Array.isArray(data.sites) ? data.sites : [],
        }
        cleanPolicy.value = normalizePolicyFromServer(data.policy)
      }
    } catch {
      // Keep graceful fallback when backend butler endpoint is unavailable.
    }
  }

  async function loadAll() {
    loading.value = true
    try {
      const [schedRes, envRes, cleanRes, guardRes, exclRes, butlerRes, regRes] = await Promise.allSettled([
        api.get<SchedulerJobInfo[]>('system/scheduler', { feedback: 'silent' }),
        api.get<Record<string, unknown>>('system/env', { feedback: 'silent' }),
        api.get<{ value?: Partial<AutoCleanPolicy> }>('system/setting/ToolQBAutoClean', { feedback: 'silent' }),
        api.get<{ value?: Partial<SubscribeGuardConfig> }>('system/setting/ToolSubscribeGuard', { feedback: 'silent' }),
        api.get<{ value?: string[] }>('system/setting/ToolSignInExcludedSites', { feedback: 'silent' }),
        api.get<ButlerStatusResponse>('download/butler/status', { feedback: 'silent' }),
        api.get<ToolboxRegistryResponse>('toolbox/registry', { feedback: 'silent' }),
      ])

      if (schedRes.status === 'fulfilled') {
        const list = unwrapData<SchedulerJobInfo[]>(schedRes.value)
        if (Array.isArray(list)) jobs.value = list
      }

      if (envRes.status === 'fulfilled') {
        const envData = unwrapData<Record<string, unknown>>(envRes.value) ?? {}
        const delay = Number(envData.LINKED_DELETE_DELAY_SECONDS)
        linkedDeleteConfig.value = {
          delay_seconds: Number.isFinite(delay) && delay >= 0 ? delay : 600,
          webhook_secret: '',
          secret_configured: Boolean(envData.WEBHOOK_SECRET_CONFIGURED),
        }
        if (typeof envData.TORRENT_TAG === 'string' && envData.TORRENT_TAG.trim()) {
          cleanPolicy.value.base_tag = envData.TORRENT_TAG.trim()
        }
      }

      if (cleanRes.status === 'fulfilled') {
        const val = unwrapData<{ value?: Partial<AutoCleanPolicy> }>(cleanRes.value)?.value
        if (val && typeof val === 'object') {
          cleanPolicy.value = normalizePolicyFromServer(val)
        }
      }

      if (butlerRes.status === 'fulfilled') {
        const data = unwrapData<ButlerStatusResponse>(butlerRes.value)
        if (data && typeof data === 'object' && data.stats) {
          butlerStatus.value = {
            ...butlerStatus.value,
            ...data,
            policy: normalizePolicyFromServer(data.policy),
            warnings: Array.isArray(data.warnings) ? data.warnings : [],
            watchlist: data.watchlist ?? { total: 0, items: [] },
            clean_history: Array.isArray(data.clean_history) ? data.clean_history : [],
            sites: Array.isArray(data.sites) ? data.sites : [],
          }
          if (!cleanRes || cleanRes.status !== 'fulfilled') {
            cleanPolicy.value = normalizePolicyFromServer(data.policy)
          }
        }
      }

      if (guardRes.status === 'fulfilled') {
        const val = unwrapData<{ value?: Partial<SubscribeGuardConfig> }>(guardRes.value)?.value
        if (val && typeof val === 'object') {
          subscribeGuardConfig.value = { ...DEFAULT_SUBSCRIBE_GUARD_CONFIG, ...val }
        }
      }

      if (exclRes.status === 'fulfilled') {
        const val = unwrapData<{ value?: string[] }>(exclRes.value)?.value
        if (Array.isArray(val)) excludedSignInSites.value = val
      }

      if (regRes.status === 'fulfilled') {
        applyRegistrySnapshot(unwrapData<ToolboxRegistryResponse>(regRes.value))
      }
    } finally {
      loading.value = false
    }
  }

  async function handleUpdateToolPref(payload: { id: string; enabled?: boolean; visible?: boolean }) {
    savingToolId.value = payload.id
    try {
      const res = await api.post<ToolboxRegistryResponse>('toolbox/preferences', payload, { feedback: 'silent' })
      applyRegistrySnapshot(unwrapData<ToolboxRegistryResponse>(res))
      const tool = registryTools.value.find(item => item.id === payload.id)
      const name = tool?.name ?? payload.id
      if (typeof payload.enabled === 'boolean') {
        toast.success(payload.enabled ? `已启用「${name}」` : `已停用「${name}」，关联定时任务已暂停`)
      } else if (typeof payload.visible === 'boolean') {
        toast.info(payload.visible ? `已在工具箱显示「${name}」` : `已隐藏「${name}」卡片`)
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '更新工具箱偏好失败')
    } finally {
      savingToolId.value = null
    }
  }

  async function handleApplyPreset(preset: ToolboxPresetId) {
    busy.value = true
    try {
      const res = await api.post<ToolboxRegistryResponse>('toolbox/preset', { preset }, { feedback: 'silent' })
      applyRegistrySnapshot(unwrapData<ToolboxRegistryResponse>(res))
      const labelMap: Record<ToolboxPresetId, string> = {
        full: '全功能（PT + 网盘）',
        local: '纯本地 PT 玩家',
        lite: '极简追剧模式',
      }
      toast.success(`已切换至「${labelMap[preset]}」预设`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '应用预设失败')
    } finally {
      busy.value = false
    }
  }

  async function handleSaveCleanPolicy(policy: AutoCleanPolicy) {
    busy.value = true
    butlerBusyAction.value = 'save'
    try {
      await api.post('system/setting/ToolQBAutoClean', policy)
      cleanPolicy.value = normalizePolicyFromServer(policy)
      toast.success('QB 任务管家策略已保存')
      await loadButlerStatus()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '保存失败')
    } finally {
      busy.value = false
      butlerBusyAction.value = ''
    }
  }

  async function handleRunClean(policy: AutoCleanPolicy, dryRun: boolean) {
    busy.value = true
    butlerBusyAction.value = dryRun ? 'dry' : 'run'
    try {
      const endpoint = dryRun ? 'download/butler/dry-run' : 'download/butler/run'
      const res = await api.post<AutoCleanReport>(endpoint, { ...policy, dry_run: dryRun })
      const report = unwrapData<AutoCleanReport>(res)
      if (report) {
        cleanReport.value = report
        if (dryRun) {
          toast.info(`模拟演练完成：扫描 ${report.scanned} 个，命中候选 ${report.candidates?.length ?? 0} 个`)
        } else {
          toast.success(`清理完成：已删除 ${report.deleted} 个任务（H&R 保护 ${report.skipped_hr} 个）`)
        }
      }
      await loadButlerStatus()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '清理执行失败')
    } finally {
      busy.value = false
      butlerBusyAction.value = ''
    }
  }

  async function handleButlerRefreshSiteCache() {
    busy.value = true
    butlerBusyAction.value = 'refresh'
    try {
      const res = await api.post<AutoCleanReport>('download/butler/refresh-site-cache', {})
      const report = unwrapData<AutoCleanReport>(res)
      if (report) {
        cleanReport.value = report
      }
      await loadButlerStatus()
      toast.success('已清空站方 H&R 缓存并完成最新复核')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '站方 H&R 核验失败')
    } finally {
      busy.value = false
      butlerBusyAction.value = ''
    }
  }

  async function handleRunTrackerReplace(origUrl: string, newUrl: string) {
    busy.value = true
    try {
      const res = await api.post<{ updated?: number }>('download/tracker-replace', {
        orig_url: origUrl,
        new_url: newUrl,
      })
      const data = unwrapData<{ updated?: number }>(res)
      toast.success(`批量替换完成：共更新 ${data?.updated ?? 0} 个种子 Tracker`)
      activeDialog.value = null
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Tracker 替换失败')
    } finally {
      busy.value = false
    }
  }

  async function handleSaveLinkedDelete(cfg: LinkedDeleteConfig) {
    busy.value = true
    try {
      const payload: Record<string, unknown> = {
        LINKED_DELETE_DELAY_SECONDS: Math.max(0, Number(cfg.delay_seconds) || 0),
      }
      if (cfg.webhook_secret.trim()) {
        payload.WEBHOOK_SECRET = cfg.webhook_secret.trim()
      }
      await api.post('system/env', payload)
      linkedDeleteConfig.value = {
        delay_seconds: Math.max(0, Number(cfg.delay_seconds) || 0),
        webhook_secret: '',
        secret_configured: linkedDeleteConfig.value.secret_configured || Boolean(cfg.webhook_secret.trim()),
      }
      activeDialog.value = null
      toast.success('Emby 联动删除配置已保存')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '保存失败')
    } finally {
      busy.value = false
    }
  }

  async function handleSaveSubscribeGuard(cfg: SubscribeGuardConfig) {
    busy.value = true
    try {
      const normalized: SubscribeGuardConfig = {
        enabled: cfg.enabled,
        idle_days: Math.max(7, Number(cfg.idle_days) || 45),
        stall_hours: Math.max(1, Number(cfg.stall_hours) || 12),
      }
      await api.post('system/setting/ToolSubscribeGuard', normalized)
      subscribeGuardConfig.value = normalized
      activeDialog.value = null
      toast.success('追剧保护助手配置已保存')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '保存失败')
    } finally {
      busy.value = false
    }
  }

  async function runSiteSignInNow() {
    runningToolId.value = 'site_signin'
    try {
      const res = await api.post<{
        message?: string
        data?: { results?: SiteSignInItem[]; signed?: number; failed?: number; skipped?: number; no_page?: number }
        results?: SiteSignInItem[]
      }>('site/signin')
      const payload = unwrapData<{ results?: SiteSignInItem[]; signed?: number; failed?: number; skipped?: number; no_page?: number }>(res)
      const rows = Array.isArray(payload?.results) ? payload.results : Array.isArray(res) ? (res as SiteSignInItem[]) : []
      const signed = payload?.signed ?? rows.filter(r => r.status === 'ok' || (r.ok && !r.skipped)).length
      const failed = payload?.failed ?? rows.filter(r => r.status === 'failed' || (!r.ok && !r.skipped)).length
      const skipped = payload?.skipped ?? rows.filter(r => r.skipped || r.status === 'no_page' || r.status === 'ignored').length
      const excludedSet = new Set(excludedSignInSites.value.map(s => s.toLowerCase()))
      const msg =
        (res && typeof res === 'object' && 'message' in res && typeof res.message === 'string' && res.message) ||
        `签到完成：成功 ${signed} 个，跳过 ${skipped} 个，失败 ${failed} 个`

      resultMap.site_signin = {
        toolId: 'site_signin',
        title: '站点自动签到结果',
        summary: msg,
        shortSummary: `成功 ${signed}${skipped > 0 ? ` / 跳过 ${skipped}` : ''}${failed > 0 ? ` / 失败 ${failed}` : ''}`,
        time: nowClock(),
        level: failed > 0 ? 'warning' : signed > 0 ? 'success' : 'info',
        rerunLabel: '重新签到',
        hintText: '点某站点右侧「忽略签到」后，后续自动签到将自动跳过该站',
        items: rows.map((r, idx) => {
          const isSkip = r.skipped || r.status === 'no_page' || r.status === 'ignored' || r.status === 'skipped'
          const isOk = r.status === 'ok' || (r.ok && !isSkip)
          const ignored = Boolean(r.ignored) || excludedSet.has(r.site.toLowerCase())
          return {
            key: `${r.site}-${idx}`,
            label: r.site,
            status: isOk ? 'ok' : isSkip ? 'skip' : 'error',
            badge: r.status === 'no_page' ? '无签到页' : isOk ? '成功' : isSkip ? '跳过' : '失败',
            detail: r.message,
            ignorable: true,
            ignored,
          }
        }),
      }
      activeResultToolId.value = 'site_signin'
      if (failed > 0) toast.warning(msg)
      else if (signed > 0) toast.success(msg)
      else toast.info(msg)
      await loadAll()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '站点签到执行失败')
    } finally {
      runningToolId.value = null
    }
  }

  let signInIgnoreQueue: Promise<void> = Promise.resolve()
  const togglingSignInSites = new Set<string>()

  async function toggleSignInIgnore(siteName: string) {
    const key = siteName.toLowerCase()
    if (togglingSignInSites.has(key)) return
    togglingSignInSites.add(key)

    const task = signInIgnoreQueue.then(async () => {
      const exists = excludedSignInSites.value.some(s => s.toLowerCase() === key)
      const next = exists
        ? excludedSignInSites.value.filter(s => s.toLowerCase() !== key)
        : [...excludedSignInSites.value, siteName]
      try {
        await api.post('system/setting/ToolSignInExcludedSites', next)
        excludedSignInSites.value = next
        const rec = resultMap.site_signin
        if (rec) {
          rec.items = rec.items.map(it =>
            it.label.toLowerCase() === key ? { ...it, ignored: !exists, status: !exists ? 'skip' : it.status } : it,
          )
        }
        toast.success(exists ? `已恢复「${siteName}」参与自动签到` : `已将「${siteName}」加入签到忽略名单`)
      } catch (err) {
        toast.error(err instanceof Error ? err.message : '保存忽略名单失败')
      } finally {
        togglingSignInSites.delete(key)
      }
    })
    signInIgnoreQueue = task.catch(() => {})
    return task
  }

  async function triggerJob(jobId: string, label: string) {
    runningToolId.value = jobId
    try {
      const res = await api.post<{ message?: string }>('system/runscheduler', { jobid: jobId, sync: true })
      const msg =
        (res && typeof res === 'object' && 'message' in res && typeof res.message === 'string' && res.message) ||
        '执行完成'
      resultMap[jobId] = {
        toolId: jobId,
        title: `${label}结果`,
        summary: `${label}：${msg}`,
        shortSummary: msg,
        time: nowClock(),
        level: 'success',
        rerunLabel: '再次执行',
        items: [],
      }
      toast.success(`${label}：${msg}`)
      await loadAll()
    } catch (err) {
      const msg = err instanceof Error ? err.message : `${label}执行失败`
      resultMap[jobId] = {
        toolId: jobId,
        title: `${label}失败`,
        summary: msg,
        shortSummary: '执行失败',
        time: nowClock(),
        level: 'error',
        rerunLabel: '重试',
        items: [],
      }
      activeResultToolId.value = jobId
      toast.error(msg)
    } finally {
      runningToolId.value = null
    }
  }

  function handleResultRerun(toolId: string) {
    if (toolId === 'site_signin') void runSiteSignInNow()
    else if (toolId === 'subscribe_guards') void triggerJob('subscribe_guards', '追剧保护巡检')
    else if (toolId === 'remote_identifiers') void triggerJob('remote_identifiers', '远程识别词同步')
  }

  async function copyWebhookUrl() {
    try {
      await navigator.clipboard.writeText(webhookUrl.value)
      toast.success('Emby Webhook 地址已复制')
    } catch {
      toast.info('请手动复制输入框中的回调地址')
    }
  }

  return {
    loading,
    busy,
    runningToolId,
    savingToolId,
    activeDialog,
    managerDialogOpen,
    activeResultToolId,
    activeResultRecord,
    activePreset,
    registryTools,
    visibleToolCount,
    disabledToolCount,
    strmEnabled,
    isToolEnabled,
    isToolVisible,
    handleUpdateToolPref,
    handleApplyPreset,
    cleanPolicy,
    cleanReport,
    butlerStatus,
    butlerBusyAction,
    subscribeGuardConfig,
    linkedDeleteConfig,
    resultMap,
    webhookUrl,
    formatJobState,
    loadAll,
    loadButlerStatus,
    handleSaveCleanPolicy,
    handleRunClean,
    handleButlerRefreshSiteCache,
    handleRunTrackerReplace,
    handleSaveLinkedDelete,
    handleSaveSubscribeGuard,
    runSiteSignInNow,
    toggleSignInIgnore,
    triggerJob,
    handleResultRerun,
    copyWebhookUrl,
  }
}

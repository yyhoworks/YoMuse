import api from '@/api'
import { useToast } from 'vue-toastification'
import {
  DEFAULT_AUTO_CLEAN_POLICY,
  DEFAULT_DOWNLOAD_TAG_CONFIG,
  DEFAULT_SUBSCRIBE_GUARD_CONFIG,
  type AutoCleanPolicy,
  type AutoCleanReport,
  type DownloadSiteTagConfig,
  type LinkedDeleteConfig,
  type SchedulerJobInfo,
  type SiteSignInItem,
  type SubscribeGuardConfig,
  type ToolboxDialogKind,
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
  const activeDialog = ref<ToolboxDialogKind>(null)
  const activeResultToolId = ref<string | null>(null)

  const cleanPolicy = ref<AutoCleanPolicy>({ ...DEFAULT_AUTO_CLEAN_POLICY })
  const cleanReport = ref<AutoCleanReport | null>(null)
  const downloadTagConfig = ref<DownloadSiteTagConfig>({ ...DEFAULT_DOWNLOAD_TAG_CONFIG })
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

  async function loadAll() {
    loading.value = true
    try {
      const [schedRes, envRes, cleanRes, tagRes, guardRes, exclRes] = await Promise.allSettled([
        api.get<SchedulerJobInfo[]>('system/scheduler', { feedback: 'silent' }),
        api.get<Record<string, unknown>>('system/env', { feedback: 'silent' }),
        api.get<{ value?: Partial<AutoCleanPolicy> }>('system/setting/ToolQBAutoClean', { feedback: 'silent' }),
        api.get<{ value?: Partial<DownloadSiteTagConfig> }>('system/setting/ToolDownloadSiteTag', { feedback: 'silent' }),
        api.get<{ value?: Partial<SubscribeGuardConfig> }>('system/setting/ToolSubscribeGuard', { feedback: 'silent' }),
        api.get<{ value?: string[] }>('system/setting/ToolSignInExcludedSites', { feedback: 'silent' }),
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
          downloadTagConfig.value.base_tag = envData.TORRENT_TAG.trim()
        }
      }

      if (cleanRes.status === 'fulfilled') {
        const val = unwrapData<{ value?: Partial<AutoCleanPolicy> }>(cleanRes.value)?.value
        if (val && typeof val === 'object') {
          cleanPolicy.value = {
            ...DEFAULT_AUTO_CLEAN_POLICY,
            ...val,
            exclude_tags: Array.isArray(val.exclude_tags) ? val.exclude_tags : DEFAULT_AUTO_CLEAN_POLICY.exclude_tags,
          }
        }
      }

      if (tagRes.status === 'fulfilled') {
        const val = unwrapData<{ value?: Partial<DownloadSiteTagConfig> }>(tagRes.value)?.value
        if (val && typeof val === 'object') {
          downloadTagConfig.value = { ...DEFAULT_DOWNLOAD_TAG_CONFIG, ...val }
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
    } finally {
      loading.value = false
    }
  }

  async function handleSaveCleanPolicy(policy: AutoCleanPolicy) {
    busy.value = true
    try {
      await api.post('system/setting/ToolQBAutoClean', policy)
      cleanPolicy.value = { ...policy }
      toast.success('保种清理默认策略已保存')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '保存失败')
    } finally {
      busy.value = false
    }
  }

  async function handleRunClean(policy: AutoCleanPolicy, dryRun: boolean) {
    busy.value = true
    try {
      const res = await api.post<AutoCleanReport>('download/clean-seeding', { ...policy, dry_run: dryRun })
      const report = unwrapData<AutoCleanReport>(res)
      if (report) {
        cleanReport.value = report
        if (dryRun) {
          toast.info(`试运行完成：扫描 ${report.scanned} 个，命中候选 ${report.candidates?.length ?? 0} 个`)
        } else {
          toast.success(`清理完成：已删除 ${report.deleted} 个种子（HR 保护跳过 ${report.skipped_hr} 个）`)
        }
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '清理执行失败')
    } finally {
      busy.value = false
    }
  }

  async function handleSaveDownloadTag(cfg: DownloadSiteTagConfig) {
    busy.value = true
    try {
      await Promise.all([
        api.post('system/setting/ToolDownloadSiteTag', cfg),
        api.post('system/env', { TORRENT_TAG: cfg.base_tag.trim() || 'YoMuse' }),
      ])
      downloadTagConfig.value = { ...cfg }
      activeDialog.value = null
      toast.success('下载自动标签配置已保存')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '保存失败')
    } finally {
      busy.value = false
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
    activeDialog,
    activeResultToolId,
    activeResultRecord,
    cleanPolicy,
    cleanReport,
    downloadTagConfig,
    subscribeGuardConfig,
    linkedDeleteConfig,
    resultMap,
    webhookUrl,
    formatJobState,
    loadAll,
    handleSaveCleanPolicy,
    handleRunClean,
    handleSaveDownloadTag,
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

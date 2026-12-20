import api from '@/api'
import type { PickedCloudDir, TargetedDirSelection } from './StrmDirPickerDialog.vue'
import type { AccountDraft, RuleDraft } from './StrmDrawer.vue'
import type { StrmLogQueryParams } from './StrmLogsTab.vue'
import type {
  AccountDiagResult,
  CloudAccount,
  LinkedDeleteItem,
  StrmActivityCounts,
  StrmActivityEvent,
  StrmGenerateResponse,
  StrmJobRecord,
  StrmJobStatus,
  StrmLogEntry,
  StrmLogsResponse,
  StrmMigrateResponse,
  StrmOverviewResponse,
  StrmRepairResponse,
  StrmRule,
} from './strmTypes'

export interface PendingStrmDelete {
  kind: 'rule' | 'account'
  id: string
  name: string
  linkedRuleCount: number
}

export function getStrmErrorMessage(err: unknown, fallback: string): string {
  if (err && typeof err === 'object' && 'message' in err && typeof (err as { message?: unknown }).message === 'string') {
    return (err as { message: string }).message || fallback
  }
  return fallback
}

export function useStrmWorkbench(onApplyPickedDir?: (payload: PickedCloudDir) => void) {
  const activeTab = ref<'rules' | 'accounts' | 'logs' | 'ops'>('rules')
  const selectedAccountFilter = ref<string>('all')
  const loading = ref(false)
  const feedbackText = ref('')
  const feedbackType = ref<'info' | 'success' | 'error'>('info')

  const rules = ref<StrmRule[]>([])
  const ruleCounts = ref<Record<string, number>>({})
  const accounts = ref<CloudAccount[]>([])
  const jobs = ref<StrmJobRecord[]>([])
  const strmLogs = ref<StrmLogEntry[]>([])
  const activities = ref<StrmActivityEvent[]>([])
  const activityTotal = ref(0)
  const activityHasMore = ref(false)
  const activityCounts = ref<StrmActivityCounts>({ total: 0, generation: 0, playback: 0, maintenance: 0, issues: 0 })
  const activeLogView = ref<'generation' | 'playback' | 'live' | 'jobs'>('generation')
  const lastLogQuery = ref<StrmLogQueryParams>({
    kind: 'generation',
    outcome: 'all',
    ruleId: '',
    accountId: '',
    q: '',
    limit: 100,
    summary: true,
  })
  const logsLoading = ref(false)
  const runningJobId = ref('')
  const linkedDeleteQueue = ref<LinkedDeleteItem[]>([])
  const totalStrmCount = ref(0)
  const cacheHits = ref(0)
  const cacheMisses = ref(0)
  const jobStatus = ref<StrmJobStatus>({
    active: false,
    mode: '待机',
    target: '全部已启用规则',
    progress: 0,
    created: 0,
    skipped: 0,
    failed: 0,
  })

  const maintenanceOutput = ref('')
  const migrateOutputDir = ref('')
  const migrateOldPrefix = ref('')
  const migrateNewPrefix = ref('')

  const drawerOpen = ref(false)
  const drawerKind = ref<'rule' | 'account'>('rule')
  const drawerError = ref('')
  const drawerSaving = ref(false)
  const drawerDeleting = ref(false)
  const drawerBusy = computed(() => drawerSaving.value || drawerDeleting.value)
  const drawerSessionSeq = ref(0)
  const editingRule = ref<StrmRule | null>(null)
  const editingAccount = ref<CloudAccount | null>(null)

  watch(drawerOpen, open => {
    if (!open) {
      drawerSessionSeq.value += 1
      drawerError.value = ''
    }
  })

  const deleteConfirmOpen = ref(false)
  const pendingDelete = ref<PendingStrmDelete | null>(null)

  const pickerOpen = ref(false)
  const pickerMode = ref<'generate' | 'pick'>('generate')
  const pickerRuleId = ref<string | undefined>(undefined)
  const pickerAccountId = ref<string | undefined>(undefined)

  const fullConfirmOpen = ref(false)
  const pendingFullRule = ref<StrmRule | null>(null)

  const testingAccountId = ref('')
  const diagResult = ref<AccountDiagResult | null>(null)
  const showRawDiag = ref(false)
  const accountLatencies = ref<Record<string, number>>({})

  let pollTimer: ReturnType<typeof setInterval> | null = null
  const ruleToggleQueues = new Map<string, Promise<void>>()

  const accountMap = computed(() => {
    const m = new Map<string, CloudAccount>()
    for (const acc of accounts.value) m.set(acc.id, acc)
    return m
  })

  const filteredRules = computed(() => {
    if (accounts.value.length < 2 || selectedAccountFilter.value === 'all') return rules.value
    return rules.value.filter(r => r.account_id === selectedAccountFilter.value)
  })

  const pendingDeleteCount = computed(() => linkedDeleteQueue.value.filter(i => i.status === 'pending').length)
  const failedJobCount = computed(() => jobs.value.filter(j => j.status === 'failed' || j.status === 'partial_failed').length)

  function accountName(accountId: string) {
    return accountMap.value.get(accountId)?.name || '未知网盘'
  }

  function showNotice(type: 'info' | 'success' | 'error', text: string) {
    feedbackType.value = type
    feedbackText.value = text
  }

  function stopPolling() {
    if (pollTimer) {
      clearInterval(pollTimer)
      pollTimer = null
    }
  }

  function syncPolling() {
    if (jobStatus.value.active && !pollTimer) {
      pollTimer = setInterval(() => {
        void fetchOverview(true)
        if (activeTab.value === 'logs') {
          void fetchLogs(true)
        }
      }, 2000)
    } else if (!jobStatus.value.active) {
      stopPolling()
    }
  }

  async function fetchLogs(silent = false, query: StrmLogQueryParams = lastLogQuery.value) {
    lastLogQuery.value = { ...query }
    if (!silent) logsLoading.value = true
    try {
      const data = await api.get<StrmLogsResponse>('strm/logs', {
        params: {
          kind: query.kind,
          outcome: query.outcome,
          rule_id: query.ruleId || undefined,
          account_id: query.accountId || undefined,
          q: query.q || undefined,
          limit: query.limit,
          summary: query.summary ? '1' : '0',
        },
      })
      if (data && typeof data === 'object') {
        strmLogs.value = data.logs ?? []
        activities.value = data.activities ?? []
        activityTotal.value = data.activity_total ?? activities.value.length
        activityHasMore.value = Boolean(data.has_more ?? activities.value.length < activityTotal.value)
        if (data.activity_counts) activityCounts.value = data.activity_counts
        if (data.jobs) jobs.value = data.jobs
        runningJobId.value = data.running_job_id ?? ''
      }
    } catch (err: unknown) {
      if (!silent) showNotice('error', getStrmErrorMessage(err, '加载 STRM 日志失败'))
    } finally {
      if (!silent) logsLoading.value = false
    }
  }

  async function clearRuntimeLogs() {
    try {
      await api.post('strm/logs/clear', {})
      strmLogs.value = []
      showNotice('success', '已清空实时日志缓冲（历史记录已保留）')
    } catch (err: unknown) {
      showNotice('error', getStrmErrorMessage(err, '清空日志失败'))
    }
  }

  async function retryRuleById(ruleId: string) {
    const rule = rules.value.find(r => r.id === ruleId)
    if (!rule) {
      showNotice('error', '未找到对应 STRM 规则')
      return
    }
    await runGeneration('incremental', rule)
  }

  watch(activeTab, tab => {
    if (tab === 'logs') {
      void fetchLogs()
    }
  })

  async function fetchOverview(silent = false) {
    if (!silent) loading.value = true
    try {
      const data = await api.get<StrmOverviewResponse>('strm/overview')
      if (data && typeof data === 'object') {
        rules.value = data.rules ?? []
        ruleCounts.value = data.rule_counts ?? {}
        accounts.value = data.accounts ?? []
        jobs.value = data.jobs ?? []
        if (data.activity_counts) activityCounts.value = data.activity_counts
        linkedDeleteQueue.value = data.linked_delete ?? []
        totalStrmCount.value = data.total_strm ?? data.strm_total ?? 0
        cacheHits.value = data.cache?.hits ?? 0
        cacheMisses.value = data.cache?.misses ?? 0
        if (data.job) {
          jobStatus.value = data.job
          runningJobId.value = data.job.active ? (data.job.id || '') : ''
        }
        if (!migrateOutputDir.value && rules.value[0]?.output_dir) {
          migrateOutputDir.value = rules.value[0].output_dir
        }
        syncPolling()
      }
    } catch (err: unknown) {
      if (!silent) showNotice('error', getStrmErrorMessage(err, '加载 STRM 状态失败'))
    } finally {
      if (!silent) loading.value = false
    }
  }

  function openAddRule() {
    drawerSessionSeq.value += 1
    drawerKind.value = 'rule'
    drawerError.value = ''
    editingRule.value = null
    drawerOpen.value = true
  }

  function openEditRule(rule: StrmRule) {
    drawerSessionSeq.value += 1
    drawerKind.value = 'rule'
    drawerError.value = ''
    editingRule.value = rule
    drawerOpen.value = true
  }

  function openAddAccount() {
    drawerSessionSeq.value += 1
    drawerKind.value = 'account'
    drawerError.value = ''
    editingAccount.value = null
    drawerOpen.value = true
  }

  function openEditAccount(account: CloudAccount) {
    drawerSessionSeq.value += 1
    drawerKind.value = 'account'
    drawerError.value = ''
    editingAccount.value = account
    drawerOpen.value = true
  }

  function openTargetedDir(rule?: StrmRule) {
    pickerMode.value = 'generate'
    pickerRuleId.value = rule?.id || filteredRules.value[0]?.id
    pickerAccountId.value = undefined
    pickerOpen.value = true
  }

  function openBrowseForRule(accountId: string) {
    pickerMode.value = 'pick'
    pickerAccountId.value = accountId
    pickerRuleId.value = undefined
    pickerOpen.value = true
  }

  function handlePickedDir(payload: PickedCloudDir) {
    onApplyPickedDir?.(payload)
  }

  async function handleTargetedGenerate(payload: TargetedDirSelection) {
    let accepted = false
    try {
      const targets = payload.targets
      if (targets.length === 0) return
      const body: Record<string, unknown> = {
        rule_id: payload.ruleId,
        mode: 'dir',
        dry_run: payload.dryRun,
      }
      if (targets.length === 1) {
        body.sub_folder_id = targets[0].folderId
        body.sub_rel_path = targets[0].relPath
      } else {
        body.sub_dirs = targets.map(t => ({
          sub_folder_id: t.folderId,
          sub_rel_path: t.relPath,
        }))
      }
      const res = await api.post<StrmGenerateResponse>('strm/generate-dir', body)
      if (res) {
        accepted = true
        jobStatus.value = {
          active: Boolean(res.active),
          mode: res.mode || '定向生成',
          target: targets.map(t => t.relPath || t.name).join('、'),
          progress: res.progress ?? 0,
          created: res.created ?? 0,
          skipped: res.skipped ?? 0,
          failed: res.failed ?? 0,
        }
      }
      showNotice('success', `已提交定向目录生成（${targets.map(t => t.name).join('、')}）`)
      await fetchOverview(true)
    } catch (err: unknown) {
      showNotice('error', getStrmErrorMessage(err, '定向目录生成提交失败'))
    } finally {
      if (accepted || jobStatus.value.active) {
        syncPolling()
      }
    }
  }

  async function runGeneration(mode: 'full' | 'incremental' | 'dry_run', rule?: StrmRule) {
    try {
      const res = await api.post<StrmGenerateResponse>('strm/generate', {
        mode,
        rule_id: rule?.id || '',
        dry_run: mode === 'dry_run',
      })
      if (res) {
        jobStatus.value = {
          active: Boolean(res.active),
          mode: res.mode || mode,
          target: rule?.name || res.target || '全部规则',
          progress: res.progress ?? 0,
          created: res.created ?? 0,
          skipped: res.skipped ?? 0,
          failed: res.failed ?? 0,
        }
      }
      const modeLabel = mode === 'full' ? '全量生成' : mode === 'incremental' ? '增量同步' : '试运行预览'
      showNotice('success', `已提交${modeLabel}${rule ? `（${rule.name}）` : ''}`)
      syncPolling()
      await fetchOverview(true)
    } catch (err: unknown) {
      showNotice('error', getStrmErrorMessage(err, '提交 STRM 任务失败'))
    }
  }

  function requestFullScan(rule: StrmRule) {
    pendingFullRule.value = rule
    fullConfirmOpen.value = true
  }

  function confirmFullScan() {
    const target = pendingFullRule.value
    fullConfirmOpen.value = false
    pendingFullRule.value = null
    if (target) void runGeneration('full', target)
  }

  async function quickToggleRule(rule: StrmRule, field: 'enabled' | 'sync_subtitles' | 'linked_delete') {
    const prev = ruleToggleQueues.get(rule.id) ?? Promise.resolve()
    const task = prev.then(async () => {
      const updated: StrmRule = { ...rule, [field]: !rule[field] }
      try {
        await api.post('strm/rules', updated)
        rule[field] = updated[field]
        showNotice('success', `已更新「${rule.name}」配置`)
      } catch (err: unknown) {
        showNotice('error', getStrmErrorMessage(err, '更新规则失败'))
      }
    })
    const settled = task.finally(() => {
      if (ruleToggleQueues.get(rule.id) === settled) {
        ruleToggleQueues.delete(rule.id)
      }
    })
    ruleToggleQueues.set(rule.id, settled)
    await settled
  }

  async function saveRule(draft: RuleDraft) {
    if (drawerBusy.value) return
    drawerError.value = ''
    if (!draft.name.trim() || !draft.account_id || !draft.output_dir.trim()) {
      drawerError.value = '请填写规则名称、所属网盘与本地输出目录'
      return
    }
    const seq = drawerSessionSeq.value
    drawerSaving.value = true
    try {
      await api.post('strm/rules', draft)
      if (seq === drawerSessionSeq.value) {
        drawerOpen.value = false
      }
      showNotice('success', 'STRM 规则已保存')
      await fetchOverview()
    } catch (err: unknown) {
      const msg = getStrmErrorMessage(err, '保存规则失败')
      if (seq === drawerSessionSeq.value && drawerOpen.value) {
        drawerError.value = msg
      } else {
        showNotice('error', msg)
      }
    } finally {
      drawerSaving.value = false
    }
  }

  function requestDeleteRule(id: string) {
    if (drawerBusy.value) return
    const target = rules.value.find(r => r.id === id)
    pendingDelete.value = {
      kind: 'rule',
      id,
      name: target?.name || id,
      linkedRuleCount: 0,
    }
    deleteConfirmOpen.value = true
  }

  async function saveAccount(draft: AccountDraft) {
    if (drawerBusy.value) return
    drawerError.value = ''
    if (!draft.name.trim()) {
      drawerError.value = '请输入账号名称'
      return
    }
    const payload: Record<string, unknown> = {
      id: draft.id || '',
      name: draft.name.trim(),
      provider: draft.provider,
      root: draft.root || '0',
      drive: draft.drive || '',
      allow_proxy: draft.allow_proxy,
      disabled: draft.disabled,
    }
    if (draft.provider === 'quarktv') {
      const secrets: Record<string, string> = {}
      const accessToken = draft.accessToken.trim()
      const refreshToken = draft.secretValue.trim()
      const refreshEndpoint = draft.refreshEndpoint.trim()
      if (refreshEndpoint && !refreshEndpoint.startsWith('https://')) {
        drawerError.value = '夸克 TV 续期服务地址必须使用 https:// 开头'
        return
      }
      if (accessToken) secrets.access_token = accessToken
      if (refreshToken) secrets.refresh_token = refreshToken
      if (refreshEndpoint) secrets.refresh_endpoint = refreshEndpoint
      if (!draft.id && !accessToken && !(refreshToken && refreshEndpoint)) {
        drawerError.value = '新增夸克 TV 账号需填写 Access Token，或同时填写 Refresh Token 与 HTTPS 续期服务地址'
        return
      }
      if (refreshToken && !refreshEndpoint && !accessToken) {
        drawerError.value = '仅填写 Refresh Token 时须同时填写 HTTPS 续期服务地址，或直接填写 Access Token'
        return
      }
      if (Object.keys(secrets).length > 0) {
        payload.secrets = secrets
      }
    } else {
      const secretKey =
        draft.provider === '139'
          ? 'authorization'
          : draft.provider === 'ali'
            ? 'refresh_token'
            : 'cookie'
      if (draft.secretValue.trim()) {
        payload.secrets = { [secretKey]: draft.secretValue.trim() }
      }
    }
    const seq = drawerSessionSeq.value
    drawerSaving.value = true
    try {
      await api.post('strm/accounts', payload)
      if (seq === drawerSessionSeq.value) {
        drawerOpen.value = false
      }
      showNotice('success', '网盘账号已保存')
      await fetchOverview()
    } catch (err: unknown) {
      const msg = getStrmErrorMessage(err, '保存网盘账号失败')
      if (seq === drawerSessionSeq.value && drawerOpen.value) {
        drawerError.value = msg
      } else {
        showNotice('error', msg)
      }
    } finally {
      drawerSaving.value = false
    }
  }

  function requestDeleteAccount(id: string) {
    if (drawerBusy.value) return
    const target = accounts.value.find(a => a.id === id)
    const linkedRuleCount = rules.value.filter(r => r.account_id === id).length
    pendingDelete.value = {
      kind: 'account',
      id,
      name: target?.name || id,
      linkedRuleCount,
    }
    deleteConfirmOpen.value = true
  }

  async function confirmDeleteTarget() {
    if (drawerBusy.value) return
    const target = pendingDelete.value
    if (!target) return
    const seq = drawerSessionSeq.value
    drawerDeleting.value = true
    try {
      if (target.kind === 'rule') {
        await api.delete(`strm/rules/${encodeURIComponent(target.id)}`)
        deleteConfirmOpen.value = false
        pendingDelete.value = null
        if (seq === drawerSessionSeq.value) drawerOpen.value = false
        showNotice('success', `规则「${target.name}」已删除（已生成的本地与网盘文件不受影响）`)
      } else {
        await api.delete(`strm/accounts/${encodeURIComponent(target.id)}`)
        deleteConfirmOpen.value = false
        pendingDelete.value = null
        if (seq === drawerSessionSeq.value) drawerOpen.value = false
        showNotice('success', `网盘账号「${target.name}」已删除`)
      }
      await fetchOverview()
    } catch (err: unknown) {
      deleteConfirmOpen.value = false
      pendingDelete.value = null
      const fallback = target.kind === 'rule' ? '删除规则失败' : '删除网盘账号失败'
      const msg = getStrmErrorMessage(err, fallback)
      if (seq === drawerSessionSeq.value && drawerOpen.value) {
        drawerError.value = msg
      }
      showNotice('error', msg)
    } finally {
      drawerDeleting.value = false
    }
  }

  async function testAccount(account: CloudAccount) {
    testingAccountId.value = account.id
    showRawDiag.value = false
    const started = performance.now()
    try {
      const res = await api.post<{ reachable?: boolean; entries?: number }>('strm/diagnose', {
        account_id: account.id,
      })
      const latencyMs = Math.max(1, Math.round(performance.now() - started))
      accountLatencies.value[account.id] = latencyMs
      diagResult.value = {
        accountId: account.id,
        accountName: account.name,
        ok: Boolean(res?.reachable ?? true),
        latencyMs,
        entries: Number(res?.entries ?? 0),
        raw: JSON.stringify(res, null, 2),
      }
      showNotice('success', `「${account.name}」测活通过 · ${latencyMs} ms`)
    } catch (err: unknown) {
      const latencyMs = Math.max(1, Math.round(performance.now() - started))
      const msg = getStrmErrorMessage(err, '链路探测失败')
      diagResult.value = {
        accountId: account.id,
        accountName: account.name,
        ok: false,
        latencyMs,
        entries: 0,
        error: msg,
        raw: msg,
      }
      showNotice('error', `「${account.name}」测活失败：${msg}`)
    } finally {
      testingAccountId.value = ''
    }
  }

  async function cancelJob() {
    try {
      await api.post('strm/cancel', {})
      showNotice('info', '已发送取消信号')
      await fetchOverview(true)
    } catch (err: unknown) {
      showNotice('error', getStrmErrorMessage(err, '取消失败'))
    }
  }

  async function retryFailed() {
    try {
      await api.post('strm/retry-failed', {})
      showNotice('success', '已重新提交失败项')
      await fetchOverview(true)
    } catch (err: unknown) {
      showNotice('error', getStrmErrorMessage(err, '重试失败'))
    }
  }

  async function runRepair(dryRun: boolean) {
    try {
      const data = await api.post<StrmRepairResponse>('strm/repair', { dry_run: dryRun })
      maintenanceOutput.value = `${dryRun ? '[试运行] ' : ''}核对 ${data.checked ?? 0} · 缺失 ${data.missing ?? 0} · 漂移 ${data.drifted ?? 0} · 补齐 ${data.repaired ?? 0}`
      showNotice('success', dryRun ? '缺失检测预览完成' : '缺失 STRM 补齐完成')
      await fetchOverview(true)
    } catch (err: unknown) {
      showNotice('error', getStrmErrorMessage(err, '缺失修复失败'))
    }
  }

  async function runMigratePrefix(dryRun: boolean) {
    if (!migrateOutputDir.value.trim() || !migrateOldPrefix.value.trim() || !migrateNewPrefix.value.trim()) {
      showNotice('error', '请先填写本地 STRM 根目录、旧播放前缀与新播放前缀')
      return
    }
    try {
      const data = await api.post<StrmMigrateResponse>('strm/migrate-prefix', {
        output_dir: migrateOutputDir.value.trim(),
        old_prefix: migrateOldPrefix.value.trim(),
        new_prefix: migrateNewPrefix.value.trim(),
        dry_run: dryRun,
      })
      maintenanceOutput.value = `${dryRun ? '[试运行] ' : ''}扫描 ${data.scanned ?? 0} · 匹配 ${data.matched ?? 0} · 更新 ${data.updated ?? 0}`
      showNotice('success', dryRun ? '入口前缀迁移试运行完成' : '入口前缀迁移完成')
    } catch (err: unknown) {
      showNotice('error', getStrmErrorMessage(err, '入口前缀迁移失败'))
    }
  }

  async function undoLinkedDelete(id: string) {
    try {
      await api.post(`strm/linked-delete/${encodeURIComponent(id)}/undo`, {})
      showNotice('success', '已撤销联动删除')
      await fetchOverview(true)
    } catch (err: unknown) {
      showNotice('error', getStrmErrorMessage(err, '撤销失败'))
    }
  }

  return {
    activeTab,
    selectedAccountFilter,
    loading,
    feedbackText,
    feedbackType,
    rules,
    ruleCounts,
    accounts,
    jobs,
    strmLogs,
    activities,
    activityTotal,
    activityHasMore,
    activityCounts,
    activeLogView,
    lastLogQuery,
    logsLoading,
    runningJobId,
    linkedDeleteQueue,
    totalStrmCount,
    cacheHits,
    cacheMisses,
    jobStatus,
    maintenanceOutput,
    migrateOutputDir,
    migrateOldPrefix,
    migrateNewPrefix,
    drawerOpen,
    drawerKind,
    drawerError,
    drawerSaving,
    drawerDeleting,
    drawerBusy,
    editingRule,
    editingAccount,
    deleteConfirmOpen,
    pendingDelete,
    pickerOpen,
    pickerMode,
    pickerRuleId,
    pickerAccountId,
    fullConfirmOpen,
    pendingFullRule,
    testingAccountId,
    diagResult,
    showRawDiag,
    accountLatencies,
    filteredRules,
    pendingDeleteCount,
    failedJobCount,
    accountName,
    stopPolling,
    fetchOverview,
    fetchLogs,
    clearRuntimeLogs,
    retryRuleById,
    openAddRule,
    openEditRule,
    openAddAccount,
    openEditAccount,
    openTargetedDir,
    openBrowseForRule,
    handlePickedDir,
    handleTargetedGenerate,
    runGeneration,
    requestFullScan,
    confirmFullScan,
    quickToggleRule,
    saveRule,
    requestDeleteRule,
    saveAccount,
    requestDeleteAccount,
    confirmDeleteTarget,
    testAccount,
    cancelJob,
    retryFailed,
    runRepair,
    runMigratePrefix,
    undoLinkedDelete,
  }
}

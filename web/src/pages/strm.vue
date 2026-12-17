<script setup lang="ts">
import api from '@/api'
import SwissPulseLoader from '@/components/brand/SwissPulseLoader.vue'
import StrmDirPickerDialog, {
  type PickedCloudDir,
  type TargetedDirSelection,
} from '@/views/strm/StrmDirPickerDialog.vue'
import StrmDrawer, { type AccountDraft, type RuleDraft } from '@/views/strm/StrmDrawer.vue'
import StrmKpiStrip from '@/views/strm/StrmKpiStrip.vue'
import StrmLogsTab, { type StrmLogQueryParams } from '@/views/strm/StrmLogsTab.vue'
import StrmOpsTab from '@/views/strm/StrmOpsTab.vue'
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
} from '@/views/strm/strmTypes'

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

// Centered modal state for rule & account editing
const drawerRef = ref<InstanceType<typeof StrmDrawer> | null>(null)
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

// Destructive delete confirmation guard
const deleteConfirmOpen = ref(false)
const pendingDelete = ref<{
  kind: 'rule' | 'account'
  id: string
  name: string
  linkedRuleCount: number
} | null>(null)

// Visual directory picker state
const pickerOpen = ref(false)
const pickerMode = ref<'generate' | 'pick'>('generate')
const pickerRuleId = ref<string | undefined>(undefined)
const pickerAccountId = ref<string | undefined>(undefined)

// Full-scan guard modal
const fullConfirmOpen = ref(false)
const pendingFullRule = ref<StrmRule | null>(null)

// Account diagnostics state
const testingAccountId = ref('')
const diagResult = ref<AccountDiagResult | null>(null)
const showRawDiag = ref(false)
const accountLatencies = ref<Record<string, number>>({})

let pollTimer: ReturnType<typeof setInterval> | null = null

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

function getErrorMessage(err: unknown, fallback: string) {
  if (err && typeof err === 'object' && 'message' in err && typeof (err as { message?: unknown }).message === 'string') {
    return (err as { message: string }).message || fallback
  }
  return fallback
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
    if (!silent) showNotice('error', getErrorMessage(err, '加载 STRM 日志失败'))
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
    showNotice('error', getErrorMessage(err, '清空日志失败'))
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
    if (!silent) showNotice('error', getErrorMessage(err, '加载 STRM 状态失败'))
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
  drawerRef.value?.applyPickedDirectory(payload.folderId, payload.remotePath, payload.accountId)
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
    showNotice('error', getErrorMessage(err, '定向目录生成提交失败'))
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
    showNotice('error', getErrorMessage(err, '提交 STRM 任务失败'))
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

const ruleToggleQueues = new Map<string, Promise<void>>()

async function quickToggleRule(rule: StrmRule, field: 'enabled' | 'sync_subtitles' | 'linked_delete') {
  const prev = ruleToggleQueues.get(rule.id) ?? Promise.resolve()
  const task = prev.then(async () => {
    const updated: StrmRule = { ...rule, [field]: !rule[field] }
    try {
      await api.post('strm/rules', updated)
      rule[field] = updated[field]
      showNotice('success', `已更新「${rule.name}」配置`)
    } catch (err: unknown) {
      showNotice('error', getErrorMessage(err, '更新规则失败'))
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
    const msg = getErrorMessage(err, '保存规则失败')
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
    const msg = getErrorMessage(err, '保存网盘账号失败')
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
      if (seq === drawerSessionSeq.value) {
        drawerOpen.value = false
      }
      showNotice('success', `规则「${target.name}」已删除（已生成的本地与网盘文件不受影响）`)
    } else {
      await api.delete(`strm/accounts/${encodeURIComponent(target.id)}`)
      deleteConfirmOpen.value = false
      pendingDelete.value = null
      if (seq === drawerSessionSeq.value) {
        drawerOpen.value = false
      }
      showNotice('success', `网盘账号「${target.name}」已删除`)
    }
    await fetchOverview()
  } catch (err: unknown) {
    deleteConfirmOpen.value = false
    pendingDelete.value = null
    const fallback = target.kind === 'rule' ? '删除规则失败' : '删除网盘账号失败'
    const msg = getErrorMessage(err, fallback)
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
    const msg = getErrorMessage(err, '链路探测失败')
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
    showNotice('error', getErrorMessage(err, '取消失败'))
  }
}

async function retryFailed() {
  try {
    await api.post('strm/retry-failed', {})
    showNotice('success', '已重新提交失败项')
    await fetchOverview(true)
  } catch (err: unknown) {
    showNotice('error', getErrorMessage(err, '重试失败'))
  }
}

async function runRepair(dryRun: boolean) {
  try {
    const data = await api.post<StrmRepairResponse>('strm/repair', { dry_run: dryRun })
    maintenanceOutput.value = `${dryRun ? '[试运行] ' : ''}核对 ${data.checked ?? 0} · 缺失 ${data.missing ?? 0} · 漂移 ${data.drifted ?? 0} · 补齐 ${data.repaired ?? 0}`
    showNotice('success', dryRun ? '缺失检测预览完成' : '缺失 STRM 补齐完成')
    await fetchOverview(true)
  } catch (err: unknown) {
    showNotice('error', getErrorMessage(err, '缺失修复失败'))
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
    showNotice('error', getErrorMessage(err, '入口前缀迁移失败'))
  }
}

async function undoLinkedDelete(id: string) {
  try {
    await api.post(`strm/linked-delete/${encodeURIComponent(id)}/undo`, {})
    showNotice('success', '已撤销联动删除')
    await fetchOverview(true)
  } catch (err: unknown) {
    showNotice('error', getErrorMessage(err, '撤销失败'))
  }
}

onMounted(() => {
  void fetchOverview()
})

onBeforeUnmount(stopPolling)
</script>

<template>
  <div class="ym-strm-page">
    <VAlert
      v-if="feedbackText"
      :type="feedbackType"
      variant="tonal"
      density="compact"
      closable
      @click:close="feedbackText = ''"
    >
      {{ feedbackText }}
    </VAlert>

    <StrmKpiStrip
      :total-strm-count="totalStrmCount"
      :cache-hits="cacheHits"
      :cache-misses="cacheMisses"
      :ready-channels="accounts.filter(a => !a.disabled).length"
      :total-channels="accounts.length"
      :pending-deletes="pendingDeleteCount"
      @open-accounts="activeTab = 'accounts'"
      @open-ops="activeTab = 'ops'"
    />

    <VCard class="ym-strm-card">
      <!-- Clean Header: 3 Segmented Tabs + Unique Create Actions -->
      <div class="ym-strm-toolbar">
        <div class="ym-seg-tabs" role="tablist" aria-label="STRM 管理视图切换">
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'rules'"
            class="ym-seg-tab tabular-nums"
            :class="{ 'is-active': activeTab === 'rules' }"
            @click="activeTab = 'rules'"
          >
            规则与同步 ({{ rules.length }})
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'accounts'"
            class="ym-seg-tab tabular-nums"
            :class="{ 'is-active': activeTab === 'accounts' }"
            @click="activeTab = 'accounts'"
          >
            网盘与 302 ({{ accounts.length }})
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'logs'"
            class="ym-seg-tab tabular-nums"
            :class="{ 'is-active': activeTab === 'logs' }"
            @click="activeTab = 'logs'"
          >
            <span v-if="jobStatus.active" class="ym-dot-ok" />
            运行日志 ({{ activityCounts.generation || jobs.length }})
            <span v-if="failedJobCount > 0" class="ym-tab-badge tabular-nums">{{ failedJobCount }}</span>
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'ops'"
            class="ym-seg-tab"
            :class="{ 'is-active': activeTab === 'ops' }"
            @click="activeTab = 'ops'"
          >
            维护与回收站
            <span v-if="pendingDeleteCount > 0" class="ym-tab-badge tabular-nums">{{ pendingDeleteCount }}</span>
          </button>
        </div>

        <div class="d-flex align-center gap-2 flex-wrap">
          <VBtn size="small" color="default" variant="tonal" prepend-icon="mdi-cloud-plus-outline" @click="openAddAccount">
            添加网盘
          </VBtn>
          <VBtn size="small" color="primary" variant="flat" prepend-icon="mdi-plus" @click="openAddRule">
            新增规则
          </VBtn>
          <VBtn icon="mdi-refresh" size="small" color="default" variant="text" :loading="loading" aria-label="刷新" @click="fetchOverview()" />
        </div>
      </div>

      <!-- Dynamic Engine Progress Strip (Expands only while running or on failure) -->
      <div v-if="jobStatus.active || jobStatus.failed > 0" class="ym-engine-strip">
        <div class="d-flex align-center justify-space-between gap-3 flex-wrap mb-2">
          <div class="d-flex align-center gap-2">
            <SwissPulseLoader v-if="jobStatus.active" :size="18" inline />
            <span class="text-body-2 font-weight-bold">{{ jobStatus.mode }} · {{ jobStatus.target }}</span>
            <span class="ym-mono text-caption text-medium-emphasis tabular-nums">
              生成 {{ jobStatus.created }} · 跳过 {{ jobStatus.skipped }} · 失败 {{ jobStatus.failed }}
            </span>
          </div>
          <div class="d-flex gap-2">
            <VBtn size="small" variant="tonal" color="primary" @click="activeTab = 'logs'">查看日志</VBtn>
            <VBtn v-if="jobStatus.active" size="small" color="error" variant="tonal" @click="cancelJob">取消</VBtn>
            <VBtn v-if="jobStatus.failed > 0" size="small" color="warning" variant="tonal" @click="retryFailed">重试失败项</VBtn>
          </div>
        </div>
        <VProgressLinear :model-value="jobStatus.active ? (jobStatus.progress || 0) : 100" :indeterminate="jobStatus.active && !jobStatus.progress" color="primary" height="4" rounded />
      </div>

      <!-- TAB 1: Rules & Sync (Fixed-Layout Zero-Overflow Table) -->
      <div v-if="activeTab === 'rules'">
        <div class="ym-sub-bar">
          <div class="d-flex align-center gap-2 flex-wrap">
            <template v-if="accounts.length >= 2">
              <VBtn
                size="small"
                :variant="selectedAccountFilter === 'all' ? 'tonal' : 'text'"
                :color="selectedAccountFilter === 'all' ? 'primary' : 'default'"
                @click="selectedAccountFilter = 'all'"
              >
                全部网盘
              </VBtn>
              <VBtn
                v-for="acc in accounts"
                :key="acc.id"
                size="small"
                :variant="selectedAccountFilter === acc.id ? 'tonal' : 'text'"
                :color="selectedAccountFilter === acc.id ? 'primary' : 'default'"
                @click="selectedAccountFilter = acc.id"
              >
                {{ acc.name }}
              </VBtn>
            </template>
            <template v-else-if="accounts.length === 1">
              <span class="ym-single-cloud-chip">
                <span :class="accounts[0].disabled ? 'ym-dot-warn' : 'ym-dot-ok'" />
                <strong>{{ accounts[0].name }}</strong>
                <span class="ym-mono text-medium-emphasis">
                  {{ accounts[0].provider }} · {{ accounts[0].disabled ? '已停用' : accounts[0].allow_proxy ? '中转' : '302' }}
                </span>
              </span>
              <VBtn size="small" variant="text" color="primary" :loading="testingAccountId === accounts[0].id" @click="testAccount(accounts[0])">测活</VBtn>
              <VBtn size="small" variant="text" @click="openEditAccount(accounts[0])">编辑</VBtn>
            </template>
          </div>

          <div class="d-flex align-center gap-2">
            <VBtn
              v-if="rules.length > 0"
              size="small"
              color="primary"
              variant="tonal"
              prepend-icon="mdi-update"
              @click="runGeneration('incremental')"
            >
              全部增量
            </VBtn>
          </div>
        </div>

        <div v-if="filteredRules.length > 0" class="ym-table-scroll">
          <table class="ym-clean-table">
            <thead>
              <tr>
                <th class="col-rule">规则 / 网盘</th>
                <th class="col-path">云端目录 → 本地输出</th>
                <th class="col-policy">策略</th>
                <th class="col-enable">启用</th>
                <th class="col-actions">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="rule in filteredRules" :key="rule.id" :class="{ 'is-disabled': !rule.enabled }">
                <td>
                  <div class="ym-rule-name">{{ rule.name }}</div>
                  <div class="ym-rule-meta">
                    <span class="ym-cloud-pill">{{ accountName(rule.account_id) }}</span>
                    <span v-if="ruleCounts[rule.id]" class="ym-mono tabular-nums text-medium-emphasis">
                      {{ ruleCounts[rule.id].toLocaleString() }}
                    </span>
                  </div>
                </td>
                <td class="ym-mono">
                  <div class="ym-path-line" :title="`${rule.remote_path} (${rule.remote_dir})`">
                    {{ rule.remote_path }}
                  </div>
                  <div class="ym-path-line ym-path-line--dest" :title="rule.output_dir">
                    → {{ rule.output_dir }}
                  </div>
                </td>
                <td>
                  <div class="d-flex gap-1 flex-wrap">
                    <button
                      type="button"
                      class="ym-policy-chip"
                      :class="{ 'is-on': rule.sync_subtitles }"
                      @click="quickToggleRule(rule, 'sync_subtitles')"
                    >
                      字幕
                    </button>
                    <button
                      type="button"
                      class="ym-policy-chip"
                      :class="{ 'is-on': rule.linked_delete }"
                      @click="quickToggleRule(rule, 'linked_delete')"
                    >
                      联动删
                    </button>
                  </div>
                </td>
                <td>
                  <button
                    type="button"
                    role="switch"
                    :aria-checked="rule.enabled"
                    :aria-label="`切换规则 ${rule.name} 启用状态`"
                    class="ym-switch"
                    :class="{ 'is-on': rule.enabled }"
                    @click="quickToggleRule(rule, 'enabled')"
                  />
                </td>
                <td class="col-actions">
                  <div class="d-inline-flex gap-2 align-center">
                    <VBtn size="small" color="primary" variant="flat" @click="openTargetedDir(rule)">定向目录</VBtn>
                    <VBtn size="small" color="success" variant="tonal" @click="runGeneration('incremental', rule)">增量</VBtn>
                    <VBtn size="small" color="default" variant="outlined" @click="requestFullScan(rule)">全量</VBtn>
                    <VBtn icon="mdi-pencil-outline" size="small" color="default" variant="text" aria-label="编辑规则" @click="openEditRule(rule)" />
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-else-if="accounts.length === 0" class="ym-empty-state">
          <div class="mb-3">尚未接入网盘账号。请先添加 115 / 移动云盘 / 夸克 / 阿里云盘账号，再创建目录映射规则。</div>
          <div class="d-inline-flex gap-2 flex-wrap justify-center">
            <VBtn size="small" color="primary" variant="flat" prepend-icon="mdi-cloud-plus-outline" @click="openAddAccount">
              先添加网盘
            </VBtn>
            <VBtn size="small" variant="tonal" @click="activeTab = 'ops'">从 YoLink / MP3 导入</VBtn>
          </div>
        </div>
        <div v-else class="ym-empty-state">
          暂无 STRM 目录规则，点击右上角「新增规则」添加网盘目录映射。
        </div>
      </div>

      <!-- TAB 2: Cloud Accounts & Visual 302 Diagnostics -->
      <div v-else-if="activeTab === 'accounts'" class="pa-4">
        <div v-if="accounts.length > 0" class="ym-account-grid">
          <div v-for="acc in accounts" :key="acc.id" class="ym-account-card">
            <div class="d-flex align-center justify-space-between gap-2">
              <div class="min-width-0">
                <div class="text-body-2 font-weight-bold text-truncate">{{ acc.name }}</div>
                <div class="ym-mono text-caption text-medium-emphasis">
                  {{ acc.provider }} · {{ acc.allow_proxy ? '服务器中转' : '302 直连' }} · 根 {{ acc.root || '0' }}
                </div>
              </div>
              <VChip size="x-small" :color="acc.disabled ? 'warning' : 'success'" variant="tonal" class="tabular-nums">
                {{ acc.disabled ? '已停用' : accountLatencies[acc.id] ? `${accountLatencies[acc.id]} ms` : '就绪' }}
              </VChip>
            </div>
            <div class="d-flex gap-2 flex-wrap mt-3">
              <VBtn
                size="small"
                color="primary"
                variant="tonal"
                :loading="testingAccountId === acc.id"
                @click="testAccount(acc)"
              >
                测试 302
              </VBtn>
              <VBtn size="small" color="default" variant="outlined" @click="openEditAccount(acc)">编辑</VBtn>
            </div>
          </div>
        </div>
        <div v-else class="ym-empty-state">
          暂未配置网盘账号，点击右上角「添加网盘」接入 115 / 移动云盘 / 夸克 / 阿里云盘。
        </div>

        <div v-if="diagResult" class="ym-diag-panel mt-4">
          <div class="d-flex align-center justify-space-between gap-2 mb-3">
            <span class="text-body-2 font-weight-bold">诊断结果 · {{ diagResult.accountName }}</span>
            <VBtn size="x-small" variant="text" @click="showRawDiag = !showRawDiag">
              {{ showRawDiag ? '收起报文' : '原始报文' }}
            </VBtn>
          </div>
          <div class="ym-diag-steps">
            <div class="ym-diag-step">
              <span>1. 凭据与通道连通</span>
              <VChip size="x-small" :color="diagResult.ok ? 'success' : 'error'" variant="tonal">
                {{ diagResult.ok ? '通过' : '失败' }}
              </VChip>
            </div>
            <div class="ym-diag-step">
              <span>2. 根目录列举</span>
              <VChip size="x-small" :color="diagResult.ok ? 'primary' : 'error'" variant="tonal" class="tabular-nums">
                {{ diagResult.ok ? `${diagResult.entries} 项` : '中断' }}
              </VChip>
            </div>
            <div class="ym-diag-step">
              <span>3. 响应耗时</span>
              <VChip size="x-small" color="primary" variant="tonal" class="tabular-nums">
                {{ diagResult.latencyMs }} ms
              </VChip>
            </div>
          </div>
          <VAlert v-if="diagResult.error" type="error" variant="tonal" density="compact" class="mt-3">
            {{ diagResult.error }}
          </VAlert>
          <pre v-if="showRawDiag" class="ym-diag-raw ym-mono mt-3">{{ diagResult.raw }}</pre>
        </div>
      </div>

      <!-- TAB 3: Real-time Generation Logs & Persistent YoLink-style Activity / Job History -->
      <div v-else-if="activeTab === 'logs'" class="pa-4">
        <StrmLogsTab
          :logs="strmLogs"
          :activities="activities"
          :activity-total="activityTotal"
          :has-more="activityHasMore"
          :activity-counts="activityCounts"
          :jobs="jobs"
          :rules="rules"
          :accounts="accounts"
          :initial-view="activeLogView"
          :initial-query="lastLogQuery"
          :running-job-id="runningJobId"
          :loading="logsLoading"
          @view-change="v => (activeLogView = v)"
          @query="q => fetchLogs(false, q)"
          @clear-logs="clearRuntimeLogs"
          @retry-rule="retryRuleById"
        />
      </div>

      <!-- TAB 4: Consolidated Maintenance / Linked Delete / Migration -->
      <div v-else class="pa-4">
        <StrmOpsTab
          v-model:migrate-output-dir="migrateOutputDir"
          v-model:migrate-old-prefix="migrateOldPrefix"
          v-model:migrate-new-prefix="migrateNewPrefix"
          :linked-delete-queue="linkedDeleteQueue"
          :maintenance-output="maintenanceOutput"
          @run-repair="runRepair"
          @run-migrate-prefix="runMigratePrefix"
          @undo-linked-delete="undoLinkedDelete"
          @migrated="fetchOverview()"
        />
      </div>
    </VCard>

    <!-- Centered Modal for Rule & Account Edit -->
    <StrmDrawer
      ref="drawerRef"
      v-model="drawerOpen"
      :kind="drawerKind"
      :accounts="accounts"
      :initial-rule="editingRule"
      :initial-account="editingAccount"
      :error-text="drawerError"
      :saving="drawerSaving"
      :busy="drawerBusy"
      @save-rule="saveRule"
      @delete-rule="requestDeleteRule"
      @save-account="saveAccount"
      @delete-account="requestDeleteAccount"
      @browse-remote="openBrowseForRule"
    />

    <!-- Visual Targeted Dir Generator & Cloud Folder Picker -->
    <StrmDirPickerDialog
      v-model="pickerOpen"
      :mode="pickerMode"
      :rules="rules"
      :accounts="accounts"
      :initial-rule-id="pickerRuleId"
      :initial-account-id="pickerAccountId"
      @submit-generate="handleTargetedGenerate"
      @picked-dir="handlePickedDir"
    />

    <!-- Destructive Delete Confirmation Guard -->
    <VDialog v-model="deleteConfirmOpen" max-width="420">
      <VCard>
        <VCardTitle class="text-subtitle-1 font-weight-bold">
          {{ pendingDelete?.kind === 'account' ? '确认删除网盘账号？' : '确认删除 STRM 规则？' }}
        </VCardTitle>
        <VCardText class="text-body-2 text-medium-emphasis">
          <template v-if="pendingDelete?.kind === 'account'">
            即将删除网盘账号「{{ pendingDelete.name }}」。
            <span v-if="pendingDelete.linkedRuleCount > 0" class="text-warning font-weight-medium">
              当前有 {{ pendingDelete.linkedRuleCount }} 条 STRM 规则关联此账号，删除后相关 302 播放与同步将失效。
            </span>
            <span v-else>不会删除网盘中的实际文件。</span>
          </template>
          <template v-else>
            即将删除规则「{{ pendingDelete?.name }}」，已生成的本地 STRM 与网盘文件不受影响。
          </template>
        </VCardText>
        <VCardActions>
          <VSpacer />
          <VBtn size="small" variant="text" :disabled="drawerDeleting" @click="deleteConfirmOpen = false">取消</VBtn>
          <VBtn size="small" color="error" variant="flat" :loading="drawerDeleting" :disabled="drawerBusy" @click="confirmDeleteTarget">确认删除</VBtn>
        </VCardActions>
      </VCard>
    </VDialog>

    <!-- Full-Scan Confirmation Guard -->
    <VDialog v-model="fullConfirmOpen" max-width="420">
      <VCard>
        <VCardTitle class="text-subtitle-1 font-weight-bold">确认全量扫描？</VCardTitle>
        <VCardText class="text-body-2 text-medium-emphasis">
          将对「{{ pendingFullRule?.name }}」执行全盘递归扫描。若只需入库刚转存的新片，建议改用「定向目录」更快且防风控。
        </VCardText>
        <VCardActions>
          <VBtn
            size="small"
            variant="tonal"
            color="primary"
            @click="fullConfirmOpen = false; openTargetedDir(pendingFullRule || undefined)"
          >
            改用定向目录
          </VBtn>
          <VSpacer />
          <VBtn size="small" variant="text" @click="fullConfirmOpen = false">取消</VBtn>
          <VBtn size="small" color="warning" variant="flat" @click="confirmFullScan">确认全量</VBtn>
        </VCardActions>
      </VCard>
    </VDialog>
  </div>
</template>

<style lang="scss" scoped>
.ym-strm-page {
  display: flex;
  flex-direction: column;
  gap: 1.25rem;
  inline-size: 100%;
  max-inline-size: none;
  margin-inline: auto;
  min-inline-size: 0;
}

.ym-strm-card {
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card, 14px);
  background: var(--ym-surface);
  overflow: hidden;
  min-inline-size: 0;
}

.ym-strm-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  padding: 14px 18px;
  border-block-end: 1px solid var(--ym-border);
}

.ym-seg-tabs {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-surface-2);
}

.ym-seg-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 7px 14px;
  border: none;
  border-radius: 7px;
  background: transparent;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-base, 14px);
  font-weight: 600;
  cursor: pointer;
  transition: all 140ms ease;

  &:hover {
    color: var(--ym-ink);
  }

  &.is-active {
    background: var(--ym-surface);
    color: var(--ym-ink);
    box-shadow: var(--ym-shadow-sm);
  }
}

.ym-tab-badge {
  padding: 1px 7px;
  border-radius: 999px;
  background: color-mix(in srgb, var(--ym-warning) 16%, transparent);
  color: var(--ym-warning);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 700;
}

.ym-engine-strip {
  padding: 12px 18px;
  border-block-end: 1px solid var(--ym-border);
  background: var(--ym-primary-soft);
}

.ym-sub-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding: 10px 18px;
  border-block-end: 1px solid var(--ym-border);
  background: var(--ym-surface-2);
}

.ym-single-cloud-chip {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: var(--ym-text-sm, 13px);
}

.ym-dot-ok {
  inline-size: 7px;
  block-size: 7px;
  border-radius: 999px;
  background: var(--ym-success);
}

.ym-dot-warn {
  inline-size: 7px;
  block-size: 7px;
  border-radius: 999px;
  background: var(--ym-warning);
}

.ym-table-scroll {
  inline-size: 100%;
  overflow-x: auto;
}

.ym-clean-table {
  inline-size: 100%;
  min-inline-size: 720px;
  border-collapse: collapse;
  table-layout: fixed;

  th {
    padding: 0.75rem 1rem;
    border-block-end: 1px solid var(--ym-border);
    background: var(--ym-bg-subtle);
    color: var(--ym-ink-muted);
    font-size: var(--ym-text-sm, 0.8125rem);
    font-weight: 600;
    text-align: start;
  }

  td {
    padding: 0.9375rem 1rem;
    border-block-end: 1px solid var(--ym-border);
    vertical-align: middle;
  }

  tbody tr:last-child td {
    border-block-end: none;
  }

  tbody tr:hover {
    background: var(--ym-surface-hover);
  }

  tbody tr.is-disabled td,
  tbody tr.is-disabled .ym-rule-name {
    color: var(--ym-ink-muted);
  }

  .col-rule { inline-size: 20%; }
  .col-path { inline-size: 32%; }
  .col-policy { inline-size: 14%; }
  .col-enable { inline-size: 8%; }
  .col-actions { inline-size: 26%; text-align: end; }
}

.ym-rule-name {
  overflow: hidden;
  color: var(--ym-ink);
  font-size: var(--ym-text-md, 15px);
  font-weight: 700;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-rule-meta {
  display: flex;
  align-items: center;
  gap: 7px;
  margin-block-start: 5px;
  font-size: var(--ym-text-xs, 12px);
}

.ym-cloud-pill {
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--ym-primary-soft);
  color: var(--ym-primary);
  font-weight: 600;
}

.ym-path-line {
  overflow: hidden;
  color: var(--ym-ink-secondary);
  font-size: var(--ym-text-sm, 13px);
  text-overflow: ellipsis;
  white-space: nowrap;

  &--dest {
    margin-block-start: 3px;
    color: var(--ym-ink-muted);
  }
}

.ym-policy-chip {
  padding: 3px 10px;
  border: 1px solid var(--ym-border);
  border-radius: 999px;
  background: var(--ym-surface-2);
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 600;
  cursor: pointer;
  transition: all 130ms ease;

  &.is-on {
    border-color: color-mix(in srgb, var(--ym-success) 35%, transparent);
    background: color-mix(in srgb, var(--ym-success) 14%, transparent);
    color: var(--ym-success);
  }
}

.ym-switch {
  position: relative;
  display: inline-flex;
  align-items: center;
  inline-size: 2.375rem;
  block-size: 1.3125rem;
  padding: 0;
  border: 1px solid var(--ym-border-strong);
  border-radius: 999px;
  background: var(--ym-surface-2);
  cursor: pointer;
  transition: background 160ms ease, border-color 160ms ease;

  &::after {
    content: '';
    inline-size: 0.9375rem;
    block-size: 0.9375rem;
    border-radius: 999px;
    background: var(--ym-ink-muted);
    transform: translateX(0.125rem);
    transition: transform 160ms cubic-bezier(0.22, 1, 0.36, 1), background 160ms ease;
  }

  &.is-on {
    border-color: var(--ym-primary);
    background: var(--ym-primary);

    &::after {
      background: var(--ym-primary-ink);
      transform: translateX(1.1875rem);
    }
  }
}

.ym-account-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.ym-account-card {
  padding: 14px 16px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-surface-2);
  min-inline-size: 0;
}

.ym-diag-panel {
  padding: 14px 16px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-surface-2);
}

.ym-diag-steps {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.ym-diag-step {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 13px;
  border: 1px solid var(--ym-border);
  border-radius: 9px;
  background: var(--ym-surface);
  font-size: var(--ym-text-sm, 13px);
}

.ym-diag-raw {
  margin: 0;
  padding: 12px 14px;
  overflow-x: auto;
  border: 1px solid var(--ym-border);
  border-radius: 9px;
  background: var(--ym-bg-subtle);
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  white-space: pre-wrap;
  word-break: break-word;
}

.ym-empty-state {
  padding: 36px 18px;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-base, 14px);
  text-align: center;
}

@media (max-width: 840px) {
  .ym-account-grid,
  .ym-diag-steps {
    grid-template-columns: 1fr;
  }
}
</style>

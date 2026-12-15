<script setup lang="ts">
import api from '@/api'
import SwissPulseLoader from '@/components/brand/SwissPulseLoader.vue'
import StrmDialogs, {
  type AccountFormPayload,
  type DirFormPayload,
  type RuleFormPayload,
} from '@/views/strm/StrmDialogs.vue'
import StrmKpiStrip from '@/views/strm/StrmKpiStrip.vue'
import StrmSecondaryTabs from '@/views/strm/StrmSecondaryTabs.vue'

interface StrmRule {
  id: string
  account_id: string
  name: string
  remote_dir: string
  remote_path: string
  output_dir: string
  sync_subtitles: boolean
  sync_nfo: boolean
  linked_delete: boolean
  enabled: boolean
}

interface CloudAccount {
  id: string
  provider: string
  name: string
  root: string
  drive: string
  allow_proxy: boolean
  disabled: boolean
}

interface StrmJobStatus {
  active: boolean
  mode: string
  target: string
  progress: number
  created: number
  skipped: number
  failed: number
}

interface LinkedDeleteItem {
  id: string
  name: string
  dest_path: string
  status: string
  error_msg?: string
}

const activeTab = ref('workbench')
const loading = ref(false)
const feedbackText = ref('')
const feedbackType = ref<'info' | 'success' | 'error'>('info')

const dirDialogOpen = ref(false)
const dirForm = reactive({ rule_id: '', sub_folder_id: '', sub_rel_path: '' })

const accountDialogOpen = ref(false)
const accountForm = reactive({
  name: '',
  provider: '115',
  root: '0',
  drive: '',
  allow_proxy: false,
  secretValue: '',
})

const ruleDialogOpen = ref(false)
const ruleForm = reactive({
  name: '',
  account_id: '',
  remote_dir: '0',
  remote_path: '/',
  output_dir: '/strm',
  sync_subtitles: true,
  linked_delete: false,
  enabled: true,
})

const diagAccount = ref('')
const diagOutput = ref('点击「执行链路诊断」验证网盘凭据可达性与容量状态。')
const migrateOutputDir = ref('/strm')
const migrateOldPrefix = ref('')
const migrateNewPrefix = ref('')
const maintenanceOutput = ref('')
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
const rules = ref<StrmRule[]>([])
const accounts = ref<CloudAccount[]>([])
const linkedDeleteQueue = ref<LinkedDeleteItem[]>([])

interface StrmOverviewResponse {
  rules?: StrmRule[]
  accounts?: CloudAccount[]
  linked_delete?: LinkedDeleteItem[]
  total_strm?: number
  strm_total?: number
  cache?: { hits?: number; misses?: number }
  job?: JobStatus
}

interface StrmGenerateResponse {
  active?: boolean
  mode?: string
  target?: string
  progress?: number
  created?: number
  skipped?: number
  failed?: number
}

interface StrmRepairResponse {
  checked?: number
  missing?: number
  drifted?: number
  repaired?: number
}

interface StrmMigrateResponse {
  scanned?: number
  matched?: number
  updated?: number
}

function getErrorMessage(err: unknown, fallback: string) {
  if (err && typeof err === 'object' && 'message' in err && typeof err.message === 'string' && err.message) {
    return err.message
  }
  return fallback
}

function showNotice(type: 'info' | 'success' | 'error', text: string) {
  feedbackType.value = type
  feedbackText.value = text
}

async function fetchOverview() {
  loading.value = true
  try {
    const data = await api.get<StrmOverviewResponse>('strm/overview')
    if (data && typeof data === 'object') {
      rules.value = data.rules ?? []
      accounts.value = data.accounts ?? []
      linkedDeleteQueue.value = data.linked_delete ?? []
      totalStrmCount.value = data.total_strm ?? data.strm_total ?? 0
      cacheHits.value = data.cache?.hits ?? 0
      cacheMisses.value = data.cache?.misses ?? 0
      if (data.job) jobStatus.value = data.job
      if (!diagAccount.value && accounts.value.length > 0) diagAccount.value = accounts.value[0].id
      if (!ruleForm.account_id && accounts.value.length > 0) ruleForm.account_id = accounts.value[0].id
      if (rules.value.length > 0 && migrateOutputDir.value === '/strm') {
        migrateOutputDir.value = rules.value[0].output_dir
      }
    }
  } catch (err: unknown) {
    showNotice('error', getErrorMessage(err, '读取 STRM 概览失败'))
  } finally {
    loading.value = false
  }
}

async function runGeneration(mode: 'full' | 'incremental' | 'dry_run', ruleId?: string) {
  try {
    const payload =
      mode === 'dry_run'
        ? { mode: 'full', dry_run: true, rule_id: ruleId || '' }
        : { mode, dry_run: false, rule_id: ruleId || '' }
    const data = await api.post<StrmGenerateResponse>('strm/generate', payload)
    if (data && typeof data === 'object') {
      jobStatus.value = {
        active: Boolean(data.active),
        mode: data.mode || mode,
        target: data.target || ruleId || '全部已启用规则',
        progress: data.progress ?? 0,
        created: data.created ?? 0,
        skipped: data.skipped ?? 0,
        failed: data.failed ?? 0,
      }
    }
    showNotice('success', mode === 'dry_run' ? '试生成预览已完成' : `已提交 ${mode} 生成任务`)
  } catch (err: unknown) {
    showNotice('error', getErrorMessage(err, '提交 STRM 生成任务失败'))
  }
}

function openDirDialog(rule?: StrmRule) {
  dirForm.rule_id = rule?.id || rules.value[0]?.id || ''
  dirForm.sub_folder_id = rule?.remote_dir || ''
  dirForm.sub_rel_path = ''
  dirDialogOpen.value = true
}

async function submitDirGeneration(payload: DirFormPayload) {
  Object.assign(dirForm, payload)
  dirDialogOpen.value = false
  try {
    await api.post('strm/generate-dir', {
      rule_id: payload.rule_id,
      mode: 'dir',
      sub_folder_id: payload.sub_folder_id,
      sub_rel_path: payload.sub_rel_path,
    })
    showNotice('success', '已提交指定目录 STRM 生成任务')
  } catch (err: unknown) {
    showNotice('error', getErrorMessage(err, '指定目录生成失败'))
  } finally {
    await fetchOverview()
  }
}

async function submitNewAccount(payload: AccountFormPayload) {
  Object.assign(accountForm, payload)
  try {
    const secrets: Record<string, string> = {}
    if (payload.secretValue.trim()) {
      const key =
        payload.provider === '139' || payload.provider === '139old'
          ? 'authorization'
          : payload.provider === 'ali' || payload.provider === 'quarktv'
            ? 'refresh_token'
            : 'cookie'
      secrets[key] = payload.secretValue.trim()
    }
    await api.post('strm/accounts', {
      name: payload.name.trim(),
      provider: payload.provider,
      root: payload.root.trim() || '0',
      drive: payload.drive.trim(),
      allow_proxy: payload.allow_proxy,
      secrets,
    })
    accountDialogOpen.value = false
    accountForm.name = ''
    accountForm.secretValue = ''
    showNotice('success', '网盘账号已保存')
    await fetchOverview()
  } catch (err: unknown) {
    showNotice('error', getErrorMessage(err, '保存网盘账号失败'))
  }
}

async function submitNewRule(payload: RuleFormPayload) {
  Object.assign(ruleForm, payload)
  try {
    await api.post('strm/rules', { ...payload })
    ruleDialogOpen.value = false
    ruleForm.name = ''
    showNotice('success', 'STRM 目录规则已保存')
    await fetchOverview()
  } catch (err: unknown) {
    showNotice('error', getErrorMessage(err, '保存 STRM 规则失败'))
  }
}

async function cancelJob() {
  try {
    await api.post('strm/cancel')
    showNotice('info', '已发送取消指令')
  } finally {
    await fetchOverview()
  }
}

async function retryFailed() {
  try {
    await api.post('strm/retry-failed')
    showNotice('success', '已重新提交失败任务补全')
  } catch (err: unknown) {
    showNotice('error', getErrorMessage(err, '重试失败项出错'))
  } finally {
    await fetchOverview()
  }
}

async function runRepair(dryRun: boolean) {
  try {
    const rep = await api.post<StrmRepairResponse>('strm/repair', { dry_run: dryRun })
    maintenanceOutput.value = `核对 ${rep?.checked ?? 0} 条 · 缺失 ${rep?.missing ?? 0} · 漂移 ${rep?.drifted ?? 0} · 已修复 ${rep?.repaired ?? 0}`
    showNotice('success', dryRun ? '缺失检测预览完成' : '缺失 STRM 补齐完成')
  } catch (err: unknown) {
    showNotice('error', getErrorMessage(err, '缺失修复失败'))
  } finally {
    await fetchOverview()
  }
}

async function runMigratePrefix(dryRun: boolean) {
  try {
    const rep = await api.post<StrmMigrateResponse>('strm/migrate-prefix', {
      output_dir: migrateOutputDir.value,
      old_prefix: migrateOldPrefix.value,
      new_prefix: migrateNewPrefix.value,
      dry_run: dryRun,
    })
    maintenanceOutput.value = `扫描 ${rep?.scanned ?? 0} 个 STRM · 命中 ${rep?.matched ?? 0} · 已更新 ${rep?.updated ?? 0}`
    showNotice('success', dryRun ? '前缀迁移预览完成' : 'STRM 播放入口已更新')
  } catch (err: unknown) {
    showNotice('error', getErrorMessage(err, '前缀迁移失败'))
  }
}

async function undoLinkedDelete(id: string) {
  try {
    await api.post(`strm/linked-delete/${id}/undo`)
    showNotice('success', '已撤销该联动删除任务')
  } catch (err: unknown) {
    showNotice('error', getErrorMessage(err, '撤销失败'))
  } finally {
    await fetchOverview()
  }
}

async function runDiagnostics() {
  if (!diagAccount.value) {
    diagOutput.value = '请先添加并选择一个网盘账号。'
    return
  }
  diagOutput.value = '正在测试网盘凭据可达性与容量...'
  try {
    const data = await api.post<unknown>('strm/diagnose', { account_id: diagAccount.value })
    diagOutput.value = JSON.stringify(data, null, 2)
  } catch (err: unknown) {
    diagOutput.value = `诊断失败：${getErrorMessage(err, '请检查网盘凭据或网络')}`
  }
}

onMounted(() => {
  void fetchOverview()
})
</script>

<template>
  <div class="yomuse-strm-page">
    <VAlert
      v-if="feedbackText"
      :type="feedbackType"
      variant="tonal"
      density="compact"
      closable
      class="mb-4"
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
      :pending-deletes="linkedDeleteQueue.filter(item => item.status === 'pending').length"
    />

    <VCard class="ym-strm-shell">
      <div class="ym-strm-header">
        <div>
          <div class="ym-strm-title">STRM 与 302 播放工作台</div>
          <div class="ym-strm-subtitle">YoLink 共享内核 · 全量 / 增量生成 · 多网盘直连 · Emby 延迟回收站联动删除</div>
        </div>
        <div class="d-flex flex-wrap gap-2">
          <VBtn size="small" color="primary" variant="flat" prepend-icon="mdi-cloud-plus-outline" @click="accountDialogOpen = true">
            添加网盘账号
          </VBtn>
          <VBtn size="small" variant="tonal" prepend-icon="mdi-folder-plus-outline" @click="ruleDialogOpen = true">
            新增 STRM 规则
          </VBtn>
          <VBtn size="small" variant="outlined" :loading="loading" prepend-icon="mdi-refresh" @click="fetchOverview">
            刷新
          </VBtn>
        </div>
      </div>

      <VTabs v-model="activeTab" color="primary" class="px-4 ym-strm-tabs">
        <VTab value="workbench" prepend-icon="mdi-play-box-multiple-outline">STRM 工作台</VTab>
        <VTab value="accounts" prepend-icon="mdi-cloud-outline">网盘账号</VTab>
        <VTab value="maintenance" prepend-icon="mdi-wrench-outline">缺失修复与迁移</VTab>
        <VTab value="linked-delete" prepend-icon="mdi-delete-restore">Emby 联动删除</VTab>
        <VTab value="diagnostics" prepend-icon="mdi-stethoscope">302 诊断</VTab>
      </VTabs>

      <div class="ym-strm-body">
        <VWindow v-model="activeTab">
          <VWindowItem value="workbench">
            <div class="ym-panel-box mb-4">
              <div class="d-flex align-center justify-space-between flex-wrap gap-3 mb-3">
                <div class="d-flex align-center gap-3">
                  <SwissPulseLoader v-if="jobStatus.active" :size="20" inline />
                  <div>
                    <div class="font-weight-bold text-body-2">任务执行引擎 · {{ jobStatus.mode }}</div>
                    <div class="ym-mono text-caption text-medium-emphasis tabular-nums">
                      目标：{{ jobStatus.target }} · 生成 {{ jobStatus.created }} · 跳过 {{ jobStatus.skipped }} · 失败 {{ jobStatus.failed }}
                    </div>
                  </div>
                </div>
                <div class="d-flex flex-wrap gap-2">
                  <VBtn color="primary" size="small" variant="flat" prepend-icon="mdi-sync" @click="runGeneration('full')">
                    全量生成 STRM
                  </VBtn>
                  <VBtn variant="tonal" color="primary" size="small" prepend-icon="mdi-folder-search-outline" @click="openDirDialog()">
                    指定目录生成
                  </VBtn>
                  <VBtn variant="tonal" size="small" prepend-icon="mdi-update" @click="runGeneration('incremental')">
                    增量同步
                  </VBtn>
                  <VBtn variant="outlined" size="small" prepend-icon="mdi-eye-outline" @click="runGeneration('dry_run')">
                    试生成预览
                  </VBtn>
                  <VBtn v-if="jobStatus.active" color="error" variant="tonal" size="small" @click="cancelJob">
                    取消
                  </VBtn>
                  <VBtn v-if="jobStatus.failed > 0" color="warning" variant="tonal" size="small" @click="retryFailed">
                    重试失败项
                  </VBtn>
                </div>
              </div>
              <VProgressLinear :model-value="jobStatus.progress" color="primary" height="5" rounded />
            </div>

            <div v-if="rules.length > 0" class="ym-table-wrap">
              <VTable density="comfortable">
                <thead>
                  <tr>
                    <th>规则名称</th>
                    <th>网盘源目录 → 本地输出</th>
                    <th>字幕 / 联动删除</th>
                    <th>快捷操作</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="rule in rules" :key="rule.id">
                    <td>
                      <div class="font-weight-semibold">{{ rule.name }}</div>
                      <div class="ym-mono text-caption text-medium-emphasis">{{ rule.account_id }}</div>
                    </td>
                    <td class="ym-mono text-caption">
                      <div>{{ rule.remote_path }} ({{ rule.remote_dir }})</div>
                      <div class="text-medium-emphasis">→ {{ rule.output_dir }}</div>
                    </td>
                    <td>
                      <VChip size="x-small" class="me-1">{{ rule.sync_subtitles ? '同步字幕' : '仅 STRM' }}</VChip>
                      <VChip size="x-small" :color="rule.linked_delete ? 'success' : undefined">
                        {{ rule.linked_delete ? '联动删开' : '联动删关' }}
                      </VChip>
                    </td>
                    <td>
                      <div class="d-flex gap-1">
                        <VBtn size="x-small" color="primary" variant="tonal" @click="runGeneration('full', rule.id)">全量</VBtn>
                        <VBtn size="x-small" color="info" variant="tonal" @click="runGeneration('incremental', rule.id)">增量</VBtn>
                        <VBtn size="x-small" variant="outlined" @click="openDirDialog(rule)">选目录</VBtn>
                      </div>
                    </td>
                  </tr>
                </tbody>
              </VTable>
            </div>
            <div v-else class="ym-empty-panel">
              暂无 STRM 目录规则，请点击右上角「新增 STRM 规则」添加网盘目录与本地输出路径映射。
            </div>
          </VWindowItem>

          <VWindowItem value="accounts">
            <VRow v-if="accounts.length > 0">
              <VCol v-for="acc in accounts" :key="acc.id" cols="12" md="6">
                <div class="ym-panel-box d-flex justify-space-between align-center">
                  <div>
                    <div class="font-weight-bold text-body-2">{{ acc.name }}</div>
                    <div class="ym-mono text-caption text-medium-emphasis">
                      {{ acc.provider }} · {{ acc.allow_proxy ? '服务器中转' : '原文件 302' }} · 根 {{ acc.root }}
                    </div>
                  </div>
                  <VChip size="small" :color="acc.disabled ? 'warning' : 'success'" variant="tonal">
                    {{ acc.disabled ? '已停用' : '就绪' }}
                  </VChip>
                </div>
              </VCol>
            </VRow>
            <div v-else class="ym-empty-panel">
              暂未配置网盘账号，请点击「添加网盘账号」接入 115 / 移动云盘 / 夸克 / 阿里云盘。
            </div>
          </VWindowItem>

          <VWindowItem v-for="sec in (['maintenance', 'linked-delete', 'diagnostics'] as const)" :key="sec" :value="sec">
            <StrmSecondaryTabs
              v-model:migrate-output-dir="migrateOutputDir"
              v-model:migrate-old-prefix="migrateOldPrefix"
              v-model:migrate-new-prefix="migrateNewPrefix"
              v-model:diag-account="diagAccount"
              :section="sec"
              :accounts="accounts"
              :linked-delete-queue="linkedDeleteQueue"
              :maintenance-output="maintenanceOutput"
              :diag-output="diagOutput"
              @run-repair="runRepair"
              @run-migrate-prefix="runMigratePrefix"
              @undo-linked-delete="undoLinkedDelete"
              @run-diagnostics="runDiagnostics"
            />
          </VWindowItem>
        </VWindow>
      </div>
    </VCard>

    <StrmDialogs
      v-model:dir-dialog-open="dirDialogOpen"
      v-model:account-dialog-open="accountDialogOpen"
      v-model:rule-dialog-open="ruleDialogOpen"
      :dir-form="dirForm"
      :account-form="accountForm"
      :rule-form="ruleForm"
      :rules="rules"
      :accounts="accounts"
      @submit-dir="submitDirGeneration"
      @submit-account="submitNewAccount"
      @submit-rule="submitNewRule"
    />
  </div>
</template>

<style lang="scss" scoped>
.yomuse-strm-page { display: flex; flex-direction: column; gap: 16px; }
.ym-strm-shell { overflow: hidden; }
.ym-strm-header {
  display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between;
  gap: 12px; padding: 16px 20px; border-block-end: 1px solid var(--ym-border);
}
.ym-strm-title { color: var(--ym-ink); font-size: 15px; font-weight: 700; }
.ym-strm-subtitle { margin-block-start: 2px; color: var(--ym-ink-muted); font-size: 12px; }
.ym-strm-tabs { border-block-end: 1px solid var(--ym-border); }
.ym-strm-body { padding: 18px 20px; }
.ym-panel-box {
  padding: 16px; border: 1px solid var(--ym-border); border-radius: 12px; background: var(--ym-surface-2);
}
.ym-table-wrap { overflow: hidden; border: 1px solid var(--ym-border); border-radius: 12px; }
.ym-empty-panel {
  padding: 24px 16px; border: 1px dashed var(--ym-border-strong); border-radius: 12px;
  color: var(--ym-ink-muted); font-size: 13px; text-align: center;
}
</style>

<script setup lang="ts">
import api from '@/api'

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
  secretKey: 'cookie',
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

function showNotice(type: 'info' | 'success' | 'error', text: string) {
  feedbackType.value = type
  feedbackText.value = text
}

async function fetchOverview() {
  loading.value = true
  try {
    // api.get already unwraps {success, message, data}.
    const data = (await api.get('strm/overview')) as any
    if (data && typeof data === 'object') {
      rules.value = data.rules ?? []
      accounts.value = data.accounts ?? []
      linkedDeleteQueue.value = data.linked_delete ?? []
      if (data.job) jobStatus.value = data.job
      if (!diagAccount.value && accounts.value.length > 0) diagAccount.value = accounts.value[0].id
      if (!ruleForm.account_id && accounts.value.length > 0) ruleForm.account_id = accounts.value[0].id
      if (rules.value.length > 0 && migrateOutputDir.value === '/strm') {
        migrateOutputDir.value = rules.value[0].output_dir
      }
    }
  } catch (err: any) {
    showNotice('error', err?.message || '读取 STRM 概览失败')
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
    const data = (await api.post('strm/generate', payload)) as any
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
  } catch (err: any) {
    showNotice('error', err?.message || '提交 STRM 生成任务失败')
  }
}

function openDirDialog(rule?: StrmRule) {
  dirForm.rule_id = rule?.id || rules.value[0]?.id || ''
  dirForm.sub_folder_id = rule?.remote_dir || ''
  dirForm.sub_rel_path = ''
  dirDialogOpen.value = true
}

async function submitDirGeneration() {
  dirDialogOpen.value = false
  try {
    await api.post('strm/generate-dir', {
      rule_id: dirForm.rule_id,
      mode: 'dir',
      sub_folder_id: dirForm.sub_folder_id,
      sub_rel_path: dirForm.sub_rel_path,
    })
    showNotice('success', '已提交指定目录 STRM 生成任务')
  } catch (err: any) {
    showNotice('error', err?.message || '指定目录生成失败')
  } finally {
    await fetchOverview()
  }
}

async function submitNewAccount() {
  try {
    const secrets: Record<string, string> = {}
    if (accountForm.secretValue.trim()) {
      const key =
        accountForm.provider === '139' || accountForm.provider === '139old'
          ? 'authorization'
          : accountForm.provider === 'ali' || accountForm.provider === 'quarktv'
            ? 'refresh_token'
            : 'cookie'
      secrets[key] = accountForm.secretValue.trim()
    }
    await api.post('strm/accounts', {
      name: accountForm.name.trim(),
      provider: accountForm.provider,
      root: accountForm.root.trim() || '0',
      drive: accountForm.drive.trim(),
      allow_proxy: accountForm.allow_proxy,
      secrets,
    })
    accountDialogOpen.value = false
    accountForm.name = ''
    accountForm.secretValue = ''
    showNotice('success', '网盘账号已保存')
    await fetchOverview()
  } catch (err: any) {
    showNotice('error', err?.message || '保存网盘账号失败')
  }
}

async function submitNewRule() {
  try {
    await api.post('strm/rules', { ...ruleForm })
    ruleDialogOpen.value = false
    ruleForm.name = ''
    showNotice('success', 'STRM 目录规则已保存')
    await fetchOverview()
  } catch (err: any) {
    showNotice('error', err?.message || '保存 STRM 规则失败')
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
  } catch (err: any) {
    showNotice('error', err?.message || '重试失败项出错')
  } finally {
    await fetchOverview()
  }
}

async function runRepair(dryRun: boolean) {
  try {
    const rep = (await api.post('strm/repair', { dry_run: dryRun })) as any
    maintenanceOutput.value = `核对 ${rep?.checked ?? 0} 条 · 缺失 ${rep?.missing ?? 0} · 漂移 ${rep?.drifted ?? 0} · 已修复 ${rep?.repaired ?? 0}`
    showNotice('success', dryRun ? '缺失检测预览完成' : '缺失 STRM 补齐完成')
  } catch (err: any) {
    showNotice('error', err?.message || '缺失修复失败')
  } finally {
    await fetchOverview()
  }
}

async function runMigratePrefix(dryRun: boolean) {
  try {
    const rep = (await api.post('strm/migrate-prefix', {
      output_dir: migrateOutputDir.value,
      old_prefix: migrateOldPrefix.value,
      new_prefix: migrateNewPrefix.value,
      dry_run: dryRun,
    })) as any
    maintenanceOutput.value = `扫描 ${rep?.scanned ?? 0} 个 STRM · 命中 ${rep?.matched ?? 0} · 已更新 ${rep?.updated ?? 0}`
    showNotice('success', dryRun ? '前缀迁移预览完成' : 'STRM 播放入口已更新')
  } catch (err: any) {
    showNotice('error', err?.message || '前缀迁移失败')
  }
}

async function undoLinkedDelete(id: string) {
  try {
    await api.post(`strm/linked-delete/${id}/undo`)
    showNotice('success', '已撤销该联动删除任务')
  } catch (err: any) {
    showNotice('error', err?.message || '撤销失败')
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
    const data = (await api.post('strm/diagnose', { account_id: diagAccount.value })) as any
    diagOutput.value = JSON.stringify(data, null, 2)
  } catch (err: any) {
    diagOutput.value = `诊断失败：${err?.message || '请检查网盘凭据或网络'}`
  }
}

onMounted(() => {
  void fetchOverview()
})
</script>

<template>
  <div class="yomovie-strm-page">
    <VAlert
      v-if="feedbackText"
      :type="feedbackType"
      variant="tonal"
      density="compact"
      closable
      class="mb-3"
      @click:close="feedbackText = ''"
    >
      {{ feedbackText }}
    </VAlert>

    <VCard class="mb-4">
      <VCardItem>
        <VCardTitle class="d-flex align-center justify-space-between flex-wrap gap-2">
          <span>STRM 与播放（YoLink 共享内核）</span>
          <div class="d-flex gap-2">
            <VBtn size="small" color="primary" variant="tonal" prepend-icon="mdi-cloud-plus-outline" @click="accountDialogOpen = true">
              添加网盘账号
            </VBtn>
            <VBtn size="small" color="info" variant="tonal" prepend-icon="mdi-folder-plus-outline" @click="ruleDialogOpen = true">
              新增 STRM 规则
            </VBtn>
            <VBtn size="small" variant="tonal" :loading="loading" prepend-icon="mdi-refresh" @click="fetchOverview">
              刷新状态
            </VBtn>
          </div>
        </VCardTitle>
        <VCardSubtitle>全量 / 指定目录 / 增量 STRM 生成、多网盘直连、302 播放诊断与 Emby 联动删除</VCardSubtitle>
      </VCardItem>

      <VTabs v-model="activeTab" class="px-4">
        <VTab value="workbench" prepend-icon="mdi-play-box-multiple-outline">STRM 工作台与规则</VTab>
        <VTab value="accounts" prepend-icon="mdi-cloud-outline">网盘账号</VTab>
        <VTab value="maintenance" prepend-icon="mdi-wrench-outline">缺失修复与迁移</VTab>
        <VTab value="linked-delete" prepend-icon="mdi-delete-restore">Emby 联动删除</VTab>
        <VTab value="diagnostics" prepend-icon="mdi-stethoscope">302 诊断</VTab>
      </VTabs>

      <VDivider />

      <VCardText>
        <VWindow v-model="activeTab">
          <!-- 1. STRM 工作台与目录规则 -->
          <VWindowItem value="workbench">
            <VSheet border rounded class="pa-4 mb-4">
              <div class="d-flex align-center justify-space-between flex-wrap gap-3 mb-3">
                <div>
                  <div class="text-subtitle-1 font-weight-medium">STRM 生成工作台</div>
                  <div class="text-caption text-medium-emphasis">
                    状态：{{ jobStatus.mode }} · 目标：{{ jobStatus.target }} · 生成 {{ jobStatus.created }} / 跳过
                    {{ jobStatus.skipped }} / 失败 {{ jobStatus.failed }}
                  </div>
                </div>
                <div class="d-flex flex-wrap gap-2">
                  <VBtn color="primary" size="small" prepend-icon="mdi-sync" @click="runGeneration('full')">
                    全量生成 STRM
                  </VBtn>
                  <VBtn color="info" variant="tonal" size="small" prepend-icon="mdi-folder-search-outline" @click="openDirDialog()">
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
              <VProgressLinear :model-value="jobStatus.progress" color="primary" height="6" rounded />
            </VSheet>

            <VTable v-if="rules.length > 0" density="comfortable">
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
                    <div class="font-weight-medium">{{ rule.name }}</div>
                    <div class="text-caption text-medium-emphasis">账号 {{ rule.account_id }}</div>
                  </td>
                  <td class="text-caption">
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
            <VAlert v-else type="info" variant="tonal" density="compact">
              暂无 STRM 目录规则，请点击上方「新增 STRM 规则」添加网盘目录与本地输出路径映射。
            </VAlert>
          </VWindowItem>

          <!-- 2. 网盘账号 -->
          <VWindowItem value="accounts">
            <VRow v-if="accounts.length > 0">
              <VCol v-for="acc in accounts" :key="acc.id" cols="12" md="6">
                <VSheet border rounded class="pa-4">
                  <div class="d-flex justify-space-between align-center mb-2">
                    <div>
                      <div class="font-weight-medium">{{ acc.name }}</div>
                      <div class="text-caption text-medium-emphasis">
                        {{ acc.provider }} · {{ acc.allow_proxy ? '服务器中转' : '302 直连' }} · 根目录 {{ acc.root }}
                      </div>
                    </div>
                    <VChip size="small" :color="acc.disabled ? 'warning' : 'success'" variant="tonal">
                      {{ acc.disabled ? '已停用' : '正常' }}
                    </VChip>
                  </div>
                </VSheet>
              </VCol>
            </VRow>
            <VAlert v-else type="info" variant="tonal" density="compact">
              暂未配置网盘账号，请点击上方「添加网盘账号」接入 115 / 移动云盘 / 夸克 / 阿里云盘。
            </VAlert>
          </VWindowItem>

          <!-- 3. 缺失修复与入口迁移 -->
          <VWindowItem value="maintenance">
            <VAlert v-if="maintenanceOutput" type="info" variant="tonal" density="compact" class="mb-3">
              {{ maintenanceOutput }}
            </VAlert>
            <VRow>
              <VCol cols="12" md="6">
                <VSheet border rounded class="pa-4">
                  <div class="text-subtitle-1 font-weight-medium mb-1">缺失 STRM 检测与修复</div>
                  <div class="text-caption text-medium-emphasis mb-3">
                    核对已登记网盘媒体与本地 STRM 文件，先预览差异再确认补齐，不覆盖冲突文件。
                  </div>
                  <div class="d-flex gap-2">
                    <VBtn size="small" variant="tonal" @click="runRepair(true)">预览缺失修复</VBtn>
                    <VBtn size="small" color="primary" @click="runRepair(false)">确认补齐缺失</VBtn>
                  </div>
                </VSheet>
              </VCol>
              <VCol cols="12" md="6">
                <VSheet border rounded class="pa-4">
                  <div class="text-subtitle-1 font-weight-medium mb-1">旧 STRM 播放入口迁移</div>
                  <div class="text-caption text-medium-emphasis mb-3">
                    更换服务地址或从独立 YoLink 切换时，批量更新 STRM 前缀并同步索引库；继承原签名密钥无需重扫 Emby。
                  </div>
                  <VTextField v-model="migrateOutputDir" label="本地 STRM 根目录" density="compact" class="mb-2" />
                  <VTextField v-model="migrateOldPrefix" label="旧播放前缀" density="compact" class="mb-2" />
                  <VTextField v-model="migrateNewPrefix" label="新播放前缀" density="compact" class="mb-3" />
                  <div class="d-flex gap-2">
                    <VBtn size="small" variant="tonal" @click="runMigratePrefix(true)">试运行预览</VBtn>
                    <VBtn size="small" color="primary" @click="runMigratePrefix(false)">确认迁移入口</VBtn>
                  </div>
                </VSheet>
              </VCol>
            </VRow>
          </VWindowItem>

          <!-- 4. Emby 联动删除 -->
          <VWindowItem value="linked-delete">
            <VList v-if="linkedDeleteQueue.length > 0" border rounded>
              <VListItem
                v-for="item in linkedDeleteQueue"
                :key="item.id"
                :title="item.name"
                :subtitle="`${item.dest_path} · 状态：${item.status}`"
              >
                <template #append>
                  <VBtn v-if="item.status === 'pending'" size="small" variant="tonal" @click="undoLinkedDelete(item.id)">
                    撤销删除
                  </VBtn>
                </template>
              </VListItem>
            </VList>
            <VAlert v-else type="info" variant="tonal" density="compact">
              当前无待执行的 Emby 联动删除项（默认延迟移入网盘回收站，带撤销与熔断保护）。
            </VAlert>
          </VWindowItem>

          <!-- 5. 302 播放诊断 -->
          <VWindowItem value="diagnostics">
            <div class="d-flex align-center gap-3 flex-wrap mb-3">
              <VSelect
                v-model="diagAccount"
                :items="accounts"
                item-title="name"
                item-value="id"
                label="选择诊断账号"
                density="compact"
                hide-details
                style="max-width: 320px"
              />
              <VBtn color="primary" size="small" prepend-icon="mdi-stethoscope" @click="runDiagnostics">
                执行链路诊断
              </VBtn>
            </div>
            <VSheet border rounded class="pa-3 text-caption" style="white-space: pre-wrap; font-family: monospace">
              {{ diagOutput }}
            </VSheet>
          </VWindowItem>
        </VWindow>
      </VCardText>
    </VCard>

    <!-- 指定目录生成 STRM 弹窗 -->
    <VDialog v-model="dirDialogOpen" max-width="520">
      <VCard>
        <VCardTitle>指定目录生成 STRM</VCardTitle>
        <VCardText>
          <VSelect
            v-model="dirForm.rule_id"
            :items="rules"
            item-title="name"
            item-value="id"
            label="所属 STRM 规则"
            density="compact"
            class="mb-3"
          />
          <VTextField v-model="dirForm.sub_folder_id" label="云端目录 ID（如 115 cid）" density="compact" class="mb-3" />
          <VTextField v-model="dirForm.sub_rel_path" label="相对输出子路径（可选，如 电影/4K）" density="compact" />
        </VCardText>
        <VCardActions>
          <VSpacer />
          <VBtn variant="text" @click="dirDialogOpen = false">取消</VBtn>
          <VBtn color="primary" @click="submitDirGeneration">开始生成</VBtn>
        </VCardActions>
      </VCard>
    </VDialog>

    <!-- 添加网盘账号弹窗 -->
    <VDialog v-model="accountDialogOpen" max-width="520">
      <VCard>
        <VCardTitle>添加网盘账号</VCardTitle>
        <VCardText>
          <VTextField v-model="accountForm.name" label="账号名称" density="compact" class="mb-3" />
          <VSelect
            v-model="accountForm.provider"
            :items="[
              { title: '115 网盘', value: '115' },
              { title: '移动云盘 (新版)', value: '139' },
              { title: '夸克网页', value: 'quark' },
              { title: '夸克 TV', value: 'quarktv' },
              { title: '阿里云盘 OpenAPI', value: 'ali' },
            ]"
            label="网盘通道"
            density="compact"
            class="mb-3"
          />
          <VTextField v-model="accountForm.root" label="根目录 ID（115 默认 0）" density="compact" class="mb-3" />
          <VTextField v-if="accountForm.provider === 'ali'" v-model="accountForm.drive" label="阿里 drive_id" density="compact" class="mb-3" />
          <VTextarea v-model="accountForm.secretValue" label="凭据（Cookie / Authorization / Refresh Token）" rows="3" density="compact" class="mb-2" />
          <VSwitch v-model="accountForm.allow_proxy" label="允许服务器中转（302 失败或夸克网页通道时开启）" color="primary" hide-details />
        </VCardText>
        <VCardActions>
          <VSpacer />
          <VBtn variant="text" @click="accountDialogOpen = false">取消</VBtn>
          <VBtn color="primary" @click="submitNewAccount">保存账号</VBtn>
        </VCardActions>
      </VCard>
    </VDialog>

    <!-- 新增 STRM 规则弹窗 -->
    <VDialog v-model="ruleDialogOpen" max-width="520">
      <VCard>
        <VCardTitle>新增 STRM 目录规则</VCardTitle>
        <VCardText>
          <VTextField v-model="ruleForm.name" label="规则名称" density="compact" class="mb-3" />
          <VSelect
            v-model="ruleForm.account_id"
            :items="accounts"
            item-title="name"
            item-value="id"
            label="所属网盘账号"
            density="compact"
            class="mb-3"
          />
          <VTextField v-model="ruleForm.remote_dir" label="云端起始目录 ID" density="compact" class="mb-3" />
          <VTextField v-model="ruleForm.remote_path" label="云端路径备注（如 /影视库）" density="compact" class="mb-3" />
          <VTextField v-model="ruleForm.output_dir" label="本地 STRM 输出目录" density="compact" class="mb-2" />
          <VSwitch v-model="ruleForm.sync_subtitles" label="同步匹配外挂字幕" color="primary" hide-details />
          <VSwitch v-model="ruleForm.linked_delete" label="启用 Emby 联动删除（仅移入回收站）" color="primary" hide-details />
        </VCardText>
        <VCardActions>
          <VSpacer />
          <VBtn variant="text" @click="ruleDialogOpen = false">取消</VBtn>
          <VBtn color="primary" @click="submitNewRule">保存规则</VBtn>
        </VCardActions>
      </VCard>
    </VDialog>
  </div>
</template>

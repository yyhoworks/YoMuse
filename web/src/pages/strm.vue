<script setup lang="ts">
import api from '@/api'

interface StrmRule {
  id: string
  name: string
  account: string
  remote_dir: string
  output_dir: string
  sync_subtitles: boolean
  sync_nfo: boolean
  linked_delete: boolean
  count: number
  schedule: string
}

interface CloudAccount {
  id: string
  provider: string
  name: string
  play_mode: string
  used_percent: number
  capacity_label: string
  health: string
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
  title: string
  remote_path: string
  note: string
}

const activeTab = ref('workbench')
const loading = ref(false)
const dirDialogOpen = ref(false)
const dirForm = reactive({ account: '', remote_dir: '', output_dir: '', sync_subtitles: true })
const diagAccount = ref('')
const diagOutput = ref('点击「执行 4 步诊断」验证签名校验、网盘直链解析、HTTP Range 拖动与 302 耗时。')
const migrateOldPrefix = ref('')
const migrateNewPrefix = ref('')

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

async function fetchOverview() {
  loading.value = true
  try {
    const res = (await api.get('strm/overview')) as any
    if (res?.data) {
      rules.value = res.data.rules ?? []
      accounts.value = res.data.accounts ?? []
      linkedDeleteQueue.value = res.data.linked_delete ?? []
      if (res.data.job) jobStatus.value = res.data.job
      if (!diagAccount.value && accounts.value.length > 0) diagAccount.value = accounts.value[0].id
    }
  } catch {
    // 后端接入 YoLink 共享包前保持空状态提示，不阻断页面交互。
  } finally {
    loading.value = false
  }
}

async function runGeneration(mode: 'full' | 'incremental' | 'dry_run', ruleId?: string) {
  try {
    const res = (await api.post('strm/generate', { mode, rule_id: ruleId || '' })) as any
    if (res?.data) jobStatus.value = res.data
  } catch {
    jobStatus.value = {
      ...jobStatus.value,
      mode: `已提交 ${mode}`,
      target: ruleId || '全部规则',
    }
  }
}

function openDirDialog(rule?: StrmRule) {
  dirForm.account = rule?.account || accounts.value[0]?.name || ''
  dirForm.remote_dir = rule?.remote_dir || '/'
  dirForm.output_dir = rule?.output_dir || '/strm'
  dirForm.sync_subtitles = rule ? rule.sync_subtitles : true
  dirDialogOpen.value = true
}

async function submitDirGeneration() {
  dirDialogOpen.value = false
  try {
    await api.post('strm/generate-dir', { ...dirForm })
  } finally {
    await fetchOverview()
  }
}

async function cancelJob() {
  try {
    await api.post('strm/cancel')
  } finally {
    await fetchOverview()
  }
}

async function retryFailed() {
  try {
    await api.post('strm/retry-failed')
  } finally {
    await fetchOverview()
  }
}

async function runRepair(dryRun: boolean) {
  await api.post('strm/repair', { dry_run: dryRun }).catch(() => undefined)
  await fetchOverview()
}

async function runMigratePrefix() {
  await api
    .post('strm/migrate-prefix', {
      old_prefix: migrateOldPrefix.value,
      new_prefix: migrateNewPrefix.value,
    })
    .catch(() => undefined)
}

async function undoLinkedDelete(id: string) {
  await api.post(`strm/linked-delete/${id}/undo`).catch(() => undefined)
  await fetchOverview()
}

async function runDiagnostics() {
  diagOutput.value = '正在执行 4 步播放链路诊断...'
  try {
    const res = (await api.post('strm/diagnose', { account_id: diagAccount.value })) as any
    diagOutput.value = res?.data?.report || '诊断已完成。'
  } catch {
    diagOutput.value = '当前后端尚未接入 YoLink 共享内核（Phase 1 第 2 步接入后可用）。'
  }
}

onMounted(() => {
  void fetchOverview()
})
</script>

<template>
  <div class="yomovie-strm-page">
    <VCard class="mb-4">
      <VCardItem>
        <VCardTitle class="d-flex align-center justify-space-between flex-wrap gap-2">
          <span>STRM 与播放（YoLink 共享内核）</span>
          <VBtn size="small" variant="tonal" :loading="loading" prepend-icon="mdi-refresh" @click="fetchOverview">
            刷新状态
          </VBtn>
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
                  <th>已生成</th>
                  <th>快捷操作</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="rule in rules" :key="rule.id">
                  <td>
                    <div class="font-weight-medium">{{ rule.name }}</div>
                    <div class="text-caption text-medium-emphasis">{{ rule.account }} · {{ rule.schedule }}</div>
                  </td>
                  <td class="text-caption">
                    <div>{{ rule.remote_dir }}</div>
                    <div class="text-medium-emphasis">→ {{ rule.output_dir }}</div>
                  </td>
                  <td>
                    <VChip size="x-small" class="me-1">{{ rule.sync_subtitles ? '同步字幕' : '仅 STRM' }}</VChip>
                    <VChip size="x-small" :color="rule.linked_delete ? 'success' : undefined">
                      {{ rule.linked_delete ? '联动删开' : '联动删关' }}
                    </VChip>
                  </td>
                  <td>{{ rule.count }}</td>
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
              暂无 STRM 目录规则。完成 YoLink 共享内核接入与凭据迁移后，将自动载入你的 115 / 移动 / 夸克 / 阿里规则。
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
                      <div class="text-caption text-medium-emphasis">{{ acc.provider }} · {{ acc.play_mode }}</div>
                    </div>
                    <VChip size="small" color="success" variant="tonal">{{ acc.health }}</VChip>
                  </div>
                  <VProgressLinear :model-value="acc.used_percent" color="primary" height="6" rounded class="my-2" />
                  <div class="text-caption text-medium-emphasis">{{ acc.capacity_label }}</div>
                </VSheet>
              </VCol>
            </VRow>
            <VAlert v-else type="info" variant="tonal" density="compact">
              暂未配置网盘账号（支持 115、移动云盘、夸克 TV/网页、阿里云盘直连，无需 OpenList）。
            </VAlert>
          </VWindowItem>

          <!-- 3. 缺失修复与入口迁移 -->
          <VWindowItem value="maintenance">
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
                    更换服务地址或从独立 YoLink 切换时，批量更新 STRM 前缀；继承原签名密钥无需重扫 Emby。
                  </div>
                  <VTextField v-model="migrateOldPrefix" label="旧播放前缀" density="compact" class="mb-2" />
                  <VTextField v-model="migrateNewPrefix" label="新播放前缀" density="compact" class="mb-3" />
                  <VBtn size="small" color="primary" @click="runMigratePrefix">预览并迁移入口</VBtn>
                </VSheet>
              </VCol>
            </VRow>
          </VWindowItem>

          <!-- 4. Emby 联动删除 -->
          <VWindowItem value="linked-delete">
            <VList v-if="linkedDeleteQueue.length > 0" border rounded>
              <VListItem v-for="item in linkedDeleteQueue" :key="item.id" :title="item.title" :subtitle="`${item.remote_path} · ${item.note}`">
                <template #append>
                  <VBtn size="small" variant="tonal" @click="undoLinkedDelete(item.id)">撤销删除</VBtn>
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
                label="选择诊断通道"
                density="compact"
                hide-details
                style="max-width: 320px"
              />
              <VBtn color="primary" size="small" prepend-icon="mdi-stethoscope" @click="runDiagnostics">
                执行 4 步诊断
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
          <VTextField v-model="dirForm.account" label="网盘账号" density="compact" class="mb-3" />
          <VTextField v-model="dirForm.remote_dir" label="云端目录路径" density="compact" class="mb-3" />
          <VTextField v-model="dirForm.output_dir" label="本地 STRM 输出目录" density="compact" class="mb-2" />
          <VSwitch v-model="dirForm.sync_subtitles" label="同步匹配的外挂字幕" color="primary" hide-details />
        </VCardText>
        <VCardActions>
          <VSpacer />
          <VBtn variant="text" @click="dirDialogOpen = false">取消</VBtn>
          <VBtn color="primary" @click="submitDirGeneration">开始生成</VBtn>
        </VCardActions>
      </VCard>
    </VDialog>
  </div>
</template>

<script setup lang="ts">
import api from '@/api'
import type { CloudAccount, CloudEntry, StrmGenerateResponse, StrmRule } from './strmTypes'

export interface TargetedDirSelection {
  ruleId: string
  targets: Array<{ folderId: string; relPath: string; name: string }>
  dryRun: boolean
}

export interface PickedCloudDir {
  accountId: string
  folderId: string
  remotePath: string
}

const props = defineProps<{
  modelValue: boolean
  mode: 'generate' | 'pick'
  rules: StrmRule[]
  accounts: CloudAccount[]
  initialRuleId?: string
  initialAccountId?: string
}>()

const emit = defineEmits<{
  'update:modelValue': [open: boolean]
  'submit-generate': [payload: TargetedDirSelection]
  'picked-dir': [payload: PickedCloudDir]
}>()

interface PathSegment {
  id: string
  name: string
}

const selectedRuleId = ref('')
const selectedAccountId = ref('')
const pathStack = ref<PathSegment[]>([])
const entries = ref<CloudEntry[]>([])
const selectedIds = ref<string[]>([])
const searchKeyword = ref('')
const loading = ref(false)
const loadError = ref('')
const manualMode = ref(false)
const manualFolderId = ref('')
const manualRelPath = ref('')
const dryRunLoading = ref(false)
const dryRunSummary = ref('')

const activeRule = computed(() => props.rules.find(r => r.id === selectedRuleId.value))
const activeAccount = computed(() => {
  const id = props.mode === 'generate' ? activeRule.value?.account_id : selectedAccountId.value
  return props.accounts.find(a => a.id === id)
})

const rootFolderId = computed(() => {
  if (props.mode === 'generate') return activeRule.value?.remote_dir || '0'
  return activeAccount.value?.root || '0'
})

const rootDisplayPath = computed(() => {
  if (props.mode === 'generate') return activeRule.value?.remote_path || '/'
  return '/'
})

const currentFolderId = computed(() =>
  pathStack.value.length > 0 ? pathStack.value[pathStack.value.length - 1].id : rootFolderId.value,
)

const currentRelPrefix = computed(() => pathStack.value.map(s => s.name).join('/'))

const folderEntries = computed(() => {
  const kw = (searchKeyword.value ?? '').trim().toLowerCase()
  return entries.value.filter(e => e.dir && (!kw || e.name.toLowerCase().includes(kw)))
})

const fileCount = computed(() => entries.value.filter(e => !e.dir).length)

const previewTargets = computed(() => {
  if (manualMode.value) {
    if (!manualFolderId.value.trim()) return []
    return [{
      folderId: manualFolderId.value.trim(),
      relPath: manualRelPath.value.trim(),
      name: manualRelPath.value.trim() || manualFolderId.value.trim(),
    }]
  }

  const chosen = entries.value.filter(e => e.dir && selectedIds.value.includes(e.id))
  if (chosen.length > 0) {
    return chosen.map(c => ({
      folderId: c.id,
      relPath: currentRelPrefix.value ? `${currentRelPrefix.value}/${c.name}` : c.name,
      name: c.name,
    }))
  }

  return [{
    folderId: currentFolderId.value,
    relPath: currentRelPrefix.value,
    name: pathStack.value.length > 0 ? pathStack.value[pathStack.value.length - 1].name : rootDisplayPath.value,
  }]
})

let fetchSeq = 0

async function fetchDir(folderId: string) {
  const seq = ++fetchSeq
  const accountId = activeAccount.value?.id
  selectedIds.value = []
  if (!accountId) {
    entries.value = []
    loading.value = false
    return
  }
  loading.value = true
  loadError.value = ''
  dryRunSummary.value = ''
  try {
    const res = await api.get<CloudEntry[]>(`strm/accounts/${encodeURIComponent(accountId)}/list`, {
      params: { parent: folderId },
    })
    if (seq !== fetchSeq) return
    entries.value = Array.isArray(res) ? res : []
    selectedIds.value = []
  } catch (err: unknown) {
    if (seq !== fetchSeq) return
    entries.value = []
    const msg = err instanceof Error ? err.message : '读取云端目录失败'
    loadError.value = `${msg}（可切换「手动输入」直接填写目录 ID）`
  } finally {
    if (seq === fetchSeq) {
      loading.value = false
    }
  }
}

function resetAndLoad() {
  pathStack.value = []
  searchKeyword.value = ''
  selectedIds.value = []
  dryRunSummary.value = ''
  manualMode.value = false
  manualFolderId.value = ''
  manualRelPath.value = ''
  void fetchDir(rootFolderId.value)
}

function drillInto(entry: CloudEntry) {
  if (!entry.dir) return
  pathStack.value = [...pathStack.value, { id: entry.id, name: entry.name }]
  searchKeyword.value = ''
  void fetchDir(entry.id)
}

function navigateToDepth(depth: number) {
  pathStack.value = pathStack.value.slice(0, depth)
  void fetchDir(currentFolderId.value)
}

function toggleSelect(entry: CloudEntry) {
  if (props.mode === 'pick') {
    selectedIds.value = selectedIds.value[0] === entry.id ? [] : [entry.id]
    return
  }
  if (selectedIds.value.includes(entry.id)) {
    selectedIds.value = selectedIds.value.filter(id => id !== entry.id)
  } else {
    selectedIds.value = [...selectedIds.value, entry.id]
  }
  dryRunSummary.value = ''
}

function trimSlashes(input: string, trimLeading = false) {
  let out = input
  while (out.endsWith('/')) out = out.slice(0, -1)
  if (trimLeading) {
    while (out.startsWith('/')) out = out.slice(1)
  }
  return out
}

function buildOutputPreview(relPath: string) {
  const base = trimSlashes(activeRule.value?.output_dir || '')
  if (!relPath) return base || '/'
  return base ? `${base}/${relPath}` : `/${relPath}`
}

async function runDryPreview() {
  const targets = previewTargets.value
  if (!activeRule.value || targets.length === 0) return
  dryRunLoading.value = true
  dryRunSummary.value = ''
  try {
    const body: Record<string, unknown> = {
      rule_id: activeRule.value.id,
      mode: 'dir',
      dry_run: true,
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
    const created = res?.result?.created ?? res?.created ?? 0
    const skipped = res?.result?.skipped ?? res?.skipped ?? 0
    const subs = res?.result?.subtitles ?? 0
    dryRunSummary.value = `试运行预检（${targets.map(t => t.name).join('、')}）：预计新增 ${created} 个 STRM · 跳过 ${skipped} · 字幕 ${subs}`
  } catch (err: unknown) {
    dryRunSummary.value = err instanceof Error ? err.message : '试运行失败'
  } finally {
    dryRunLoading.value = false
  }
}

function confirmAction() {
  if (props.mode === 'pick') {
    const target = previewTargets.value[0]
    if (!activeAccount.value || !target) return
    const cleanPath = target.relPath ? `/${trimSlashes(target.relPath, true)}` : '/'
    emit('picked-dir', {
      accountId: activeAccount.value.id,
      folderId: target.folderId,
      remotePath: cleanPath,
    })
    emit('update:modelValue', false)
    return
  }

  if (!activeRule.value || previewTargets.value.length === 0) return
  emit('submit-generate', {
    ruleId: activeRule.value.id,
    targets: previewTargets.value,
    dryRun: false,
  })
  emit('update:modelValue', false)
}

watch(
  () => props.modelValue,
  open => {
    if (!open) return
    if (props.mode === 'generate') {
      selectedRuleId.value = props.initialRuleId || props.rules[0]?.id || ''
    } else {
      selectedAccountId.value = props.initialAccountId || props.accounts[0]?.id || ''
    }
    resetAndLoad()
  },
)
</script>

<template>
  <VDialog :model-value="modelValue" max-width="640" @update:model-value="emit('update:modelValue', $event)">
    <VCard class="ym-picker-card">
      <VCardTitle class="d-flex align-center justify-space-between py-3 px-5">
        <span class="text-subtitle-1 font-weight-bold">
          {{ mode === 'generate' ? '定向目录生成 STRM' : '选择云端目录' }}
        </span>
        <div class="d-flex align-center gap-2">
          <VBtn size="x-small" variant="text" @click="manualMode = !manualMode">
            {{ manualMode ? '返回目录树' : '手动输入 ID' }}
          </VBtn>
          <VBtn icon="mdi-close" size="x-small" variant="text" aria-label="关闭" @click="emit('update:modelValue', false)" />
        </div>
      </VCardTitle>
      <VDivider />

      <VCardText class="pa-4">
        <div class="ym-picker-controls mb-3">
          <VSelect
            v-if="mode === 'generate'"
            v-model="selectedRuleId"
            :items="rules"
            item-title="name"
            item-value="id"
            label="所属规则"
            density="compact"
            variant="outlined"
            hide-details
            @update:model-value="resetAndLoad"
          />
          <VSelect
            v-else
            v-model="selectedAccountId"
            :items="accounts"
            item-title="name"
            item-value="id"
            label="网盘账号"
            density="compact"
            variant="outlined"
            hide-details
            @update:model-value="resetAndLoad"
          />
          <VTextField
            v-if="!manualMode"
            v-model="searchKeyword"
            placeholder="过滤子目录..."
            density="compact"
            variant="outlined"
            hide-details
            clearable
          />
          <VBtn
            v-if="!manualMode"
            size="small"
            variant="tonal"
            :disabled="pathStack.length === 0"
            @click="navigateToDepth(pathStack.length - 1)"
          >
            上级
          </VBtn>
        </div>

        <template v-if="!manualMode">
          <div class="ym-crumbs ym-mono mb-2">
            <button type="button" class="ym-crumb" @click="navigateToDepth(0)">{{ rootDisplayPath }}</button>
            <template v-for="(seg, idx) in pathStack" :key="seg.id">
              <span class="ym-crumb-sep">/</span>
              <button type="button" class="ym-crumb" @click="navigateToDepth(idx + 1)">{{ seg.name }}</button>
            </template>
            <span v-if="fileCount > 0" class="ym-crumb-files">（含 {{ fileCount }} 个文件）</span>
          </div>

          <VAlert v-if="loadError" type="warning" variant="tonal" density="compact" class="mb-2">
            {{ loadError }}
          </VAlert>

          <div class="ym-tree-box">
            <div v-if="loading" class="ym-tree-empty">正在读取云端目录...</div>
            <template v-else-if="folderEntries.length > 0">
              <div
                v-for="entry in folderEntries"
                :key="entry.id"
                class="ym-tree-row"
                :class="{ 'is-selected': selectedIds.includes(entry.id) }"
              >
                <button
                  type="button"
                  :role="mode === 'pick' ? undefined : 'checkbox'"
                  :aria-checked="mode === 'pick' ? undefined : selectedIds.includes(entry.id)"
                  :aria-pressed="mode === 'pick' ? selectedIds.includes(entry.id) : undefined"
                  class="ym-tree-row__main"
                  @click="toggleSelect(entry)"
                  @dblclick="drillInto(entry)"
                >
                  <VIcon
                    :icon="
                      mode === 'pick'
                        ? selectedIds.includes(entry.id)
                          ? 'mdi-radiobox-marked'
                          : 'mdi-radiobox-blank'
                        : selectedIds.includes(entry.id)
                          ? 'mdi-checkbox-marked'
                          : 'mdi-checkbox-blank-outline'
                    "
                    :color="selectedIds.includes(entry.id) ? 'primary' : undefined"
                    size="18"
                  />
                  <VIcon icon="mdi-folder-outline" size="18" color="primary" />
                  <span class="ym-tree-row__name">{{ entry.name }}</span>
                </button>
                <VBtn size="x-small" variant="text" @click="drillInto(entry)">进入 ›</VBtn>
              </div>
            </template>
            <div v-else class="ym-tree-empty">
              {{ searchKeyword ? '无匹配子目录' : '当前目录无下级文件夹，可直接对当前目录执行操作' }}
            </div>
          </div>
        </template>

        <template v-else>
          <VTextField
            v-model="manualFolderId"
            label="云端目录 ID（如 115 cid / 夸克 fid）"
            density="compact"
            variant="outlined"
            class="mb-3"
          />
          <VTextField
            v-model="manualRelPath"
            label="相对输出子路径（可选，如 2026新片/某片）"
            density="compact"
            variant="outlined"
          />
        </template>

        <div class="ym-preview-box ym-mono mt-3">
          <div v-for="t in previewTargets" :key="t.folderId" class="ym-preview-line">
            <span>{{ t.name }}</span>
            <span class="ym-preview-arrow">→</span>
            <span class="ym-preview-dest">
              {{ mode === 'generate' ? buildOutputPreview(t.relPath) : `ID: ${t.folderId}` }}
            </span>
          </div>
        </div>

        <VAlert v-if="dryRunSummary" type="info" variant="tonal" density="compact" class="mt-3">
          {{ dryRunSummary }}
        </VAlert>
      </VCardText>

      <VDivider />
      <VCardActions class="px-5 py-3">
        <span class="text-caption text-medium-emphasis">
          {{ mode === 'generate' ? `已选 ${previewTargets.length} 个目录` : '单击选中，双击进入' }}
        </span>
        <VSpacer />
        <VBtn
          v-if="mode === 'generate'"
          size="small"
          variant="tonal"
          :loading="dryRunLoading"
          :disabled="previewTargets.length === 0 || (!manualMode && (loading || Boolean(loadError)))"
          @click="runDryPreview"
        >
          试运行
        </VBtn>
        <VBtn
          size="small"
          color="primary"
          variant="flat"
          :disabled="previewTargets.length === 0 || (!manualMode && (loading || Boolean(loadError)))"
          @click="confirmAction"
        >
          {{ mode === 'generate' ? '立即生成' : '确认目录' }}
        </VBtn>
      </VCardActions>
    </VCard>
  </VDialog>
</template>

<style lang="scss" scoped>
.ym-picker-controls {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 180px) auto;
  gap: 8px;
  align-items: center;
}

.ym-crumbs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
  padding: 7px 10px;
  border: 1px solid var(--ym-border);
  border-radius: 9px;
  background: var(--ym-surface-2);
  font-size: 12px;
}

.ym-crumb {
  border: none;
  background: transparent;
  color: var(--ym-primary);
  font-weight: 600;
  cursor: pointer;

  &:hover {
    text-decoration: underline;
  }
}

.ym-crumb-sep,
.ym-crumb-files {
  color: var(--ym-ink-muted);
}

.ym-tree-box {
  max-block-size: 240px;
  overflow-y: auto;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
}

.ym-tree-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 12px;
  border-block-end: 1px solid var(--ym-border);
  cursor: pointer;

  &:last-child {
    border-block-end: none;
  }

  &:hover {
    background: var(--ym-surface-hover);
  }

  &.is-selected {
    background: var(--ym-primary-soft);
  }
}

.ym-tree-row__main {
  display: flex;
  flex: 1;
  align-items: center;
  gap: 8px;
  min-inline-size: 0;
  padding: 0;
  border: none;
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: start;
  cursor: pointer;
}

.ym-tree-row__name {
  overflow: hidden;
  font-size: 13px;
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-tree-empty {
  padding: 24px 14px;
  color: var(--ym-ink-muted);
  font-size: 12.5px;
  text-align: center;
}

.ym-preview-box {
  padding: 9px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 9px;
  background: var(--ym-surface-2);
  font-size: 11.5px;
}

.ym-preview-line {
  display: flex;
  align-items: center;
  gap: 6px;
  overflow: hidden;
}

.ym-preview-arrow {
  color: var(--ym-primary);
}

.ym-preview-dest {
  overflow: hidden;
  color: var(--ym-ink-secondary);
  text-overflow: ellipsis;
  white-space: nowrap;
}

@media (max-width: 600px) {
  .ym-picker-controls {
    grid-template-columns: 1fr;
  }
}
</style>

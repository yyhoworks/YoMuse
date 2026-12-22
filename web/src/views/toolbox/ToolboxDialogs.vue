<script setup lang="ts">
import type {
  DownloaderClientInfo,
  ToolboxDialogKind,
  TrackerReplaceReport,
  TrackerReplaceRequestPayload,
} from './toolboxTypes'

const props = defineProps<{
  activeDialog: ToolboxDialogKind
  busy: boolean
  busyAction: string
  clients: DownloaderClientInfo[]
  report: TrackerReplaceReport | null
}>()

const emit = defineEmits<{
  'close': []
  'run-tracker-replace': [payload: TrackerReplaceRequestPayload]
  'clear-report': []
}>()

const targetDownloader = ref('all')
const inputMode = ref<'single' | 'multi'>('single')
const trackerOrig = ref('')
const trackerNew = ref('')
const rulesText = ref('')

const isOpen = computed(() => props.activeDialog === 'tracker_replace')

const downloaderOptions = computed(() => {
  const opts = [{ title: '全部已启用下载器（QB + TR）', value: 'all' }]
  for (const c of props.clients) {
    const label = c.type === 'transmission' ? 'TR' : 'QB'
    opts.push({ title: `${c.name} (${label})`, value: c.name })
  }
  return opts
})

const canSubmit = computed(() => {
  if (inputMode.value === 'multi') {
    return rulesText.value.trim().length > 0
  }
  return trackerOrig.value.trim().length > 0 && trackerNew.value.trim().length > 0
})

watch(
  () => props.activeDialog,
  dialog => {
    if (dialog === 'tracker_replace') {
      targetDownloader.value = 'all'
      inputMode.value = 'single'
      trackerOrig.value = ''
      trackerNew.value = ''
      rulesText.value = ''
      emit('clear-report')
    }
  },
)

function trigger(dryRun: boolean) {
  if (!canSubmit.value) return
  emit('run-tracker-replace', {
    downloader: targetDownloader.value,
    orig_url: inputMode.value === 'single' ? trackerOrig.value.trim() : '',
    new_url: inputMode.value === 'single' ? trackerNew.value.trim() : '',
    rules_text: inputMode.value === 'multi' ? rulesText.value.trim() : '',
    dry_run: dryRun,
  })
}
</script>

<template>
  <VDialog :model-value="isOpen" max-width="760" scrollable @update:model-value="!$event && emit('close')">
    <VCard class="ym-tool-modal">
      <div class="ym-tool-modal-head">
        <div class="ym-tool-modal-heading">
          <h2 class="ym-tool-modal-title">批量替换 Tracker（QB + TR）</h2>
          <p class="ym-tool-modal-sub">全量扫描 qBittorrent 与 Transmission 种子 Tracker（含暂停、离线及多 Tracker 辅链），支持先模拟预览再执行</p>
        </div>
        <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="emit('close')" />
      </div>

      <div class="ym-tool-modal-body">
        <section class="ym-form-group">
          <div class="ym-group-head">
            <span class="ym-group-title">目标下载器与替换规则</span>
            <div class="ym-mode-pills">
              <VBtn size="x-small" :variant="inputMode === 'single' ? 'tonal' : 'text'" :color="inputMode === 'single' ? 'primary' : 'default'" @click="inputMode = 'single'">
                单条替换
              </VBtn>
              <VBtn size="x-small" :variant="inputMode === 'multi' ? 'tonal' : 'text'" :color="inputMode === 'multi' ? 'primary' : 'default'" @click="inputMode = 'multi'">
                多行批量（原|新）
              </VBtn>
            </div>
          </div>

          <VSelect
            v-model="targetDownloader"
            :items="downloaderOptions"
            item-title="title"
            item-value="value"
            label="目标下载器"
            density="compact"
            variant="outlined"
            hide-details
          />

          <div v-if="inputMode === 'single'" class="ym-field-grid ym-field-grid--2">
            <VTextField v-model="trackerOrig" label="原 Tracker 域名或关键词" placeholder="例如 old-tracker.example.test" density="compact" variant="outlined" hide-details />
            <VTextField v-model="trackerNew" label="目标 Tracker 域名或关键词" placeholder="例如 new-tracker.example.test" density="compact" variant="outlined" hide-details />
          </div>
          <VTextarea
            v-else
            v-model="rulesText"
            label="批量替换规则（一行一条，格式：原片段|新片段）"
            placeholder="old-a.example.test|new-a.example.test&#10;old-b.example.test|new-b.example.test"
            rows="4"
            density="compact"
            variant="outlined"
            hide-details
          />
        </section>

        <section v-if="report" class="ym-form-group">
          <div class="ym-group-head">
            <span class="ym-group-title">{{ report.dry_run ? '模拟预览结果（未修改任何种子）' : '执行结果摘要' }}</span>
            <span class="ym-group-tip tabular-nums">
              扫描 {{ report.scanned }} · 命中 {{ report.matched }} · 已更新 {{ report.updated }} · 失败 {{ report.failed }}
            </span>
          </div>

          <div v-if="report.errors && report.errors.length > 0" class="ym-err-list">
            <div v-for="(err, i) in report.errors" :key="i" class="ym-err-line">{{ err }}</div>
          </div>

          <div v-if="report.items.length === 0" class="ym-empty-hint">
            未在已选下载器中找到匹配的 Tracker。
          </div>
          <div v-else class="ym-item-list">
            <div v-for="(it, idx) in report.items" :key="`${it.hash}-${idx}`" class="ym-item-row">
              <div class="ym-item-main">
                <div class="ym-item-name">
                  <VChip size="x-small" :color="it.downloader_type === 'transmission' ? 'success' : 'primary'" variant="tonal" class="mr-1">
                    {{ it.downloader }}
                  </VChip>
                  {{ it.name }}
                </div>
                <div class="ym-item-url">{{ it.orig_url }} → {{ it.new_url }}</div>
                <div v-if="it.error" class="ym-err-line">{{ it.error }}</div>
              </div>
              <VChip
                size="x-small"
                :color="it.status === 'updated' ? 'success' : it.status === 'failed' ? 'error' : 'info'"
                variant="tonal"
              >
                {{ it.status === 'updated' ? '已更新' : it.status === 'failed' ? '失败' : '待替换' }}
              </VChip>
            </div>
          </div>
        </section>
      </div>

      <div class="ym-tool-modal-foot">
        <span class="ym-foot-tip">预览中自动对 passkey/token 脱敏显示</span>
        <VSpacer />
        <VBtn size="small" color="default" variant="text" :disabled="busy" @click="emit('close')">关闭</VBtn>
        <VBtn
          size="small"
          color="primary"
          variant="outlined"
          :loading="busyAction === 'tracker_dry'"
          :disabled="busy || !canSubmit"
          @click="trigger(true)"
        >
          模拟预览
        </VBtn>
        <VBtn
          size="small"
          color="primary"
          variant="flat"
          :loading="busyAction === 'tracker_run'"
          :disabled="busy || !canSubmit"
          @click="trigger(false)"
        >
          执行批量替换
        </VBtn>
      </div>
    </VCard>
  </VDialog>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-mode-pills {
  display: flex;
  gap: 4px;
}

.ym-item-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-block-size: 260px;
  overflow-y: auto;
}

.ym-item-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 10px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-surface);
}

.ym-item-main {
  min-inline-size: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.ym-item-name {
  color: var(--ym-ink);
  font-size: 0.8rem;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-item-url {
  color: var(--ym-ink-muted);
  font-family: var(--ym-font-mono, ui-monospace, monospace);
  font-size: 0.7rem;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-err-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.ym-err-line {
  color: var(--ym-danger);
  font-size: 0.74rem;
}

.ym-empty-hint,
.ym-foot-tip {
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}
</style>

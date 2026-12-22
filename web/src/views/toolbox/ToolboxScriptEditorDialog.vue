<script setup lang="ts">
import ScriptCodeTab from './ScriptCodeTab.vue'
import ScriptSimulatorTab from './ScriptSimulatorTab.vue'
import ScriptTemplatesTab from './ScriptTemplatesTab.vue'
import ScriptTriggersTab from './ScriptTriggersTab.vue'
import type { ScriptTemplateItem, SimulateScriptResponse } from './toolboxTypes'

const props = defineProps<{
  modelValue: boolean
  mode: 'create' | 'edit'
  initialTab?: 'templates' | 'code' | 'triggers' | 'sim'
  scriptId: string
  code: string
  loadError?: string
  webhookToken?: string
  templates: ScriptTemplateItem[]
  hiddenBuiltinCount?: number
  templateBusy?: boolean
  templateSaveSeq?: number
  saving: boolean
  testing: boolean
  simulating: boolean
  rotatingWebhook: boolean
  deleting: boolean
  simOutput: SimulateScriptResponse | null
  simError: string
}>()

const emit = defineEmits<{
  'update:modelValue': [open: boolean]
  'save': [payload: { id: string; code: string }]
  'test': [payload: { id: string; code: string }]
  'simulate': [payload: { id: string; code: string; mode: 'run' | 'event' | 'webhook'; event_name: string; payload: unknown; dry_run: boolean }]
  'rotate-webhook': [id: string]
  'copy-webhook': [url: string]
  'delete': [id: string]
  'save-template': [payload: { id?: string; name: string; category: string; description: string; code: string }]
  'delete-template': [id: string]
  'restore-templates': []
  'copy-ai-prompt': []
}>()

const dialogOpen = computed({
  get: () => props.modelValue,
  set: (v: boolean) => emit('update:modelValue', v),
})

const activeTab = ref<'templates' | 'code' | 'triggers' | 'sim'>('templates')
const draftId = ref('')
const draftCode = ref('')
const confirmingDelete = ref(false)
const uploadError = ref('')

watch(
  () => [props.modelValue, props.scriptId, props.code, props.mode, props.initialTab] as const,
  ([open]) => {
    if (!open) {
      confirmingDelete.value = false
      uploadError.value = ''
      return
    }
    draftId.value = props.scriptId
    draftCode.value = props.code
    confirmingDelete.value = false
    uploadError.value = ''
    activeTab.value = props.initialTab || (props.mode === 'create' ? 'templates' : 'code')
  },
  { immediate: true },
)

function extractStringArray(src: string, key: string): string[] {
  const re = new RegExp(`\\b${key}\\s*:\\s*\\[([^\\]]*)\\]`)
  const m = re.exec(src)
  if (!m) return []
  return [...m[1].matchAll(/['"]([a-z0-9_.-]+)['"]/gi)].map(x => x[1].toLowerCase())
}

const parsedEvents = computed(() => extractStringArray(draftCode.value, 'events'))
const parsedPermissions = computed(() => extractStringArray(draftCode.value, 'permissions'))
const parsedWebhook = computed(
  () => /\bwebhook\s*:\s*true\b/.test(draftCode.value) || /\bexports\.onWebhook\s*=/.test(draftCode.value),
)
const parsedHasRun = computed(() => /\bexports\.run\s*=/.test(draftCode.value))

const triggerBadgeText = computed(() => {
  if (/\bexports\.view\s*=/.test(draftCode.value)) return '声明式面板'
  if (parsedEvents.value.length > 0) return `事件: ${parsedEvents.value.join(', ')}`
  if (parsedWebhook.value) return 'Webhook 入口'
  if (/\bschedule\s*:\s*['"][^'"]+['"]/.test(draftCode.value)) return 'Cron 定时'
  return '按需执行'
})

function isHighRiskPerm(perm: string): boolean {
  return perm === 'downloader.delete' || perm === 'fs.delete'
}

function handleApplyTemplate(tpl: ScriptTemplateItem) {
  if (props.mode === 'create') {
    draftId.value = tpl.id
  }
  draftCode.value = tpl.code
  uploadError.value = ''
  activeTab.value = 'code'
}

function handleStartBlank() {
  if (props.mode === 'create') {
    draftId.value = ''
  }
  if (!draftCode.value.trim()) {
    draftCode.value = "exports.meta = {\n  id: 'my_script',\n  name: '我的脚本工具',\n  description: '',\n  permissions: [],\n}\n\nexports.schema = []\n\nexports.run = function (ctx) {\n  return { summary: '执行完成' }\n}\n"
  }
  activeTab.value = 'code'
}

function handleImportFromTemplates(payload: { id: string; code: string }) {
  if (props.mode === 'create' && payload.id) {
    draftId.value = payload.id
  }
  draftCode.value = payload.code
  activeTab.value = 'code'
}

function handleDeleteClick() {
  if (!confirmingDelete.value) {
    confirmingDelete.value = true
    return
  }
  emit('delete', props.scriptId)
}

function onSimulateRun(req: { mode: 'run' | 'event' | 'webhook'; event_name: string; payload: unknown; dry_run: boolean }) {
  emit('simulate', {
    id: draftId.value.trim(),
    code: draftCode.value,
    ...req,
  })
}
</script>

<template>
  <VDialog v-model="dialogOpen" max-width="980" scrollable>
    <VCard class="ym-tool-modal">
      <div class="ym-tool-modal-head">
        <div class="ym-tool-modal-heading">
          <div class="ym-ed-title-row">
            <h3 class="ym-tool-modal-title">
              {{ mode === 'create' ? '新增脚本工具' : `编辑脚本工具 · ${scriptId}` }}
            </h3>
            <VChip size="x-small" color="success" variant="tonal" class="ym-mono">
              {{ triggerBadgeText }}
            </VChip>
            <VChip
              v-for="perm in parsedPermissions"
              :key="perm"
              size="x-small"
              :color="isHighRiskPerm(perm) ? 'error' : 'warning'"
              variant="tonal"
              class="ym-mono"
            >
              {{ isHighRiskPerm(perm) ? `高危: ${perm}` : `权限: ${perm}` }}
            </VChip>
          </div>
          <p class="ym-tool-modal-sub">
            单文件 <span class="ym-mono">.js</span> 热加载运行（零 Python/Node 依赖），保存落盘至 <span class="ym-mono">/data/tools/&lt;id&gt;.js</span>，支持定时、事件、Webhook 与声明式面板。
          </p>
        </div>
        <VBtn icon="mdi-close" size="small" variant="text" aria-label="关闭弹窗" @click="dialogOpen = false" />
      </div>

      <VCardText class="ym-tool-modal-body">
        <div class="ym-ed-tabs-bar">
          <nav class="ym-segmented" role="tablist" aria-label="脚本编辑器视图">
            <button type="button" class="ym-seg-btn" :class="{ 'is-active': activeTab === 'templates' }" @click="activeTab = 'templates'">
              模板库 <span class="ym-seg-count tabular-nums">{{ templates.length }}</span>
            </button>
            <button type="button" class="ym-seg-btn" :class="{ 'is-active': activeTab === 'code' }" @click="activeTab = 'code'">
              代码与接口
            </button>
            <button type="button" class="ym-seg-btn" :class="{ 'is-active': activeTab === 'triggers' }" @click="activeTab = 'triggers'">
              触发器与安全权限
            </button>
            <button type="button" class="ym-seg-btn" :class="{ 'is-active': activeTab === 'sim' }" @click="activeTab = 'sim'">
              事件 / Webhook 模拟试跑
            </button>
          </nav>
          <span class="ym-quota-pill tabular-nums">
            配额：HTTP ≤ {{ parsedPermissions.includes('http.extended') ? 200 : 30 }} 次 · KV ≤ 1 MB
          </span>
        </div>

        <VAlert v-if="loadError" type="error" variant="tonal" density="compact">
          上次加载报错：{{ loadError }}
        </VAlert>

        <VAlert v-if="uploadError" type="warning" variant="tonal" density="compact" closable @click:close="uploadError = ''">
          {{ uploadError }}
        </VAlert>

        <ScriptTemplatesTab
          v-show="activeTab === 'templates'"
          :templates="templates"
          :selected-id="draftId"
          :hidden-builtin-count="hiddenBuiltinCount ?? 0"
          :busy="Boolean(templateBusy)"
          :save-seq="templateSaveSeq"
          @apply="handleApplyTemplate"
          @blank="handleStartBlank"
          @import-code="handleImportFromTemplates"
          @upload-error="uploadError = $event"
          @copy-ai-prompt="emit('copy-ai-prompt')"
          @save-template="emit('save-template', $event)"
          @delete-template="emit('delete-template', $event)"
          @restore-templates="emit('restore-templates')"
        />

        <ScriptCodeTab
          v-show="activeTab === 'code'"
          :mode="mode"
          :draft-id="draftId"
          :draft-code="draftCode"
          :template-busy="Boolean(templateBusy)"
          :save-seq="templateSaveSeq"
          @update:draft-id="draftId = $event"
          @update:draft-code="draftCode = $event"
          @upload-error="uploadError = $event"
          @copy-ai-prompt="emit('copy-ai-prompt')"
          @save-template="emit('save-template', $event)"
        />

        <ScriptTriggersTab
          v-show="activeTab === 'triggers'"
          :mode="mode"
          :script-id="draftId || scriptId"
          :parsed-events="parsedEvents"
          :parsed-permissions="parsedPermissions"
          :parsed-webhook="parsedWebhook"
          :webhook-token="webhookToken || ''"
          :rotating-webhook="rotatingWebhook"
          @copy-webhook="emit('copy-webhook', $event)"
          @rotate-webhook="emit('rotate-webhook', scriptId)"
        />

        <ScriptSimulatorTab
          v-show="activeTab === 'sim'"
          :simulating="simulating"
          :disabled="saving || deleting || !draftCode.trim()"
          :parsed-events="parsedEvents"
          :parsed-webhook="parsedWebhook"
          :has-run="parsedHasRun"
          :last-output="simOutput"
          :last-error="simError"
          @run="onSimulateRun"
        />
      </VCardText>

      <div class="ym-tool-modal-foot">
        <VBtn
          v-if="mode === 'edit'"
          color="error"
          :variant="confirmingDelete ? 'flat' : 'tonal'"
          prepend-icon="mdi-delete-outline"
          :loading="deleting"
          :disabled="saving || testing || simulating"
          @click="handleDeleteClick"
        >
          {{ confirmingDelete ? '确认永久删除？' : '删除脚本' }}
        </VBtn>
        <VSpacer />
        <VBtn
          v-if="activeTab !== 'sim'"
          variant="outlined"
          prepend-icon="mdi-play-outline"
          :disabled="saving || deleting || !draftCode.trim()"
          @click="activeTab = 'sim'"
        >
          进入模拟试跑
        </VBtn>
        <VBtn variant="text" @click="dialogOpen = false">取消</VBtn>
        <VBtn
          color="primary"
          variant="flat"
          prepend-icon="mdi-content-save-outline"
          :loading="saving"
          :disabled="testing || simulating || deleting || !draftCode.trim()"
          @click="emit('save', { id: draftId.trim(), code: draftCode })"
        >
          保存并热加载
        </VBtn>
      </div>
    </VCard>
  </VDialog>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-mono {
  font-family: var(--ym-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
}

.ym-ed-title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.ym-ed-tabs-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.ym-segmented {
  display: inline-flex;
  flex-wrap: wrap;
  padding: 3px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-ctrl, 10px);
  background: var(--ym-bg-subtle);
}

.ym-seg-btn {
  padding: 6px 13px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--ym-ink-muted);
  cursor: pointer;
  font-size: 0.785rem;
  font-weight: 600;
  transition: background-color 150ms var(--ym-ease, ease), color 150ms var(--ym-ease, ease);

  &:hover {
    color: var(--ym-ink);
  }

  &.is-active {
    background: var(--ym-surface-2);
    color: var(--ym-ink);
  }
}

.ym-seg-count {
  display: inline-block;
  margin-inline-start: 4px;
  padding: 0 6px;
  border-radius: 999px;
  background: var(--ym-primary-soft);
  color: var(--ym-primary);
  font-family: var(--ym-mono, ui-monospace, monospace);
  font-size: 0.7rem;
}

.ym-quota-pill {
  padding: 4px 10px;
  border: 1px solid var(--ym-border);
  border-radius: 999px;
  background: var(--ym-bg-subtle);
  color: var(--ym-ink-muted);
  font-size: 0.725rem;
}
</style>

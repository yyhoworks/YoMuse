<script setup lang="ts">
import type { ScriptTemplateItem } from './toolboxTypes'

const props = defineProps<{
  templates: ScriptTemplateItem[]
  selectedId: string
  hiddenBuiltinCount: number
  busy: boolean
  saveSeq?: number
}>()

const emit = defineEmits<{
  'apply': [tpl: ScriptTemplateItem]
  'blank': []
  'import-code': [payload: { id: string; code: string }]
  'upload-error': [msg: string]
  'copy-ai-prompt': []
  'save-template': [payload: { id?: string; name: string; category: string; description: string; code: string }]
  'delete-template': [id: string]
  'restore-templates': []
}>()

const CATEGORY_OPTIONS = ['我的模板', '下载与做种', '媒体与追剧', '网盘与通知', '声明式面板'] as const

const activeCategory = ref<string>('全部')
const searchKw = ref('')
const confirmDeleteId = ref<string | null>(null)
const showCreateForm = ref(false)
const editingId = ref<string | undefined>(undefined)
const formName = ref('')
const formCategory = ref<string>('我的模板')
const formDesc = ref('')
const formCode = ref('')
const fileInputRef = ref<HTMLInputElement | null>(null)

const customCount = computed(() => props.templates.filter(t => !t.builtin).length)

const categoryTabs = computed(() => {
  const base = ['全部', '我的模板', '下载与做种', '媒体与追剧', '网盘与通知', '声明式面板']
  return base.map(cat => {
    const count = cat === '全部'
      ? props.templates.length
      : cat === '我的模板'
        ? customCount.value
        : props.templates.filter(t => t.category === cat).length
    return { id: cat, count }
  })
})

const filteredTemplates = computed(() => {
  const kw = (searchKw.value ?? '').trim().toLowerCase()
  return props.templates.filter(t => {
    if (activeCategory.value === '我的模板') {
      if (t.builtin) return false
    } else if (activeCategory.value !== '全部' && t.category !== activeCategory.value) {
      return false
    }
    if (!kw) return true
    return `${t.name} ${t.description} ${t.category} ${t.trigger ?? ''} ${t.id}`.toLowerCase().includes(kw)
  })
})

function toggleCreateForm() {
  showCreateForm.value = !showCreateForm.value
  editingId.value = undefined
  if (showCreateForm.value) {
    formName.value = ''
    formCategory.value = '我的模板'
    formDesc.value = ''
    formCode.value = ''
  }
}

function openEditCustom(tpl: ScriptTemplateItem) {
  editingId.value = tpl.id
  formName.value = tpl.name
  formCategory.value = tpl.category || '我的模板'
  formDesc.value = tpl.description
  formCode.value = tpl.code
  showCreateForm.value = true
}

function fillScaffold() {
  const title = formName.value.trim() || '我的自定义脚本'
  formCode.value = [
    'exports.meta = {',
    `  id: 'my_script',`,
    `  name: '${title.replace(/'/g, "\\'")}',`,
    `  description: '${(formDesc.value.trim() || title).replace(/'/g, "\\'")}',`,
    `  schedule: '',`,
    '  permissions: [],',
    '}',
    '',
    'exports.schema = []',
    '',
    'exports.run = function (ctx) {',
    "  return { summary: '执行完成' }",
    '}',
  ].join('\n')
}

watch(
  () => props.saveSeq,
  () => {
    showCreateForm.value = false
    editingId.value = undefined
  },
)

function submitTemplateForm() {
  const name = formName.value.trim()
  const code = formCode.value.trim()
  if (!name || !code) {
    emit('upload-error', '请填写模板名称和脚本代码')
    return
  }
  emit('upload-error', '')
  emit('save-template', {
    id: editingId.value,
    name,
    category: formCategory.value || '我的模板',
    description: formDesc.value.trim() || '用户自定义脚本模板',
    code: formCode.value,
  })
}

function handleDeleteClick(id: string) {
  if (confirmDeleteId.value !== id) {
    confirmDeleteId.value = id
    return
  }
  confirmDeleteId.value = null
  emit('delete-template', id)
}

function triggerFilePick() {
  fileInputRef.value?.click()
}

async function handleFileSelected(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (file.size > 256 * 1024) {
    emit('upload-error', '脚本文件不能超过 256 KB')
    return
  }
  const text = await file.text()
  const m = /\bid\s*:\s*['"]([a-z0-9][a-z0-9_-]{1,47})['"]/.exec(text)
  const fallback = file.name.replace(/\.js$/i, '').toLowerCase().replace(/[^a-z0-9_-]+/g, '_')
  const id = m?.[1] || (/^[a-z0-9][a-z0-9_-]{1,47}$/.test(fallback) ? fallback : '')
  emit('upload-error', '')
  emit('import-code', { id, code: text })
}

function triggerBadgeColor(tpl: ScriptTemplateItem): string {
  const tr = tpl.trigger || ''
  if (tr.includes('事件')) return 'success'
  if (tr === '按需') return 'warning'
  return 'primary'
}

function cardAccentClass(tpl: ScriptTemplateItem): string {
  if (tpl.high_risk) return 'is-danger'
  if (tpl.category === '媒体与追剧') return 'is-emerald'
  if (tpl.category === '网盘与通知') return 'is-slate'
  return 'is-primary'
}
</script>

<template>
  <div class="ym-tpl-tab">
    <div class="ym-tpl-top-row">
      <div class="ym-cat-bar" role="tablist" aria-label="模板分类筛选">
        <button
          v-for="cat in categoryTabs"
          :key="cat.id"
          type="button"
          class="ym-cat-chip tabular-nums"
          :class="{ 'is-active': activeCategory === cat.id }"
          @click="activeCategory = cat.id; confirmDeleteId = null"
        >
          {{ cat.id }} ({{ cat.count }})
        </button>
      </div>
      <VBtn
        size="small"
        color="primary"
        :variant="showCreateForm ? 'tonal' : 'flat'"
        prepend-icon="mdi-plus"
        :disabled="busy"
        @click="toggleCreateForm"
      >
        {{ showCreateForm ? '收起新建' : '新建模板' }}
      </VBtn>
    </div>

    <div class="ym-tpl-actions-bar">
      <VTextField
        v-model="searchKw"
        placeholder="搜索模板名称、分类或用途..."
        density="compact"
        variant="outlined"
        prepend-inner-icon="mdi-magnify"
        hide-details
        clearable
        class="ym-tpl-search"
      />
      <div class="ym-tpl-quick-btns">
        <VBtn
          v-if="hiddenBuiltinCount > 0"
          size="x-small"
          color="primary"
          variant="tonal"
          :loading="busy"
          @click="emit('restore-templates')"
        >
          恢复已删内置 ({{ hiddenBuiltinCount }})
        </VBtn>
        <VBtn size="x-small" variant="outlined" prepend-icon="mdi-content-copy" @click="emit('copy-ai-prompt')">
          AI 提示词
        </VBtn>
        <VBtn size="x-small" variant="outlined" prepend-icon="mdi-upload" @click="triggerFilePick">
          导入 .JS
        </VBtn>
        <VBtn size="x-small" variant="outlined" prepend-icon="mdi-file-code-outline" @click="emit('blank')">
          空白开始
        </VBtn>
        <input ref="fileInputRef" type="file" accept=".js,text/javascript,application/javascript" class="d-none" @change="handleFileSelected">
      </div>
    </div>

    <section v-if="showCreateForm" class="ym-create-panel">
      <div class="ym-create-head">
        <strong>{{ editingId ? '编辑自定义模板' : '新建并保存到模板库' }}</strong>
        <div class="ym-create-head-ops">
          <VBtn size="x-small" variant="tonal" color="primary" @click="fillScaffold">
            填充基础脚手架
          </VBtn>
          <VBtn size="x-small" variant="text" @click="showCreateForm = false; editingId = undefined">
            取消
          </VBtn>
        </div>
      </div>

      <div class="ym-create-fields">
        <VTextField v-model="formName" label="模板名称" placeholder="例如：每晚分享率打标" density="compact" variant="outlined" hide-details />
        <VSelect v-model="formCategory" :items="[...CATEGORY_OPTIONS]" label="所属分类" density="compact" variant="outlined" hide-details />
        <VTextField v-model="formDesc" label="一句话简介" placeholder="简述触发时机与用途" density="compact" variant="outlined" hide-details />
      </div>

      <textarea
        v-model="formCode"
        class="ym-create-code ym-mono"
        spellcheck="false"
        placeholder="粘贴单文件 .js 代码，或点击右上角「填充基础脚手架」"
      />

      <div class="ym-create-foot">
        <VBtn size="small" color="primary" variant="flat" :loading="busy" @click="submitTemplateForm">
          {{ editingId ? '更新模板' : '保存到模板库' }}
        </VBtn>
      </div>
    </section>

    <div v-if="filteredTemplates.length === 0" class="ym-tpl-empty">
      当前分类下暂无模板，可点击右上角「新建模板」或切回「全部」。
    </div>

    <div v-else class="ym-tpl-grid">
      <div
        v-for="tpl in filteredTemplates"
        :key="tpl.id"
        class="ym-tpl-card"
        :class="[cardAccentClass(tpl), { 'is-active': selectedId === tpl.id }]"
        @click="emit('apply', tpl)"
      >
        <div class="ym-tpl-head">
          <strong :title="tpl.name">{{ tpl.name }}</strong>
          <div class="ym-tpl-badges">
            <VChip v-if="!tpl.builtin" size="x-small" color="primary" variant="tonal">
              自定义
            </VChip>
            <VChip v-if="tpl.high_risk" size="x-small" color="error" variant="tonal">
              高危
            </VChip>
            <VChip size="x-small" :color="triggerBadgeColor(tpl)" variant="tonal">
              {{ tpl.trigger || '按需' }}
            </VChip>
          </div>
        </div>
        <p class="ym-tpl-desc" :title="tpl.description">
          {{ tpl.description }}
        </p>
        <div class="ym-tpl-foot">
          <span class="ym-tpl-cat">{{ tpl.category }}</span>
          <div class="ym-tpl-ops">
            <button
              v-if="!tpl.builtin"
              type="button"
              class="ym-op-link"
              @click.stop="openEditCustom(tpl)"
            >
              编辑
            </button>
            <button
              type="button"
              class="ym-op-link ym-op-link--del"
              :class="{ 'is-confirming': confirmDeleteId === tpl.id }"
              :disabled="busy"
              @click.stop="handleDeleteClick(tpl.id)"
            >
              {{ confirmDeleteId === tpl.id ? (tpl.builtin ? '确认移除?' : '确认删除?') : '删除' }}
            </button>
            <button
              type="button"
              class="ym-op-link ym-op-link--use"
              @click.stop="emit('apply', tpl)"
            >
              使用 →
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped lang="scss">
.ym-mono {
  font-family: var(--ym-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
}

.ym-tpl-tab {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.ym-tpl-top-row,
.ym-tpl-actions-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.ym-tpl-actions-bar {
  padding-bottom: 10px;
  border-bottom: 1px solid var(--ym-border);
}

.ym-cat-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.ym-cat-chip {
  padding: 4px 11px;
  border: 1px solid var(--ym-border);
  border-radius: 999px;
  background: var(--ym-bg-subtle);
  color: var(--ym-ink-muted);
  cursor: pointer;
  font-size: 0.75rem;
  font-weight: 600;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ym-border-strong);
    color: var(--ym-ink);
  }

  &.is-active {
    border-color: var(--mp-primary-border, var(--ym-primary));
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
  }
}

.ym-tpl-search {
  flex: 1 1 220px;
  max-inline-size: 280px;
}

.ym-tpl-quick-btns {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.ym-create-panel {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 14px;
  border: 1px solid var(--mp-primary-border, var(--ym-primary));
  border-radius: 13px;
  background: var(--ym-bg-subtle);
}

.ym-create-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;

  strong {
    color: var(--ym-ink);
    font-size: 0.84rem;
  }
}

.ym-create-head-ops {
  display: flex;
  align-items: center;
  gap: 6px;
}

.ym-create-fields {
  display: grid;
  grid-template-columns: 1.2fr 0.9fr 1.4fr;
  gap: 8px;
}

.ym-create-code {
  inline-size: 100%;
  min-block-size: 112px;
  padding: 9px 11px;
  border: 1px solid var(--ym-border-strong);
  border-radius: 9px;
  background: var(--ym-bg);
  color: var(--ym-ink);
  font-size: 0.76rem;
  line-height: 1.5;
  outline: none;
  resize: vertical;
}

.ym-create-foot {
  display: flex;
  justify-content: flex-end;
}

.ym-tpl-empty {
  padding: 32px 16px;
  color: var(--ym-ink-muted);
  font-size: 0.8125rem;
  text-align: center;
}

.ym-tpl-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.ym-tpl-card {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 6px;
  overflow: hidden;
  padding: 12px 13px 10px 16px;
  border: 1px solid var(--ym-border);
  border-radius: 13px;
  background: var(--ym-bg-subtle);
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease;

  &::before {
    position: absolute;
    inset-block: 11px;
    inset-inline-start: 0;
    inline-size: 3px;
    border-radius: 0 3px 3px 0;
    background: var(--ym-primary);
    content: '';
    opacity: 0.72;
  }

  &.is-emerald::before {
    background: var(--ym-success);
  }

  &.is-danger::before {
    background: var(--ym-danger);
  }

  &.is-slate::before {
    background: var(--ym-ink-muted);
  }

  &:hover {
    border-color: var(--ym-border-strong);
    background: var(--ym-surface-2);
  }

  &.is-active {
    border-color: var(--ym-primary);
    background: var(--ym-primary-soft);
  }
}

.ym-tpl-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;

  strong {
    overflow: hidden;
    color: var(--ym-ink);
    font-size: 0.84rem;
    font-weight: 660;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.ym-tpl-badges {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  gap: 4px;
}

.ym-tpl-desc {
  overflow: hidden;
  margin: 0;
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
  line-height: 1.4;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-tpl-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-top: 6px;
  border-top: 1px solid var(--ym-border);
  font-size: 0.72rem;
}

.ym-tpl-cat {
  color: var(--ym-ink-muted);
}

.ym-tpl-ops {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.ym-op-link {
  padding: 2px 7px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--ym-ink-muted);
  cursor: pointer;
  font-size: 0.72rem;
  font-weight: 600;
  transition: background-color 120ms ease, color 120ms ease;

  &:hover {
    background: var(--ym-surface-hover, var(--ym-surface-2));
    color: var(--ym-ink);
  }

  &--del:hover {
    background: var(--ym-danger-soft);
    color: var(--ym-danger);
  }

  &--del.is-confirming {
    background: var(--ym-danger);
    color: var(--ym-ink);
  }

  &--use {
    color: var(--ym-primary);

    &:hover {
      background: var(--ym-primary-soft);
      color: var(--ym-primary);
    }
  }
}

@media (max-width: 760px) {
  .ym-tpl-grid,
  .ym-create-fields {
    grid-template-columns: 1fr;
  }

  .ym-tpl-search {
    max-inline-size: none;
  }
}
</style>

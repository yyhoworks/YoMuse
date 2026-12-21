<script setup lang="ts">
import type { ScriptTemplateItem } from './toolboxTypes'

const props = defineProps<{
  modelValue: boolean
  mode: 'create' | 'edit'
  scriptId: string
  code: string
  loadError?: string
  templates: ScriptTemplateItem[]
  saving: boolean
  testing: boolean
  deleting: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  save: [payload: { id: string; code: string }]
  test: [payload: { id: string; code: string }]
  delete: [id: string]
}>()

const dialogOpen = computed({
  get: () => props.modelValue,
  set: (v: boolean) => emit('update:modelValue', v),
})

const draftId = ref('')
const draftCode = ref('')
const showApiRef = ref(false)
const confirmingDelete = ref(false)
const fileInputRef = ref<HTMLInputElement | null>(null)
const uploadError = ref('')

watch(
  () => [props.modelValue, props.mode, props.scriptId, props.code] as const,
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
  },
  { immediate: true },
)

const lineCount = computed(() => (draftCode.value ? draftCode.value.split(/\r?\n/).length : 0))
const byteSize = computed(() => new Blob([draftCode.value]).size)
const sizeText = computed(() => (byteSize.value >= 1024 ? `${(byteSize.value / 1024).toFixed(1)} KB` : `${byteSize.value} B`))

function applyTemplate(tpl: ScriptTemplateItem) {
  if (props.mode === 'create') {
    draftId.value = tpl.id
  }
  draftCode.value = tpl.code
  uploadError.value = ''
}

function triggerFilePick() {
  fileInputRef.value?.click()
}

function extractMetaIdFromCode(src: string): string {
  const m = src.match(/\bid\s*:\s*['"]([a-z0-9][a-z0-9_-]{1,47})['"]/)
  return m ? m[1] : ''
}

async function handleFileSelected(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (file.size > 256 * 1024) {
    uploadError.value = '脚本文件不能超过 256KB'
    return
  }
  const content = await file.text()
  draftCode.value = content
  if (props.mode === 'create') {
    const metaId = extractMetaIdFromCode(content)
    const stem = file.name.replace(/\.js$/i, '').toLowerCase().replace(/[^a-z0-9_-]+/g, '_')
    draftId.value = metaId || (stem.length >= 2 ? stem.slice(0, 48) : '')
  }
  uploadError.value = ''
}

function handleTabIndent(e: KeyboardEvent) {
  // Preserve native Shift+Tab focus navigation out of the editor (no keyboard trap).
  if (e.key !== 'Tab' || e.shiftKey) return
  e.preventDefault()
  const el = e.target as HTMLTextAreaElement
  const start = el.selectionStart
  const end = el.selectionEnd
  const val = draftCode.value
  if (start === end) {
    draftCode.value = `${val.slice(0, start)}  ${val.slice(end)}`
    void nextTick(() => {
      el.selectionStart = start + 2
      el.selectionEnd = start + 2
    })
    return
  }
  const lineStart = val.lastIndexOf('\n', start - 1) + 1
  const block = val.slice(lineStart, end)
  const indented = block.replace(/^/gm, '  ')
  const addedLines = indented.length - block.length
  draftCode.value = `${val.slice(0, lineStart)}${indented}${val.slice(end)}`
  void nextTick(() => {
    el.selectionStart = start + 2
    el.selectionEnd = end + addedLines
  })
}

function handleDeleteClick() {
  if (!confirmingDelete.value) {
    confirmingDelete.value = true
    return
  }
  emit('delete', props.scriptId)
}
</script>

<template>
  <VDialog v-model="dialogOpen" max-width="880" scrollable>
    <VCard class="ym-tool-modal">
      <div class="ym-tool-modal-head">
        <div class="ym-tool-modal-heading">
          <h3 class="ym-tool-modal-title">
            {{ mode === 'create' ? '新增脚本工具（单文件 .js 沙箱）' : `编辑脚本工具 · ${scriptId}` }}
          </h3>
          <p class="ym-tool-modal-sub">
            纯 Go 沙箱隔离运行（零 Python/Node 依赖），保存即落盘至 <span class="ym-mono">/data/tools/&lt;id&gt;.js</span>，也可直接放文件进目录热加载。
          </p>
        </div>
        <VBtn icon="mdi-close" size="small" variant="text" aria-label="关闭弹窗" @click="dialogOpen = false" />
      </div>

      <VCardText class="ym-tool-modal-body">
        <VAlert v-if="loadError" type="error" variant="tonal" density="compact">
          上次加载报错：{{ loadError }}
        </VAlert>

        <VAlert v-if="uploadError" type="warning" variant="tonal" density="compact" closable @click:close="uploadError = ''">
          {{ uploadError }}
        </VAlert>

        <div v-if="mode === 'create' && templates.length > 0" class="ym-form-group">
          <div class="ym-group-head">
            <span class="ym-group-title">官方示例模板（点击一键填入）</span>
            <VBtn size="x-small" variant="outlined" prepend-icon="mdi-upload" @click="triggerFilePick">
              导入本地 .js 文件
            </VBtn>
            <input ref="fileInputRef" type="file" accept=".js,text/javascript,application/javascript" class="d-none" @change="handleFileSelected">
          </div>
          <div class="ym-tpl-grid">
            <button
              v-for="tpl in templates"
              :key="tpl.id"
              type="button"
              class="ym-tpl-card"
              :class="{ 'is-active': draftId === tpl.id }"
              @click="applyTemplate(tpl)"
            >
              <div class="ym-tpl-head">
                <strong>{{ tpl.name }}</strong>
                <span>{{ tpl.category }}</span>
              </div>
              <p>{{ tpl.description }}</p>
            </button>
          </div>
        </div>

        <div class="ym-editor-meta-row">
          <VTextField
            v-model="draftId"
            :readonly="mode === 'edit'"
            label="脚本 ID（留空则自动读取 exports.meta.id）"
            placeholder="例如：openlist_refresh"
            hint="2~48 位小写字母、数字、下划线或连字符，对应文件名 /data/tools/<id>.js"
            persistent-hint
            variant="outlined"
            density="compact"
            class="ym-editor-id-field"
          />
          <div class="ym-editor-tools">
            <VBtn
              v-if="mode === 'edit'"
              size="small"
              variant="outlined"
              prepend-icon="mdi-upload"
              @click="triggerFilePick"
            >
              替换 .js
            </VBtn>
            <input
              v-if="mode === 'edit'"
              ref="fileInputRef"
              type="file"
              accept=".js,text/javascript,application/javascript"
              class="d-none"
              @change="handleFileSelected"
            >
            <VBtn
              size="small"
              variant="tonal"
              :prepend-icon="showApiRef ? 'mdi-chevron-up' : 'mdi-book-open-outline'"
              @click="showApiRef = !showApiRef"
            >
              ctx 接口速查
            </VBtn>
          </div>
        </div>

        <div v-if="showApiRef" class="ym-api-ref">
          <div class="ym-api-ref-grid">
            <div><code>ctx.config</code><span>自动表单持久化配置（含已解密密钥）</span></div>
            <div><code>ctx.http.get / post / request</code><span>受控 HTTP（限 30 次、2MB、屏蔽云元数据）</span></div>
            <div><code>ctx.notify.send(title, text)</code><span>复用 YoMuse 已配置通知渠道推送消息</span></div>
            <div><code>ctx.qb.listTorrents()</code><span>读取 qBittorrent 队列摘要（脱敏无密码）</span></div>
            <div><code>ctx.subscribes.list()</code><span>读取追剧订阅与缺集统计列表</span></div>
            <div><code>ctx.emby.stats() / get(path)</code><span>读取 Emby 统计或只读相对路径 API</span></div>
            <div><code>ctx.kv.get / set / del</code><span>单脚本隔离轻量状态存储（上限 64KB）</span></div>
            <div><code>ctx.log / warn / error</code><span>写入本次执行回执日志</span></div>
          </div>
        </div>

        <div class="ym-code-box">
          <div class="ym-code-head">
            <span class="ym-mono">exports.meta / exports.schema / exports.run(ctx)</span>
            <span class="ym-code-stat tabular-nums">{{ lineCount }} 行 · {{ sizeText }} / 256 KB</span>
          </div>
          <textarea
            v-model="draftCode"
            class="ym-code-area ym-mono"
            spellcheck="false"
            placeholder="exports.meta = { id: 'my_tool', name: '我的脚本工具' }&#10;exports.schema = []&#10;exports.run = function (ctx) {&#10;  return { summary: '执行完成' }&#10;}"
            @keydown="handleTabIndent"
          />
        </div>
      </VCardText>

      <div class="ym-tool-modal-foot">
        <VBtn
          v-if="mode === 'edit'"
          color="error"
          :variant="confirmingDelete ? 'flat' : 'tonal'"
          prepend-icon="mdi-delete-outline"
          :loading="deleting"
          :disabled="saving || testing"
          @click="handleDeleteClick"
        >
          {{ confirmingDelete ? '确认永久删除？' : '删除脚本' }}
        </VBtn>
        <VSpacer />
        <VBtn
          variant="outlined"
          prepend-icon="mdi-play-outline"
          :loading="testing"
          :disabled="saving || deleting || !draftCode.trim()"
          @click="emit('test', { id: draftId.trim(), code: draftCode })"
        >
          试跑一次
        </VBtn>
        <VBtn variant="text" @click="dialogOpen = false">取消</VBtn>
        <VBtn
          color="primary"
          variant="flat"
          prepend-icon="mdi-content-save-outline"
          :loading="saving"
          :disabled="testing || deleting || !draftCode.trim()"
          @click="emit('save', { id: draftId.trim(), code: draftCode })"
        >
          保存并加载
        </VBtn>
      </div>
    </VCard>
  </VDialog>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-tpl-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.ym-tpl-card {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 10px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-surface);
  color: var(--ym-ink);
  font: inherit;
  text-align: left;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease;

  &:hover {
    border-color: var(--ym-primary);
  }

  &.is-active {
    border-color: var(--ym-primary);
    background: var(--ym-primary-soft);
  }

  p {
    margin: 0;
    color: var(--ym-ink-muted);
    font-size: 0.75rem;
    line-height: 1.45;
  }
}

.ym-tpl-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;

  strong {
    color: var(--ym-ink);
    font-size: 0.8125rem;
    font-weight: 680;
  }

  span {
    padding: 1px 6px;
    border-radius: 999px;
    background: var(--ym-surface-2);
    color: var(--ym-ink-muted);
    font-size: 0.6875rem;
    white-space: nowrap;
  }
}

.ym-editor-meta-row {
  display: flex;
  align-items: flex-start;
  gap: 12px;
}

.ym-editor-id-field {
  flex: 1;
}

.ym-editor-tools {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding-top: 3px;
}

.ym-api-ref {
  padding: 12px 14px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-surface-2);
}

.ym-api-ref-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px 14px;
  font-size: 0.75rem;

  > div {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  code {
    color: var(--ym-primary);
    font-weight: 650;
  }

  span {
    color: var(--ym-ink-muted);
  }
}

.ym-code-box {
  display: flex;
  flex-direction: column;
  border: 1px solid var(--ym-border-strong);
  border-radius: 12px;
  background: var(--ym-surface-2);
  overflow: hidden;
  transition: border-color 140ms ease, box-shadow 140ms ease;

  &:focus-within {
    border-color: var(--ym-primary);
    box-shadow: 0 0 0 2px var(--ym-primary-soft);
  }
}

.ym-code-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 12px;
  border-bottom: 1px solid var(--ym-border);
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}

.ym-code-area {
  inline-size: 100%;
  min-block-size: 300px;
  padding: 12px 14px;
  border: 0;
  background: transparent;
  color: var(--ym-ink);
  font-size: 0.8125rem;
  line-height: 1.55;
  resize: vertical;
  outline: none;
}

@media (max-width: 720px) {
  .ym-tpl-grid,
  .ym-api-ref-grid {
    grid-template-columns: 1fr;
  }

  .ym-editor-meta-row {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>

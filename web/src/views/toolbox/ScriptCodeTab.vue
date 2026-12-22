<script setup lang="ts">
const props = defineProps<{
  mode: 'create' | 'edit'
  draftId: string
  draftCode: string
  templateBusy?: boolean
  saveSeq?: number
}>()

const emit = defineEmits<{
  'update:draftId': [val: string]
  'update:draftCode': [val: string]
  'upload-error': [msg: string]
  'copy-ai-prompt': []
  'save-template': [payload: { name: string; category: string; description: string; code: string }]
}>()

const CATEGORY_OPTIONS = ['我的模板', '下载与做种', '媒体与追剧', '网盘与通知', '声明式面板'] as const

const showApiRef = ref(false)
const showSaveAs = ref(false)
const saveAsName = ref('')
const saveAsCategory = ref<string>('我的模板')
const fileInputRef = ref<HTMLInputElement | null>(null)

const lineCount = computed(() => (props.draftCode ? props.draftCode.split(/\r?\n/).length : 0))
const byteSize = computed(() => new Blob([props.draftCode]).size)
const sizeText = computed(() => (byteSize.value >= 1024 ? `${(byteSize.value / 1024).toFixed(1)} KB` : `${byteSize.value} B`))

function triggerFilePick() {
  fileInputRef.value?.click()
}

function extractMetaField(src: string, key: string): string {
  const re = new RegExp(`\\b${key}\\s*:\\s*['"]([^'"]+)['"]`)
  return re.exec(src)?.[1]?.trim() ?? ''
}

function toggleSaveAsTemplate() {
  showSaveAs.value = !showSaveAs.value
  if (showSaveAs.value) {
    saveAsName.value = extractMetaField(props.draftCode, 'name') || props.draftId.trim() || '我的自定义模板'
    saveAsCategory.value = '我的模板'
  }
}

watch(
  () => props.saveSeq,
  () => {
    showSaveAs.value = false
  },
)

function submitSaveAsTemplate() {
  const name = saveAsName.value.trim()
  if (!name || !props.draftCode.trim()) {
    emit('upload-error', '请输入模板名称且当前代码不能为空')
    return
  }
  emit('upload-error', '')
  emit('save-template', {
    name,
    category: saveAsCategory.value || '我的模板',
    description: extractMetaField(props.draftCode, 'description') || '从代码编辑器收藏的自定义模板',
    code: props.draftCode,
  })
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
  emit('update:draftCode', text)
  emit('upload-error', '')
  if (props.mode === 'create') {
    const metaId = extractMetaField(text, 'id')
    const fallback = file.name.replace(/\.js$/i, '').toLowerCase().replace(/[^a-z0-9_-]+/g, '_')
    emit('update:draftId', metaId || (/^[a-z0-9][a-z0-9_-]{1,47}$/.test(fallback) ? fallback : ''))
  }
}

function handleTabIndent(e: KeyboardEvent) {
  if (e.key !== 'Tab' || e.ctrlKey || e.metaKey || e.altKey) return
  const target = e.target as HTMLTextAreaElement
  const start = target.selectionStart
  const end = target.selectionEnd
  if (start === end && !e.shiftKey) return
  e.preventDefault()
  const val = props.draftCode
  const lineStart = val.lastIndexOf('\n', start - 1) + 1
  const block = val.slice(lineStart, end)
  const lines = block.split('\n')
  const updated = e.shiftKey
    ? lines.map(l => (l.startsWith('  ') ? l.slice(2) : l.startsWith('\t') ? l.slice(1) : l))
    : lines.map(l => `  ${l}`)
  const replaced = updated.join('\n')
  emit('update:draftCode', val.slice(0, lineStart) + replaced + val.slice(end))
  void nextTick(() => {
    target.selectionStart = lineStart
    target.selectionEnd = lineStart + replaced.length
  })
}
</script>

<template>
  <div class="ym-ed-stack">
    <div class="ym-editor-meta-row">
      <VTextField
        :model-value="draftId"
        :readonly="mode === 'edit'"
        label="脚本 ID（留空则自动读取 exports.meta.id）"
        placeholder="例如：torrent_classifier"
        hint="2~48 位小写字母、数字、下划线或连字符，对应 /data/tools/<id>.js"
        persistent-hint
        variant="outlined"
        density="compact"
        class="ym-editor-id-field"
        @update:model-value="emit('update:draftId', String($event ?? ''))"
      />
      <div class="ym-editor-tools">
        <VBtn
          size="small"
          color="primary"
          variant="tonal"
          prepend-icon="mdi-bookmark-plus-outline"
          :disabled="!draftCode.trim() || templateBusy"
          @click="toggleSaveAsTemplate"
        >
          {{ showSaveAs ? '取消收藏' : '存为模板' }}
        </VBtn>
        <VBtn
          size="small"
          variant="outlined"
          prepend-icon="mdi-content-copy"
          @click="emit('copy-ai-prompt')"
        >
          AI 提示词
        </VBtn>
        <VBtn
          size="small"
          variant="outlined"
          prepend-icon="mdi-upload"
          @click="triggerFilePick"
        >
          {{ mode === 'edit' ? '替换 .js' : '导入 .js' }}
        </VBtn>
        <input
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
          接口速查 (ctx.*)
        </VBtn>
      </div>
    </div>

    <div v-if="showSaveAs" class="ym-save-tpl-strip">
      <span class="ym-save-tpl-label">收藏当前代码到模板库：</span>
      <VTextField
        v-model="saveAsName"
        placeholder="输入模板名称..."
        density="compact"
        variant="outlined"
        hide-details
        class="ym-save-tpl-name"
      />
      <VSelect
        v-model="saveAsCategory"
        :items="[...CATEGORY_OPTIONS]"
        density="compact"
        variant="outlined"
        hide-details
        class="ym-save-tpl-cat"
      />
      <VBtn size="small" color="primary" variant="flat" :loading="templateBusy" @click="submitSaveAsTemplate">
        确认收藏
      </VBtn>
    </div>

    <div v-if="showApiRef" class="ym-api-ref">
      <div class="ym-api-ref-grid">
        <div><code>exports.onEvent(ev, ctx) / onWebhook(req, ctx)</code><span>监听 download.added / transfer.done / subscribe.completed / emby.webhook 或独立 /hook 入口</span></div>
        <div><code>exports.view(ctx) + onAction(id, payload, ctx)</code><span>返回纯 JSON 渲染零 XSS 声明式统计面板、表格与确认按钮</span></div>
        <div><code>ctx.qb.* / ctx.tr.* / ctx.download.listClients()</code><span>双下载器读写、限速、推种与删种（支持 deleteFiles / respectHR / isHRProtected）</span></div>
        <div><code>ctx.fs.list / stat / readText / writeText / mkdir / rename / link / copy / remove</code><span>完整本地文件与硬链操作（Dry-Run 试跑自动拦截）</span></div>
        <div><code>ctx.subscribes.list / create / update / updateState / delete</code><span>查询、新建、更新规则/洗版、切换状态或删除追剧订阅</span></div>
        <div><code>ctx.emby.stats / get / post / refresh · ctx.tmdb.search / get</code><span>查询/写回 Emby 元数据（API Key 内核代管）或检索 TMDB</span></div>
        <div><code>ctx.sites.list / getTraffic / setEnabled · ctx.transfer.listHistory</code><span>站点非敏感列表/开关/流量统计与整理入库历史</span></div>
        <div><code>ctx.text.pinyin / t2s / s2t · ctx.http / ctx.kv / ctx.notify</code><span>内置中文拼音与繁简转换、HTTP（30/200 次）、1MB KV 与系统通知</span></div>
      </div>
    </div>

    <div class="ym-code-box">
      <div class="ym-code-head">
        <span class="ym-mono">exports.meta · schema · run(ctx) · onEvent · onWebhook · view · onAction</span>
        <span class="ym-code-stat tabular-nums">{{ lineCount }} 行 · {{ sizeText }} / 256 KB</span>
      </div>
      <textarea
        :value="draftCode"
        class="ym-code-area ym-mono"
        spellcheck="false"
        placeholder="exports.meta = { id: 'my_tool', name: '我的脚本工具' }&#10;exports.schema = []&#10;exports.run = function (ctx) {&#10;  return { summary: '执行完成' }&#10;}"
        @input="emit('update:draftCode', ($event.target as HTMLTextAreaElement).value)"
        @keydown="handleTabIndent"
      />
    </div>
  </div>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-mono {
  font-family: var(--ym-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
}

.ym-ed-stack {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.ym-editor-meta-row {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  gap: 10px;
}

.ym-editor-id-field {
  flex: 1 1 260px;
}

.ym-editor-tools {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  padding-top: 2px;
}

.ym-save-tpl-strip {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  padding: 10px 12px;
  border: 1px solid var(--mp-primary-border, var(--ym-primary));
  border-radius: 12px;
  background: var(--ym-bg-subtle);
}

.ym-save-tpl-label {
  color: var(--ym-primary);
  font-size: 0.78rem;
  font-weight: 650;
  white-space: nowrap;
}

.ym-save-tpl-name {
  flex: 1 1 180px;
}

.ym-save-tpl-cat {
  flex: 0 1 150px;
}

.ym-api-ref {
  padding: 12px 14px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-bg-subtle);
}

.ym-api-ref-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px 14px;

  div {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  code {
    color: var(--ym-primary);
    font-family: var(--ym-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
    font-size: 0.75rem;
  }

  span {
    color: var(--ym-ink-muted);
    font-size: 0.72rem;
    line-height: 1.35;
  }
}

.ym-code-box {
  overflow: hidden;
  border: 1px solid var(--ym-border);
  border-radius: 14px;
  background: var(--ym-bg);
}

.ym-code-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 14px;
  border-bottom: 1px solid var(--ym-border);
  background: var(--ym-bg-subtle);
  color: var(--ym-ink-muted);
  font-size: 0.725rem;
}

.ym-code-stat {
  white-space: nowrap;
}

.ym-code-area {
  display: block;
  inline-size: 100%;
  min-block-size: 380px;
  padding: 12px 14px;
  border: none;
  background: transparent;
  color: var(--ym-ink);
  font-size: 0.8125rem;
  line-height: 1.55;
  outline: none;
  resize: vertical;
  tab-size: 2;
}

@media (max-width: 760px) {
  .ym-api-ref-grid {
    grid-template-columns: 1fr;
  }
}
</style>

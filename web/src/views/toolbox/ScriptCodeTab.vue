<script setup lang="ts">
import type { ScriptTemplateItem } from './toolboxTypes'

const props = defineProps<{
  mode: 'create' | 'edit'
  draftId: string
  draftCode: string
  templates: ScriptTemplateItem[]
}>()

const emit = defineEmits<{
  'update:draftId': [val: string]
  'update:draftCode': [val: string]
  'upload-error': [msg: string]
}>()

const showApiRef = ref(false)
const fileInputRef = ref<HTMLInputElement | null>(null)

const lineCount = computed(() => (props.draftCode ? props.draftCode.split(/\r?\n/).length : 0))
const byteSize = computed(() => new Blob([props.draftCode]).size)
const sizeText = computed(() => (byteSize.value >= 1024 ? `${(byteSize.value / 1024).toFixed(1)} KB` : `${byteSize.value} B`))

function applyTemplate(tpl: ScriptTemplateItem) {
  if (props.mode === 'create') {
    emit('update:draftId', tpl.id)
  }
  emit('update:draftCode', tpl.code)
  emit('upload-error', '')
}

function triggerFilePick() {
  fileInputRef.value?.click()
}

function extractMetaIdFromCode(src: string): string {
  const m = /\bid\s*:\s*['"]([a-z0-9][a-z0-9_-]{1,47})['"]/.exec(src)
  return m?.[1] ?? ''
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
    const metaId = extractMetaIdFromCode(text)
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
          ctx v2 速查
        </VBtn>
      </div>
    </div>

    <div v-if="showApiRef" class="ym-api-ref">
      <div class="ym-api-ref-grid">
        <div><code>exports.onEvent(ev, ctx)</code><span>监听 download.added / transfer.done / subscribe.completed / emby.webhook</span></div>
        <div><code>exports.onWebhook(req, ctx)</code><span>注册独立鉴权 /hook 入口，返回 status / body</span></div>
        <div><code>ctx.qb.setCategory / addTags / setLimit</code><span>受控 qB 写入（需权限 qb.write，不含删种）</span></div>
        <div><code>ctx.subscribes.create / updateState</code><span>受控订阅写入（需权限 subscribes.write）</span></div>
        <div><code>ctx.sites.getTraffic() / ctx.transfer.listHistory()</code><span>只读查询站点流量分享率与入库历史</span></div>
        <div><code>ctx.tmdb.search / get · ctx.emby.refresh</code><span>查询 TMDB 中文元数据或触发 Emby 刷新</span></div>
        <div><code>ctx.text.pinyin(s, opts) / t2s / s2t</code><span>Go 内置拼音与繁简转换（替代 pypinyin）</span></div>
        <div><code>ctx.http / ctx.kv (1MB) / ctx.notify</code><span>受控 HTTP（30/200 次）、隔离 KV 与系统通知</span></div>
      </div>
    </div>

    <div class="ym-code-box">
      <div class="ym-code-head">
        <span class="ym-mono">exports.meta · schema · run(ctx) · onEvent(ev, ctx) · onWebhook(req, ctx)</span>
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
  gap: 14px;
}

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
  border-radius: 12px;
  background: var(--ym-surface);
  color: inherit;
  cursor: pointer;
  text-align: left;
  transition: border-color 150ms var(--ym-ease, ease), background-color 150ms var(--ym-ease, ease);

  &:hover {
    border-color: var(--ym-border-strong);
    background: var(--ym-surface-2);
  }

  &.is-active {
    border-color: var(--ym-primary);
    background: var(--ym-primary-soft);
  }

  p {
    margin: 0;
    color: var(--ym-ink-muted);
    font-size: 0.725rem;
    line-height: 1.4;
  }
}

.ym-tpl-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;

  strong {
    color: var(--ym-ink);
    font-size: 0.78125rem;
    font-weight: 650;
  }

  span {
    color: var(--ym-primary);
    font-size: 0.6875rem;
    white-space: nowrap;
  }
}

.ym-editor-meta-row {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  gap: 10px;
}

.ym-editor-id-field {
  flex: 1 1 280px;
}

.ym-editor-tools {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  padding-top: 2px;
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
  min-block-size: 320px;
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
  .ym-tpl-grid,
  .ym-api-ref-grid {
    grid-template-columns: 1fr;
  }
}
</style>

<script setup lang="ts">
import type { RemoteIdentifiersConfig, RemoteIdentifiersResponse } from './toolboxUpgradeTypes'

const props = defineProps<{
  modelValue: boolean
  busy: boolean
  busyAction: string
  data: RemoteIdentifiersResponse
}>()

const emit = defineEmits<{
  'update:modelValue': [val: boolean]
  'save': [cfg: RemoteIdentifiersConfig]
  'sync': [cfg?: RemoteIdentifiersConfig]
}>()

const activeTab = ref<'config' | 'preview'>('config')
const searchKeyword = ref('')
const form = reactive<RemoteIdentifiersConfig>({ ...props.data.config })

watch(
  () => [props.modelValue, props.data.config] as const,
  ([open]) => {
    if (open) {
      Object.assign(form, props.data.config)
    }
  },
  { deep: true },
)

const urlCount = computed(() =>
  form.file_urls
    .split('\n')
    .map(s => s.trim())
    .filter(s => s.startsWith('http://') || s.startsWith('https://')).length,
)

const filteredRemoteWords = computed(() => {
  const kw = searchKeyword.value.trim().toLowerCase()
  const list = props.data.preview.remote_words
  if (!kw) return list.slice(0, 200)
  return list.filter(line => line.toLowerCase().includes(kw)).slice(0, 200)
})

function fillRecommended() {
  if (props.data.recommended_urls.length === 0) return
  form.file_urls = props.data.recommended_urls.join('\n')
}
</script>

<template>
  <VDialog :model-value="modelValue" max-width="860" scrollable @update:model-value="emit('update:modelValue', $event)">
    <VCard class="ym-tool-modal">
      <div class="ym-tool-modal-head">
        <div class="ym-tool-modal-heading">
          <h2 class="ym-tool-modal-title">远程识别词同步工作台</h2>
          <p class="ym-tool-modal-sub">支持 GitHub Raw / JSON 词表索引 / Etherpad 自动导出，按分隔线安全覆盖并实时热加载 Rust WASM 识别核</p>
        </div>
        <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="emit('update:modelValue', false)" />
      </div>

      <div class="ym-wb-tabs">
        <VBtn size="small" :variant="activeTab === 'config' ? 'tonal' : 'text'" :color="activeTab === 'config' ? 'primary' : 'default'" @click="activeTab = 'config'">
          订阅源与同步策略
        </VBtn>
        <VBtn size="small" :variant="activeTab === 'preview' ? 'tonal' : 'text'" :color="activeTab === 'preview' ? 'primary' : 'default'" @click="activeTab = 'preview'">
          词表分区预览（本地 {{ data.preview.local_words.length }} / 远端 {{ data.preview.remote_words.length }}）
        </VBtn>
      </div>

      <div class="ym-tool-modal-body">
        <div class="ym-wb-kpi-grid">
          <div class="ym-wb-kpi">
            <span class="ym-wb-kpi-label">已配远程地址</span>
            <span class="ym-wb-kpi-val tabular-nums">{{ urlCount }}</span>
          </div>
          <div class="ym-wb-kpi">
            <span class="ym-wb-kpi-label">本地手写保留</span>
            <span class="ym-wb-kpi-val tabular-nums">{{ data.preview.local_words.length }}</span>
          </div>
          <div class="ym-wb-kpi">
            <span class="ym-wb-kpi-label">远端托管词条</span>
            <span class="ym-wb-kpi-val ym-wb-kpi-val--success tabular-nums">{{ data.preview.remote_words.length }}</span>
          </div>
          <div class="ym-wb-kpi">
            <span class="ym-wb-kpi-label">WASM 热加载 Key</span>
            <span class="ym-wb-kpi-val ym-wb-kpi-val--mono">{{ data.preview.cache_key || '未预热' }}</span>
          </div>
        </div>

        <template v-if="activeTab === 'config'">
          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">同步策略（对齐 RemoteIdentifiers v2.4.1）</span>
              <span class="ym-group-tip">全部源失败时自动 fail-closed，保留现有识别词不清空</span>
            </div>
            <div class="ym-toggle-list">
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">启用定时远程识别词同步</div>
                  <div class="ym-toggle-desc">按下方 Cron 定时拉取远端词表并热更新识别引擎</div>
                </div>
                <VSwitch v-model="form.enabled" color="primary" hide-details density="compact" />
              </div>
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">过滤空白行</div>
                  <div class="ym-toggle-desc">写入远端词条时自动忽略空行，保留本地注释与分区标记</div>
                </div>
                <VSwitch v-model="form.filter_blank" color="primary" hide-details density="compact" />
              </div>
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">拉取远端词表时使用系统代理</div>
                  <div class="ym-toggle-desc">复用设定中的 PROXY_HOST 访问 GitHub Raw 等海外词表源</div>
                </div>
                <VSwitch v-model="form.use_proxy" color="primary" hide-details density="compact" />
              </div>
            </div>
            <div class="ym-field-grid ym-field-grid--2">
              <VTextField v-model="form.cron" label="定时任务周期（5 位 Cron）" placeholder="30 4 * * *" density="compact" variant="outlined" hide-details />
              <VTextField v-model.number="form.retry_count" label="失败重试次数（1-5）" type="number" min="1" max="5" density="compact" variant="outlined" hide-details />
            </div>
          </section>

          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">远程文件地址（一行一个）</span>
              <VBtn v-if="data.recommended_urls.length > 0" size="x-small" color="primary" variant="outlined" @click="fillRecommended">
                填入推荐共享词表
              </VBtn>
            </div>
            <VTextarea
              v-model="form.file_urls"
              rows="5"
              density="compact"
              variant="outlined"
              hide-details
              placeholder="支持 GitHub raw TXT、.json 词表映射索引（词表名 -> URL）、Etherpad 链接（自动补 /export/txt）"
            />
            <div class="ym-wb-note">
              分区覆盖机制：系统通过 <code class="ym-inline-code">{{ data.preview.marker }}</code> 将本地手写词与远端词隔离；每次同步仅整段替换分隔线之后的远端部分。
            </div>
          </section>

          <section v-if="data.status.sources.length > 0" class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">最近一次拉取源明细</span>
              <span class="ym-group-tip tabular-nums">{{ data.status.last_sync_at || '暂无记录' }}</span>
            </div>
            <div class="ym-source-list">
              <div v-for="(src, idx) in data.status.sources" :key="`${src.url}-${idx}`" class="ym-source-row">
                <div class="ym-source-meta">
                  <span class="ym-source-url">{{ src.name ? `[${src.name}] ` : '' }}{{ src.url }}</span>
                  <span v-if="src.error" class="ym-source-err">{{ src.error }}</span>
                </div>
                <VChip size="x-small" :color="src.ok ? 'success' : 'error'" variant="tonal" class="tabular-nums">
                  {{ src.ok ? `${src.count} 条 · ${src.duration_ms}ms` : '拉取失败' }}
                </VChip>
              </div>
            </div>
          </section>
        </template>

        <template v-else>
          <VTextField v-model="searchKeyword" label="搜索远端识别词预览" density="compact" variant="outlined" hide-details clearable />
          <div class="ym-partition-box">
            <div class="ym-partition-zone">
              <div class="ym-partition-label">本地手写区（{{ data.preview.local_words.length }} 行 · 同步时原样保留）</div>
              <div v-if="data.preview.local_words.length === 0" class="ym-partition-empty">暂无手写本地识别词</div>
              <div v-for="(line, i) in data.preview.local_words.slice(0, 80)" :key="`l-${i}`" class="ym-partition-line">{{ line }}</div>
            </div>
            <div class="ym-partition-divider">{{ data.preview.marker }}</div>
            <div class="ym-partition-zone">
              <div class="ym-partition-label">远端托管区（展示 {{ filteredRemoteWords.length }} / {{ data.preview.remote_words.length }} 条 · 每次同步整段刷新）</div>
              <div v-if="filteredRemoteWords.length === 0" class="ym-partition-empty">暂无远端识别词或无匹配结果</div>
              <div v-for="(line, i) in filteredRemoteWords" :key="`r-${i}`" class="ym-partition-line">{{ line }}</div>
            </div>
          </div>
        </template>
      </div>

      <div class="ym-tool-modal-foot">
        <span class="ym-wb-foot-hint tabular-nums">上次同步：{{ data.status.last_sync_at || '尚未执行' }}</span>
        <VSpacer />
        <VBtn size="small" color="default" variant="text" :disabled="busy" @click="emit('update:modelValue', false)">关闭</VBtn>
        <VBtn size="small" color="primary" variant="outlined" :loading="busyAction === 'remote_sync'" :disabled="busy" @click="emit('sync', { ...form })">
          保存并立即同步
        </VBtn>
        <VBtn size="small" color="primary" variant="flat" :loading="busyAction === 'remote_save'" :disabled="busy" @click="emit('save', { ...form })">
          仅保存配置
        </VBtn>
      </div>
    </VCard>
  </VDialog>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-wb-tabs {
  display: flex;
  gap: 6px;
  padding: 10px 24px;
  border-bottom: 1px solid var(--ym-border);
  background: var(--ym-bg-subtle);
}

.ym-wb-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}

.ym-wb-kpi {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 10px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-bg-subtle);
}

.ym-wb-kpi-label {
  color: var(--ym-ink-muted);
  font-size: 0.725rem;
}

.ym-wb-kpi-val {
  color: var(--ym-ink);
  font-size: 1.15rem;
  font-weight: 700;

  &--success {
    color: var(--ym-success);
  }

  &--mono {
    font-family: var(--ym-font-mono, ui-monospace, monospace);
    font-size: 0.85rem;
    padding-top: 3px;
  }
}

.ym-wb-note {
  padding: 9px 12px;
  border: 1px solid var(--ym-primary-border, var(--ym-border));
  border-radius: 10px;
  background: var(--ym-primary-soft);
  color: var(--ym-ink-secondary);
  font-size: 0.75rem;
  line-height: 1.5;
}

.ym-inline-code {
  color: var(--ym-primary);
  font-family: var(--ym-font-mono, ui-monospace, monospace);
  font-size: 0.72rem;
}

.ym-source-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ym-source-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 10px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-surface);
}

.ym-source-meta {
  display: flex;
  flex-direction: column;
  min-inline-size: 0;
}

.ym-source-url {
  color: var(--ym-ink);
  font-family: var(--ym-font-mono, ui-monospace, monospace);
  font-size: 0.75rem;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-source-err {
  color: var(--ym-danger);
  font-size: 0.72rem;
}

.ym-partition-box {
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-surface);
  overflow: hidden;
  font-family: var(--ym-font-mono, ui-monospace, monospace);
  font-size: 0.75rem;
}

.ym-partition-zone {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-block-size: 210px;
  overflow-y: auto;
  padding: 10px 14px;
}

.ym-partition-label {
  color: var(--ym-ink-muted);
  font-family: inherit;
  font-size: 0.72rem;
  margin-bottom: 4px;
}

.ym-partition-divider {
  padding: 6px 14px;
  border-block: 1px solid var(--ym-border);
  background: var(--ym-primary-soft);
  color: var(--ym-primary);
  font-weight: 600;
}

.ym-partition-line {
  color: var(--ym-ink-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.ym-partition-empty {
  color: var(--ym-ink-muted);
}

.ym-wb-foot-hint {
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}

@media (max-width: 720px) {
  .ym-wb-kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>

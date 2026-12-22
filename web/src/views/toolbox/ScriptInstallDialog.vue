<script setup lang="ts">
import type {
  ScriptInstallPreview,
  ScriptSourceFeed,
  ScriptSourceItem,
  ScriptUpdateCheckItem,
} from './toolboxTypes'

const props = defineProps<{
  modelValue: boolean
  initialTab: 'url' | 'sources' | 'updates'
  busy: boolean
  preview: ScriptInstallPreview | null
  sourceUrls: string[]
  sourceFeeds: ScriptSourceFeed[]
  sourceItems: ScriptSourceItem[]
  updateItems: ScriptUpdateCheckItem[]
}>()

const emit = defineEmits<{
  'update:modelValue': [val: boolean]
  'fetch-preview': [url: string]
  'confirm-install': [preview: ScriptInstallPreview]
  'load-sources': []
  'save-sources': [urls: string[]]
  'check-updates': []
}>()

const activeTab = ref<'url' | 'sources' | 'updates'>('url')
const remoteUrl = ref('')
const showFullCode = ref(false)
const ackEscalation = ref(false)
const sourcesText = ref('')
const sourceSearch = ref('')

watch(
  () => [props.modelValue, props.initialTab] as const,
  ([open, tab]) => {
    if (open) {
      activeTab.value = tab
      showFullCode.value = false
      ackEscalation.value = false
      sourcesText.value = props.sourceUrls.join('\n')
    }
  },
)

watch(
  () => props.sourceUrls,
  urls => {
    sourcesText.value = urls.join('\n')
  },
)

watch(
  () => props.preview,
  p => {
    ackEscalation.value = false
    showFullCode.value = false
    if (p) {
      activeTab.value = 'url'
      remoteUrl.value = p.source_url
    }
  },
)

const filteredSourceItems = computed(() => {
  const kw = sourceSearch.value.trim().toLowerCase()
  if (!kw) return props.sourceItems
  return props.sourceItems.filter(it =>
    `${it.id} ${it.name} ${it.description} ${it.category} ${it.author}`.toLowerCase().includes(kw),
  )
})

const HIGH_RISK_PERMS = new Set(['downloader.delete', 'fs.delete'])
const EXTENDED_WRITE_PERMS = new Set(['downloader.add', 'fs.write'])

const highRiskPermList = computed(() =>
  (props.preview?.descriptor.permissions ?? []).filter(p => HIGH_RISK_PERMS.has(p)),
)

const hasHighRiskPerm = computed(() => highRiskPermList.value.length > 0)

function permChipColor(p: string): string {
  if (HIGH_RISK_PERMS.has(p)) return 'error'
  if (props.preview?.added_permissions.includes(p)) return 'warning'
  if (EXTENDED_WRITE_PERMS.has(p)) return 'warning'
  return 'primary'
}

function permChipLabel(p: string): string {
  let suffix = ''
  if (HIGH_RISK_PERMS.has(p)) suffix = '（高危）'
  else if (EXTENDED_WRITE_PERMS.has(p)) suffix = '（扩展写）'
  if (props.preview?.already_installed && props.preview.added_permissions.includes(p)) {
    suffix += '（新增）'
  }
  return `${p}${suffix}`
}

const needsExplicitAck = computed(() => {
  if (!props.preview) return false
  return props.preview.escalated || (!props.preview.already_installed && hasHighRiskPerm.value)
})

const canConfirmInstall = computed(() => {
  if (!props.preview) return false
  if (props.preview.already_installed && !props.preview.has_changes) return false
  if (needsExplicitAck.value && !ackEscalation.value) return false
  return true
})

function handleSaveSources() {
  const urls = sourcesText.value
    .split('\n')
    .map(s => s.trim())
    .filter(Boolean)
  emit('save-sources', urls)
}
</script>

<template>
  <VDialog :model-value="modelValue" max-width="920" scrollable @update:model-value="emit('update:modelValue', $event)">
    <VCard class="ym-tool-modal">
      <div class="ym-tool-modal-head">
        <div class="ym-tool-modal-heading">
          <h2 class="ym-tool-modal-title">脚本安装与更新中心</h2>
          <p class="ym-tool-modal-sub">安装专用于 YOMUSE 后台自动化的单文件 .js 扩展脚本（非浏览器网页脚本），支持 GitHub / Gist 直链预检、scripts.json 脚本源与差异审查更新</p>
        </div>
        <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="emit('update:modelValue', false)" />
      </div>

      <div class="ym-wb-tabs">
        <VBtn size="small" :variant="activeTab === 'url' ? 'tonal' : 'text'" :color="activeTab === 'url' ? 'primary' : 'default'" @click="activeTab = 'url'">
          从 URL 安装 / 审查
        </VBtn>
        <VBtn
          size="small"
          :variant="activeTab === 'sources' ? 'tonal' : 'text'"
          :color="activeTab === 'sources' ? 'primary' : 'default'"
          @click="activeTab = 'sources'; emit('load-sources')"
        >
          发现脚本源 ({{ sourceItems.length }})
        </VBtn>
        <VBtn
          size="small"
          :variant="activeTab === 'updates' ? 'tonal' : 'text'"
          :color="activeTab === 'updates' ? 'primary' : 'default'"
          @click="activeTab = 'updates'"
        >
          检查已安装更新
        </VBtn>
      </div>

      <div class="ym-tool-modal-body">
        <!-- Tab 1: URL Install & Review -->
        <template v-if="activeTab === 'url'">
          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">YOMUSE 远端 .js 脚本地址</span>
              <span class="ym-group-tip">须导出 exports.meta（支持 GitHub blob/raw、Gist 或局域网直链，最大 256 KB）</span>
            </div>
            <div class="ym-url-row">
              <VTextField
                v-model="remoteUrl"
                label="粘贴 .js 脚本 URL"
                placeholder="https://raw.githubusercontent.com/example/yomuse-scripts/main/demo.js"
                density="compact"
                variant="outlined"
                hide-details
              />
              <VBtn
                size="small"
                color="primary"
                variant="tonal"
                :loading="busy"
                :disabled="!remoteUrl.trim()"
                @click="emit('fetch-preview', remoteUrl)"
              >
                拉取并预检
              </VBtn>
            </div>
          </section>

          <section v-if="preview" class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">
                {{ preview.descriptor.name }}
                <code class="ym-inline-id">{{ preview.descriptor.id }}</code>
                <VChip v-if="preview.descriptor.version" size="x-small" color="primary" variant="tonal" class="ml-1">
                  v{{ preview.descriptor.version }}
                </VChip>
                <VChip v-if="preview.already_installed" size="x-small" :color="preview.has_changes ? 'warning' : 'success'" variant="tonal" class="ml-1">
                  {{ preview.has_changes ? `更新（当前 ${preview.installed_version || '旧版'}）` : '已是最新一致版本' }}
                </VChip>
              </span>
              <VBtn size="x-small" color="default" variant="text" @click="showFullCode = !showFullCode">
                {{ showFullCode ? '收起完整源码' : '展开完整源码' }}
              </VBtn>
            </div>

            <div class="ym-preview-desc">{{ preview.descriptor.description }}</div>

            <div class="ym-perm-strip">
              <span class="ym-perm-label">声明权限：</span>
              <VChip
                v-for="p in preview.descriptor.permissions ?? []"
                :key="p"
                size="x-small"
                :color="permChipColor(p)"
                variant="tonal"
              >
                {{ permChipLabel(p) }}
              </VChip>
              <VChip v-if="!preview.descriptor.permissions || preview.descriptor.permissions.length === 0" size="x-small" color="success" variant="tonal">
                仅只读 / 无写权限
              </VChip>
            </div>

            <div v-if="needsExplicitAck" class="ym-escalate-alert" :class="{ 'is-danger': hasHighRiskPerm }">
              <div class="ym-escalate-title">
                <template v-if="preview.escalated">
                  高危提醒：新版本申请了更高权限（{{ preview.added_permissions.join(', ') }}）
                </template>
                <template v-else>
                  高危权限确认：该脚本申请了高危权限（{{ highRiskPermList.join(', ') }}）
                </template>
              </div>
              <div class="ym-escalate-desc">
                <template v-if="preview.escalated">
                  请先核对下方代码差异确认用途合法，勾选确认后将直接授予并热加载生效。
                </template>
                <template v-else>
                  包含删种（downloader.delete）或删文件（fs.delete）能力；确认授权后脚本即可按代码逻辑直接执行（建议先在编辑器中使用 Dry-Run 试跑验证）。
                </template>
              </div>
              <VCheckbox v-model="ackEscalation" label="我已人工核对脚本源码/差异，知晓风险并明确授予上述权限" density="compact" hide-details color="error" />
            </div>

            <div v-if="preview.diff_lines && preview.diff_lines.length > 0" class="ym-diff-box">
              <div class="ym-diff-head">代码差异预览（旧版 → 新版）</div>
              <div class="ym-diff-scroll">
                <div v-for="(line, idx) in preview.diff_lines" :key="idx" class="ym-diff-line" :class="`is-${line.kind}`">
                  {{ line.kind === 'add' ? '+ ' : line.kind === 'del' ? '- ' : '  ' }}{{ line.text }}
                </div>
              </div>
            </div>

            <pre v-if="showFullCode" class="ym-code-preview">{{ preview.code }}</pre>
          </section>
        </template>

        <!-- Tab 2: scripts.json Community Sources -->
        <template v-else-if="activeTab === 'sources'">
          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">脚本源订阅地址（scripts.json，一行一个）</span>
              <VBtn size="x-small" color="primary" variant="tonal" :loading="busy" @click="handleSaveSources">
                保存并刷新清单
              </VBtn>
            </div>
            <VTextarea
              v-model="sourcesText"
              rows="3"
              density="compact"
              variant="outlined"
              hide-details
              placeholder="https://raw.githubusercontent.com/example/yomuse-scripts/main/scripts.json"
            />
            <div v-if="sourceFeeds.length > 0" class="ym-feed-pills">
              <VChip v-for="f in sourceFeeds" :key="f.url" size="x-small" :color="f.ok ? 'success' : 'error'" variant="tonal">
                {{ f.ok ? `${f.name} (${f.count})` : `${f.url}: ${f.error}` }}
              </VChip>
            </div>
          </section>

          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">可用脚本清单</span>
              <VTextField v-model="sourceSearch" label="搜索脚本" density="compact" variant="outlined" hide-details style="max-inline-size: 260px" />
            </div>
            <div v-if="filteredSourceItems.length === 0" class="ym-empty-hint">
              尚未添加脚本源或无匹配脚本。粘贴公开的 <code>scripts.json</code> 索引地址后点击「保存并刷新清单」即可浏览。
            </div>
            <div v-else class="ym-list-stack">
              <div v-for="it in filteredSourceItems" :key="it.id" class="ym-list-row">
                <div class="ym-list-main">
                  <div class="ym-list-title">
                    {{ it.name }}
                    <VChip v-if="it.version" size="x-small" color="primary" variant="tonal" class="ml-1">v{{ it.version }}</VChip>
                    <VChip v-if="it.category" size="x-small" color="default" variant="tonal" class="ml-1">{{ it.category }}</VChip>
                  </div>
                  <div class="ym-list-sub">{{ it.description }}</div>
                </div>
                <VBtn
                  size="x-small"
                  :color="it.has_update ? 'warning' : it.installed ? 'default' : 'primary'"
                  variant="tonal"
                  :loading="busy"
                  @click="emit('fetch-preview', it.url)"
                >
                  {{ it.has_update ? '审查更新' : it.installed ? '重新审查' : '预检安装' }}
                </VBtn>
              </div>
            </div>
          </section>
        </template>

        <!-- Tab 3: Check Updates -->
        <template v-else>
          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">已安装脚本更新检测（仅只读比对，绝不静默覆盖）</span>
              <VBtn size="x-small" color="primary" variant="tonal" :loading="busy" @click="emit('check-updates')">
                立即检查全部更新
              </VBtn>
            </div>
            <div v-if="updateItems.length === 0" class="ym-empty-hint">
              点击右上角「立即检查全部更新」，系统将检测所有声明了 <code>meta.update_url</code> 的已安装脚本。
            </div>
            <div v-else class="ym-list-stack">
              <div v-for="u in updateItems" :key="u.id" class="ym-list-row">
                <div class="ym-list-main">
                  <div class="ym-list-title">
                    {{ u.name }}
                    <VChip v-if="u.error" size="x-small" color="error" variant="tonal" class="ml-1">检测失败</VChip>
                    <VChip v-else-if="u.has_update" size="x-small" color="warning" variant="tonal" class="ml-1">
                      {{ u.installed_version || '旧版' }} → {{ u.remote_version || '新版' }}
                    </VChip>
                    <VChip v-else size="x-small" color="success" variant="tonal" class="ml-1">已是最新</VChip>
                    <VChip v-if="u.escalated" size="x-small" color="error" variant="tonal" class="ml-1">
                      新增权限: {{ u.added_permissions.join(', ') }}
                    </VChip>
                  </div>
                  <div class="ym-list-sub">{{ u.error || u.update_url }}</div>
                </div>
                <VBtn
                  v-if="u.has_update"
                  size="x-small"
                  color="warning"
                  variant="tonal"
                  :loading="busy"
                  @click="emit('fetch-preview', u.update_url)"
                >
                  审查 Diff 更新
                </VBtn>
              </div>
            </div>
          </section>
        </template>
      </div>

      <div class="ym-tool-modal-foot">
        <span class="ym-foot-tip">所有远端脚本均需先预检权限与代码后再写入 /data/tools</span>
        <VSpacer />
        <VBtn size="small" color="default" variant="text" :disabled="busy" @click="emit('update:modelValue', false)">关闭</VBtn>
        <VBtn
          v-if="activeTab === 'url' && preview"
          size="small"
          color="primary"
          variant="flat"
          :loading="busy"
          :disabled="!canConfirmInstall"
          @click="emit('confirm-install', preview)"
        >
          {{ preview.already_installed ? '确认覆盖更新并热加载' : '确认安装并热加载' }}
        </VBtn>
      </div>
    </VCard>
  </VDialog>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-wb-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding: 10px 24px;
  border-bottom: 1px solid var(--ym-border);
  background: var(--ym-bg-subtle);
}

.ym-url-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ym-inline-id {
  margin-left: 6px;
  color: var(--ym-primary);
  font-family: var(--ym-font-mono, ui-monospace, monospace);
  font-size: 0.74rem;
}

.ym-preview-desc {
  color: var(--ym-ink-secondary);
  font-size: 0.8rem;
}

.ym-perm-strip,
.ym-feed-pills {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.ym-perm-label {
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}

.ym-escalate-alert {
  padding: 10px 12px;
  border: 1px solid var(--ym-warning);
  border-radius: 10px;
  background: var(--ym-warning-soft);

  &.is-danger {
    border-color: var(--ym-danger);
    background: var(--ym-danger-soft);

    .ym-escalate-title {
      color: var(--ym-danger);
    }
  }
}

.ym-escalate-title {
  color: var(--ym-warning);
  font-size: 0.8rem;
  font-weight: 700;
}

.ym-escalate-desc {
  margin-top: 2px;
  color: var(--ym-ink-secondary);
  font-size: 0.74rem;
}

.ym-diff-box {
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-bg);
  overflow: hidden;
}

.ym-diff-head {
  padding: 6px 10px;
  border-bottom: 1px solid var(--ym-border);
  color: var(--ym-ink-muted);
  font-size: 0.72rem;
}

.ym-diff-scroll {
  max-block-size: 200px;
  overflow-y: auto;
  padding: 8px 10px;
  font-family: var(--ym-font-mono, ui-monospace, monospace);
  font-size: 0.72rem;
}

.ym-diff-line {
  white-space: pre-wrap;
  word-break: break-all;

  &.is-add { color: var(--ym-success); }
  &.is-del { color: var(--ym-danger); }
}

.ym-code-preview {
  max-block-size: 240px;
  overflow: auto;
  margin: 0;
  padding: 10px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-bg);
  color: var(--ym-ink-secondary);
  font-family: var(--ym-font-mono, ui-monospace, monospace);
  font-size: 0.72rem;
}

.ym-list-stack {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-block-size: 320px;
  overflow-y: auto;
}

.ym-list-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 9px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-surface);
}

.ym-list-main {
  min-inline-size: 0;
}

.ym-list-title {
  color: var(--ym-ink);
  font-size: 0.82rem;
  font-weight: 600;
}

.ym-list-sub,
.ym-empty-hint,
.ym-foot-tip {
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}
</style>

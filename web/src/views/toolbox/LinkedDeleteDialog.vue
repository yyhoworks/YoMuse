<script setup lang="ts">
import type {
  LinkedDeleteDualConfig,
  LinkedDeleteQueueItem,
  LinkedDeleteWorkbenchResponse,
} from './toolboxUpgradeTypes'

const props = defineProps<{
  modelValue: boolean
  busy: boolean
  busyAction: string
  workbench: LinkedDeleteWorkbenchResponse
  webhookUrl: string
}>()

const emit = defineEmits<{
  'update:modelValue': [val: boolean]
  'save': [cfg: LinkedDeleteDualConfig, webhookSecret: string]
  'undo': [id: string]
  'delete-record': [id: string]
  'copy-webhook': []
}>()

const activeTab = ref<'local' | 'cloud' | 'webhook'>('local')
const historyFilter = ref<'all' | 'local' | 'cloud'>('all')
const webhookSecret = ref('')
const excludePathsText = ref('')

const form = reactive<LinkedDeleteDualConfig>({
  local: {
    ...props.workbench.config.local,
    path_mappings: [],
    exclude_paths: [],
  },
  cloud: { ...props.workbench.config.cloud },
})

watch(
  () => [props.modelValue, props.workbench] as const,
  ([open]) => {
    if (open) {
      Object.assign(form.local, {
        ...props.workbench.config.local,
        path_mappings: props.workbench.config.local.path_mappings.map(m => ({ ...m })),
        exclude_paths: [...props.workbench.config.local.exclude_paths],
      })
      Object.assign(form.cloud, props.workbench.config.cloud)
      excludePathsText.value = props.workbench.config.local.exclude_paths.join('\n')
      webhookSecret.value = ''
      if (!props.workbench.strm_enabled && activeTab.value === 'cloud') {
        activeTab.value = 'local'
      }
    }
  },
  { deep: true },
)

const filteredHistory = computed(() => {
  const list = props.workbench.history
  if (historyFilter.value === 'all') return list
  return list.filter(it => {
    const isLocal = it.account_id === 'local' && !it.remote_id && !it.media_id
    return historyFilter.value === 'local' ? isLocal : !isLocal
  })
})

const cloudPendingQueue = computed(() =>
  props.workbench.queue.filter(it => !(it.account_id === 'local' && !it.remote_id && !it.media_id)),
)

function addMapping() {
  form.local.path_mappings.push({ emby_path: '', local_path: '' })
}

function removeMapping(idx: number) {
  form.local.path_mappings.splice(idx, 1)
}

function submitSave() {
  const excludes = excludePathsText.value
    .split('\n')
    .map(s => s.trim())
    .filter(Boolean)
  emit(
    'save',
    {
      local: {
        ...form.local,
        delay_seconds: Math.max(0, Number(form.local.delay_seconds) || 0),
        path_mappings: form.local.path_mappings.map(m => ({ ...m })),
        exclude_paths: excludes,
      },
      cloud: {
        ...form.cloud,
        delay_seconds: Math.max(0, Number(form.cloud.delay_seconds) || 0),
      },
    },
    webhookSecret.value.trim(),
  )
}

function isLocalItem(it: LinkedDeleteQueueItem) {
  return it.account_id === 'local' && !it.remote_id && !it.media_id
}

function statusMeta(it: LinkedDeleteQueueItem): { text: string; color: string } {
  switch (it.status) {
    case 'pending':
      return { text: '待执行', color: 'warning' }
    case 'protected':
      return { text: '安全保护跳过', color: 'primary' }
    case 'trashed':
      return { text: isLocalItem(it) ? '本地已清理' : '云端已回收', color: 'success' }
    case 'undone':
      return { text: '已撤销', color: 'default' }
    case 'failed':
      return { text: '失败', color: 'error' }
    default:
      return { text: it.status, color: 'default' }
  }
}

function formatTs(sec: number) {
  if (!sec) return '-'
  const d = new Date(sec * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}
</script>

<template>
  <VDialog :model-value="modelValue" max-width="940" scrollable @update:model-value="emit('update:modelValue', $event)">
    <VCard class="ym-tool-modal">
      <div class="ym-tool-modal-head">
        <div class="ym-tool-modal-heading">
          <h2 class="ym-tool-modal-title">Emby 联动删除工作台</h2>
          <p class="ym-tool-modal-sub">
            {{
              workbench.strm_enabled
                ? '共用 1 条 Emby Webhook 回调，按路径分流至「本地媒体联动（QB+TR）」与「网盘 STRM 延迟回收站」双轨'
                : 'STRM 模块已关闭，当前仅运行本地媒体联动删除轨道（对齐 LinkedMediaDel · 支持 QB+TR）'
            }}
          </p>
        </div>
        <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="emit('update:modelValue', false)" />
      </div>

      <div class="ym-wb-tabs">
        <VBtn size="small" :variant="activeTab === 'local' ? 'tonal' : 'text'" :color="activeTab === 'local' ? 'primary' : 'default'" @click="activeTab = 'local'">
          本地媒体联动（QB + TR）
        </VBtn>
        <VBtn
          v-if="workbench.strm_enabled"
          size="small"
          :variant="activeTab === 'cloud' ? 'tonal' : 'text'"
          :color="activeTab === 'cloud' ? 'primary' : 'default'"
          @click="activeTab = 'cloud'"
        >
          网盘 STRM 联动 ({{ workbench.stats.cloud_pending }})
        </VBtn>
        <VBtn size="small" :variant="activeTab === 'webhook' ? 'tonal' : 'text'" :color="activeTab === 'webhook' ? 'primary' : 'default'" @click="activeTab = 'webhook'">
          Webhook 接入与历史 ({{ workbench.history.length }})
        </VBtn>
      </div>

      <div class="ym-tool-modal-body">
        <div class="ym-wb-kpi-grid">
          <div class="ym-wb-kpi">
            <span class="ym-wb-kpi-label">本地已联动清理</span>
            <span class="ym-wb-kpi-val ym-wb-kpi-val--success tabular-nums">{{ workbench.stats.local_cleaned }}</span>
          </div>
          <div class="ym-wb-kpi">
            <span class="ym-wb-kpi-label">网盘宽限待删</span>
            <span class="ym-wb-kpi-val ym-wb-kpi-val--warning tabular-nums">{{ workbench.stats.cloud_pending }}</span>
          </div>
          <div class="ym-wb-kpi">
            <span class="ym-wb-kpi-label">H&amp;R / 防重整理保护</span>
            <span class="ym-wb-kpi-val ym-wb-kpi-val--primary tabular-nums">{{ workbench.stats.protected_count }}</span>
          </div>
          <div class="ym-wb-kpi">
            <span class="ym-wb-kpi-label">已接入下载器</span>
            <span class="ym-wb-kpi-val tabular-nums">{{ workbench.downloaders.length }}</span>
          </div>
        </div>

        <!-- Tab 1: Local Track -->
        <template v-if="activeTab === 'local'">
          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">本地删除与下载器联动策略（对齐 LinkedMediaDel · 支持 QB &amp; TR）</span>
              <span class="ym-group-tip">
                当前下载器：{{ workbench.downloaders.map(d => `${d.name}(${d.type === 'transmission' ? 'TR' : 'QB'})`).join('、') || '尚未配置' }}
              </span>
            </div>
            <div class="ym-toggle-list">
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">启用本地媒体联动删除</div>
                  <div class="ym-toggle-desc">收到 Emby 删片事件且命中本地整理历史时自动清理媒体库文件与副件</div>
                </div>
                <VSwitch v-model="form.local.enabled" color="primary" hide-details density="compact" />
              </div>
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">同步删除下载源文件</div>
                  <div class="ym-toggle-desc">同时删除整理记录对应的下载目录源文件并回收空父目录（默认关闭，按需开启）</div>
                </div>
                <VSwitch v-model="form.local.del_source" color="primary" hide-details density="compact" />
              </div>
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">联动 qBittorrent / Transmission 停种与删种</div>
                  <div class="ym-toggle-desc">多文件种子局部删除时自动暂停种子；种子内视频文件全部删完后自动删种（兼容辅种）</div>
                </div>
                <VSwitch v-model="form.local.link_downloader" color="primary" hide-details density="compact" />
              </div>
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">尊重 QB 任务管家 H&amp;R 保护（防掉号）</div>
                  <div class="ym-toggle-desc">关联种子命中 H&amp;R 考核记录或标签时，仅删媒体库并自动跳过删除源文件与删种</div>
                </div>
                <VSwitch v-model="form.local.respect_hr" color="primary" hide-details density="compact" />
              </div>
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">防重新整理误删校验</div>
                  <div class="ym-toggle-desc">发现更新的整理记录或目标文件仍在延迟期内被重新生成时自动跳过删源</div>
                </div>
                <VSwitch v-model="form.local.anti_reorg" color="primary" hide-details density="compact" />
              </div>
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">完成后推送系统通知</div>
                  <div class="ym-toggle-desc">推送本地联动清理摘要（含停种、删种与 H&amp;R 跳过说明）</div>
                </div>
                <VSwitch v-model="form.local.notify" color="primary" hide-details density="compact" />
              </div>
            </div>
          </section>

          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">媒体库路径映射（Emby 路径 → YOMUSE 容器路径）</span>
              <VBtn size="x-small" color="primary" variant="outlined" prepend-icon="mdi-plus" @click="addMapping">添加映射</VBtn>
            </div>
            <div v-if="form.local.path_mappings.length === 0" class="ym-empty-hint">
              Emby 与 YOMUSE 挂载路径一致时可留空；若前缀不同，请添加如 <code>/media/movies</code> → <code>/vol1/media/movies</code>。
            </div>
            <div v-else class="ym-mapping-list">
              <div v-for="(m, idx) in form.local.path_mappings" :key="idx" class="ym-mapping-row">
                <VTextField v-model="m.emby_path" label="Emby 路径前缀" placeholder="/media/movies" density="compact" variant="outlined" hide-details />
                <span class="ym-mapping-arrow">→</span>
                <VTextField v-model="m.local_path" label="YOMUSE 容器路径前缀" placeholder="/vol1/media/movies" density="compact" variant="outlined" hide-details />
                <VBtn icon="mdi-delete-outline" size="small" color="default" variant="text" aria-label="移除" @click="removeMapping(idx)" />
              </div>
            </div>
          </section>

          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">排除路径与执行延迟</span>
              <span class="ym-group-tip">本地默认 0 秒立即执行；如需后悔期可填 120–300 秒</span>
            </div>
            <div class="ym-field-grid ym-field-grid--2">
              <VTextarea
                v-model="excludePathsText"
                label="排除路径（一行一个前缀）"
                placeholder="/media/strm&#10;/media/keep"
                rows="3"
                density="compact"
                variant="outlined"
                hide-details
              />
              <VTextField
                v-model.number="form.local.delay_seconds"
                label="本地联动执行延迟（秒，0 = 立即执行）"
                type="number"
                min="0"
                density="compact"
                variant="outlined"
                hide-details
              />
            </div>
          </section>
        </template>

        <!-- Tab 2: Cloud STRM Track -->
        <template v-else-if="activeTab === 'cloud'">
          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">网盘 STRM 延迟回收站策略</span>
              <span class="ym-group-tip">已开启联动的 STRM 规则：{{ workbench.stats.cloud_rules_enabled }} / {{ workbench.stats.cloud_rules_total }}</span>
            </div>
            <div class="ym-toggle-list">
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">启用网盘 STRM 联动删除</div>
                  <div class="ym-toggle-desc">仅对在「STRM 管理」中单独开启「联动删除」的规则生效，到期移入云端回收站</div>
                </div>
                <VSwitch v-model="form.cloud.enabled" color="primary" hide-details density="compact" />
              </div>
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">云端回收完成后推送通知</div>
                  <div class="ym-toggle-desc">移入云端回收站后发送结果通知</div>
                </div>
                <VSwitch v-model="form.cloud.notify" color="primary" hide-details density="compact" />
              </div>
            </div>
            <VTextField
              v-model.number="form.cloud.delay_seconds"
              label="云端回收站延迟等待时长（秒，宽限期内可撤销）"
              type="number"
              min="0"
              density="compact"
              variant="outlined"
              hide-details
            />
          </section>

          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">待执行宽限队列</span>
              <span class="ym-group-tip">倒计时结束前可随时一键撤销</span>
            </div>
            <div v-if="cloudPendingQueue.length === 0" class="ym-empty-hint">当前没有待执行的网盘回收任务。</div>
            <div v-else class="ym-list-stack">
              <div v-for="q in cloudPendingQueue" :key="q.id" class="ym-list-row">
                <div class="ym-list-main">
                  <div class="ym-list-name">{{ q.name }}</div>
                  <div class="ym-list-sub tabular-nums">{{ q.dest_path }} · 预计执行 {{ formatTs(q.execute_after) }}</div>
                </div>
                <VBtn
                  size="x-small"
                  color="error"
                  variant="tonal"
                  :loading="busyAction === `undo:${q.id}`"
                  :disabled="busy"
                  @click="emit('undo', q.id)"
                >
                  一键撤销
                </VBtn>
              </div>
            </div>
          </section>
        </template>

        <!-- Tab 3: Webhook & History -->
        <template v-else>
          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">统一 Emby Webhook 回调地址（Emby 侧仅需配置一次）</span>
              <span class="ym-group-tip">勾选 library.deleted 事件</span>
            </div>
            <div class="ym-webhook-row">
              <code class="ym-webhook-url">{{ webhookUrl }}</code>
              <VBtn size="small" color="primary" variant="tonal" prepend-icon="mdi-content-copy" @click="emit('copy-webhook')">复制</VBtn>
            </div>
            <VTextField
              v-model="webhookSecret"
              :label="workbench.webhook_secret_configured ? '更新独立 Webhook 密钥（留空保留现有密钥）' : '独立 Webhook 密钥（可选，留空可复用 Emby API Key）'"
              type="password"
              density="compact"
              variant="outlined"
              hide-details
            />
          </section>

          <section class="ym-form-group">
            <div class="ym-filter-bar">
              <span class="ym-group-title">双轨联动历史</span>
              <div class="ym-filter-pills">
                <VBtn size="x-small" :variant="historyFilter === 'all' ? 'tonal' : 'text'" :color="historyFilter === 'all' ? 'primary' : 'default'" @click="historyFilter = 'all'">全部</VBtn>
                <VBtn size="x-small" :variant="historyFilter === 'local' ? 'tonal' : 'text'" :color="historyFilter === 'local' ? 'primary' : 'default'" @click="historyFilter = 'local'">本地</VBtn>
                <VBtn v-if="workbench.strm_enabled" size="x-small" :variant="historyFilter === 'cloud' ? 'tonal' : 'text'" :color="historyFilter === 'cloud' ? 'primary' : 'default'" @click="historyFilter = 'cloud'">网盘</VBtn>
              </div>
            </div>
            <div v-if="filteredHistory.length === 0" class="ym-empty-hint">暂无联动删除执行记录。</div>
            <div v-else class="ym-list-stack ym-list-stack--scroll">
              <div v-for="h in filteredHistory" :key="h.id" class="ym-list-row">
                <div class="ym-list-main">
                  <div class="ym-list-name">
                    <VChip size="x-small" :color="isLocalItem(h) ? 'primary' : 'success'" variant="tonal" class="mr-1">
                      {{ isLocalItem(h) ? '本地' : '网盘' }}
                    </VChip>
                    {{ h.name }}
                  </div>
                  <div class="ym-list-sub tabular-nums">
                    {{ formatTs(h.created_at) }} · {{ h.error_msg || h.dest_path }}
                  </div>
                </div>
                <div class="ym-row-actions">
                  <VChip size="x-small" :color="statusMeta(h).color" variant="tonal">{{ statusMeta(h).text }}</VChip>
                  <VBtn
                    v-if="h.status === 'pending'"
                    size="x-small"
                    color="error"
                    variant="text"
                    :disabled="busy"
                    @click="emit('undo', h.id)"
                  >
                    撤销
                  </VBtn>
                  <VBtn
                    v-else-if="h.status !== 'processing'"
                    icon="mdi-delete-outline"
                    size="x-small"
                    color="default"
                    variant="text"
                    aria-label="删除记录"
                    :disabled="busy"
                    @click="emit('delete-record', h.id)"
                  />
                </div>
              </div>
            </div>
          </section>
        </template>
      </div>

      <div class="ym-tool-modal-foot">
        <span class="ym-wb-foot-hint">本地轨支持 QB + TR 停种/删种并自动避让 H&amp;R 保护队列</span>
        <VSpacer />
        <VBtn size="small" color="default" variant="text" :disabled="busy" @click="emit('update:modelValue', false)">关闭</VBtn>
        <VBtn size="small" color="primary" variant="flat" :loading="busyAction === 'linked_save'" :disabled="busy" @click="submitSave">
          保存配置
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

  &--success { color: var(--ym-success); }
  &--warning { color: var(--ym-warning); }
  &--primary { color: var(--ym-primary); }
}

.ym-mapping-list,
.ym-list-stack {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ym-list-stack--scroll {
  max-block-size: 320px;
  overflow-y: auto;
}

.ym-mapping-row {
  display: grid;
  grid-template-columns: 1fr 20px 1fr auto;
  align-items: center;
  gap: 8px;
}

.ym-mapping-arrow {
  text-align: center;
  color: var(--ym-ink-muted);
}

.ym-list-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 9px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 11px;
  background: var(--ym-surface);
}

.ym-list-main {
  min-inline-size: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.ym-list-name {
  color: var(--ym-ink);
  font-size: 0.82rem;
  font-weight: 600;
}

.ym-list-sub {
  color: var(--ym-ink-muted);
  font-size: 0.72rem;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-row-actions,
.ym-filter-pills {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.ym-filter-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.ym-webhook-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ym-webhook-url {
  flex: 1;
  min-inline-size: 0;
  padding: 8px 11px;
  border: 1px solid var(--ym-border);
  border-radius: 9px;
  background: var(--ym-bg);
  color: var(--ym-primary);
  font-size: 0.75rem;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-empty-hint {
  color: var(--ym-ink-muted);
  font-size: 0.78rem;
  line-height: 1.5;
}

.ym-wb-foot-hint {
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}

@media (max-width: 720px) {
  .ym-wb-kpi-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .ym-mapping-row { grid-template-columns: 1fr; }
  .ym-mapping-arrow { display: none; }
}
</style>

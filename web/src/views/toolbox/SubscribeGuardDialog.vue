<script setup lang="ts">
import GuardLifecycleTab from './GuardLifecycleTab.vue'
import GuardOverviewTab from './GuardOverviewTab.vue'
import GuardStalledTab from './GuardStalledTab.vue'
import GuardWashTab from './GuardWashTab.vue'
import { parseCsvTokens, serializeCsvTokens } from './butlerHelpers'
import { normalizeGuardConfig } from './useToolboxGuard'
import type { GuardRunSummary, GuardStatusResponse, GuardWatchItem, SubscribeGuardConfig } from './toolboxTypes'

const props = defineProps<{
  modelValue: boolean
  busy: boolean
  busyAction: '' | 'dry' | 'run' | 'save' | 'item'
  status: GuardStatusResponse
  dryReport: GuardRunSummary | null
}>()

const emit = defineEmits<{
  'update:modelValue': [open: boolean]
  'save-config': [cfg: SubscribeGuardConfig]
  'dry-run': [cfg: SubscribeGuardConfig]
  'run-now': []
  'item-action': [item: GuardWatchItem]
  'clear-report': []
}>()

const activeTab = ref<'overview' | 'lifecycle' | 'stalled' | 'wash'>('overview')
const form = reactive<SubscribeGuardConfig>(normalizeGuardConfig(props.status.config))
const trackerKeywordsText = ref('')
const excludeTagsText = ref('')
const savedSnapshot = ref('')

function hydrate(src: SubscribeGuardConfig) {
  const norm = normalizeGuardConfig(src)
  Object.assign(form, norm)
  trackerKeywordsText.value = norm.tracker_error_keywords.join('\n')
  excludeTagsText.value = serializeCsvTokens(norm.exclude_tags)
  savedSnapshot.value = JSON.stringify(buildPayload())
}

function buildPayload(): SubscribeGuardConfig {
  const keywords = trackerKeywordsText.value
    .split(/\r?\n/)
    .map(s => s.trim())
    .filter(Boolean)
  return normalizeGuardConfig({
    ...form,
    tracker_error_keywords: keywords,
    exclude_tags: parseCsvTokens(excludeTagsText.value),
  })
}

const isDirty = computed(() => savedSnapshot.value !== '' && JSON.stringify(buildPayload()) !== savedSnapshot.value)

const safetySummary = computed(() => {
  if (!form.auto_delete_stalled) return '安全边界：仅换源重搜（不删任何 qB 种子与文件）· H&R 强保护'
  if (form.delete_stalled_files) return '高危模式：卡死自动删种并删除未完成源文件 · H&R 强保护'
  return '安全边界：卡死仅删 qB 任务（保留源文件）· H&R 强保护'
})

watch(
  () => props.modelValue,
  open => {
    if (open) {
      activeTab.value = 'overview'
      hydrate(props.status.config)
    }
  },
)

watch(
  () => props.status.config,
  next => {
    if (props.modelValue && !isDirty.value) {
      hydrate(next)
    }
  },
  { deep: true },
)

function onSave() {
  const payload = buildPayload()
  emit('save-config', payload)
  savedSnapshot.value = JSON.stringify(payload)
}
</script>

<template>
  <VDialog
    :model-value="modelValue"
    max-width="1060"
    scrollable
    @update:model-value="emit('update:modelValue', $event)"
  >
    <VCard class="ym-guard-modal">
      <header class="ym-guard-head">
        <div class="ym-guard-brand">
          <div class="ym-guard-mark">
            <VIcon icon="mdi-shield-check-outline" size="22" />
          </div>
          <div>
            <div class="ym-guard-title-row">
              <h2 class="ym-guard-title">追剧保护助手</h2>
              <span class="ym-ver-pill tabular-nums">v{{ status.version || '2.0' }}</span>
              <VChip size="x-small" :color="form.enabled ? 'success' : 'default'" variant="tonal">
                {{ form.enabled ? '每 30 分钟巡检' : '已停用' }}
              </VChip>
            </div>
            <div class="ym-guard-sub tabular-nums">
              上次巡检：{{ status.last_run?.time || '暂无' }}
              <template v-if="status.last_run?.summary"> · {{ status.last_run.summary }}</template>
            </div>
          </div>
        </div>

        <div class="ym-guard-actions">
          <VBtn
            size="small"
            color="primary"
            variant="tonal"
            :loading="busyAction === 'dry'"
            :disabled="busy"
            @click="emit('dry-run', buildPayload())"
          >
            模拟演练
          </VBtn>
          <VBtn
            size="small"
            color="default"
            variant="outlined"
            :loading="busyAction === 'run'"
            :disabled="busy"
            @click="emit('run-now')"
          >
            立即巡检
          </VBtn>
          <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="emit('update:modelValue', false)" />
        </div>
      </header>

      <div class="ym-guard-body">
        <div class="ym-guard-tabs-bar">
          <nav class="ym-segmented" role="tablist" aria-label="追剧保护工作台标签">
            <button type="button" class="ym-seg-btn" :class="{ 'is-active': activeTab === 'overview' }" @click="activeTab = 'overview'">
              守护总览
            </button>
            <button type="button" class="ym-seg-btn" :class="{ 'is-active': activeTab === 'lifecycle' }" @click="activeTab = 'lifecycle'">
              暂停与完结守卫
            </button>
            <button type="button" class="ym-seg-btn" :class="{ 'is-active': activeTab === 'stalled' }" @click="activeTab = 'stalled'">
              死种与防重下
            </button>
            <button type="button" class="ym-seg-btn" :class="{ 'is-active': activeTab === 'wash' }" @click="activeTab = 'wash'">
              自动洗版
            </button>
          </nav>
          <span
            class="ym-safety-pill"
            :class="{
              'is-danger': form.auto_delete_stalled && form.delete_stalled_files,
              'is-warn': form.auto_delete_stalled && !form.delete_stalled_files,
            }"
          >
            {{ safetySummary }}
          </span>
        </div>

        <div v-if="dryReport" class="ym-dryrun-banner">
          <div class="ym-dryrun-head">
            <span class="tabular-nums">
              {{ dryReport.dry_run ? '模拟演练结果（只读预演，未改动任何状态）' : '本次巡检回执' }}：{{ dryReport.summary }}
            </span>
            <VBtn size="x-small" variant="text" color="default" @click="emit('clear-report')">收起</VBtn>
          </div>
          <div v-if="dryReport.items?.length" class="ym-dryrun-grid">
            <div v-for="(it, idx) in dryReport.items" :key="`${it.label}-${idx}`" class="ym-dryrun-item">
              <div class="ym-dryrun-top">
                <strong>{{ it.label }}</strong>
                <VChip size="x-small" :color="it.status === 'error' ? 'error' : it.status === 'skip' ? 'warning' : 'primary'" variant="tonal">
                  {{ it.badge }}
                </VChip>
              </div>
              <div class="ym-dryrun-detail">{{ it.detail }}</div>
            </div>
          </div>
          <div v-else class="ym-dryrun-empty">当前策略下暂无需要触发干预的订阅或任务。</div>
        </div>

        <GuardOverviewTab v-show="activeTab === 'overview'" :status="status" :busy="busy" @item-action="emit('item-action', $event)" />
        <GuardLifecycleTab v-show="activeTab === 'lifecycle'" :form="form" @patch="Object.assign(form, $event)" />
        <GuardStalledTab
          v-show="activeTab === 'stalled'"
          :form="form"
          :tracker-keywords-text="trackerKeywordsText"
          :exclude-tags-text="excludeTagsText"
          @patch="Object.assign(form, $event)"
          @update:tracker-keywords-text="trackerKeywordsText = $event"
          @update:exclude-tags-text="excludeTagsText = $event"
        />
        <GuardWashTab v-show="activeTab === 'wash'" :form="form" @patch="Object.assign(form, $event)" />
      </div>

      <footer class="ym-guard-foot">
        <span class="ym-foot-note">
          {{ isDirty ? '存在未保存的策略修改，保存后定时巡检将立即生效' : '策略已同步至 YOMUSE 本地配置' }}
        </span>
        <div class="ym-guard-actions">
          <VBtn v-if="isDirty" size="small" color="default" variant="text" :disabled="busy" @click="hydrate(status.config)">
            还原改动
          </VBtn>
          <VBtn size="small" color="primary" variant="flat" :loading="busyAction === 'save'" :disabled="busy" @click="onSave">
            保存策略
          </VBtn>
        </div>
      </footer>
    </VCard>
  </VDialog>
</template>

<style scoped lang="scss">
.v-card.ym-guard-modal {
  display: flex;
  flex-direction: column;
  max-block-size: 88vh;
  border-radius: var(--ym-radius-modal, 22px);
  overflow: hidden;
}

.ym-guard-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 16px 22px;
  border-bottom: 1px solid var(--ym-border);
  background: var(--ym-surface);
}

.ym-guard-brand {
  display: flex;
  align-items: center;
  gap: 12px;
  min-inline-size: 0;
}

.ym-guard-mark {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  inline-size: 38px;
  block-size: 38px;
  border-radius: 10px;
  background: var(--ym-success-soft);
  color: var(--ym-success);
}

.ym-guard-title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.ym-guard-title {
  margin: 0;
  color: var(--ym-ink);
  font-size: 1.05rem;
  font-weight: 700;
}

.ym-ver-pill {
  padding: 2px 7px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-pill, 999px);
  color: var(--ym-ink-muted);
  font-size: 0.7rem;
}

.ym-guard-sub {
  margin-top: 3px;
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}

.ym-guard-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.ym-guard-body {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  gap: 14px;
  overflow-y: auto;
  padding: 16px 22px;
}

.ym-guard-tabs-bar {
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
  padding: 6px 14px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--ym-ink-muted);
  cursor: pointer;
  font-size: 0.8rem;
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

.ym-safety-pill {
  padding: 5px 11px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-pill, 999px);
  background: var(--ym-bg-subtle);
  color: var(--ym-ink-secondary);
  font-size: 0.73rem;

  &.is-warn {
    border-color: var(--ym-warning);
    background: var(--ym-warning-soft);
    color: var(--ym-ink);
  }

  &.is-danger {
    border-color: var(--ym-danger);
    background: var(--ym-danger-soft);
    color: var(--ym-ink);
  }
}

.ym-dryrun-banner {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 14px;
  border: 1px solid var(--ym-primary);
  border-radius: 14px;
  background: var(--ym-primary-soft);
}

.ym-dryrun-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  color: var(--ym-ink);
  font-size: 0.8125rem;
  font-weight: 600;
}

.ym-dryrun-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}

.ym-dryrun-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 9px 11px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-surface);
}

.ym-dryrun-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  color: var(--ym-ink);
  font-size: 0.8rem;
}

.ym-dryrun-detail,
.ym-dryrun-empty {
  color: var(--ym-ink-secondary);
  font-size: 0.75rem;
}

.ym-guard-foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 12px 22px;
  border-top: 1px solid var(--ym-border);
  background: var(--ym-bg-subtle);
}

.ym-foot-note {
  color: var(--ym-ink-muted);
  font-size: 0.76rem;
}

@media (max-width: 720px) {
  .ym-dryrun-grid {
    grid-template-columns: 1fr;
  }
}
</style>

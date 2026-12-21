<script setup lang="ts">
import ButlerCleanupTab from './ButlerCleanupTab.vue'
import ButlerHrRulesTab from './ButlerHrRulesTab.vue'
import ButlerOverviewTab from './ButlerOverviewTab.vue'
import { parseCsvTokens, parseHrRulesText, serializeCsvTokens, serializeHrRules } from './butlerHelpers'
import type { AutoCleanPolicy, AutoCleanReport, ButlerStatusResponse, HRRuleRow } from './toolboxTypes'

const props = defineProps<{
  modelValue: boolean
  busy: boolean
  busyAction: '' | 'refresh' | 'dry' | 'run' | 'save'
  policy: AutoCleanPolicy
  status: ButlerStatusResponse
  previewReport: AutoCleanReport | null
}>()

const emit = defineEmits<{
  'update:modelValue': [open: boolean]
  'save-policy': [policy: AutoCleanPolicy]
  'dry-run': [policy: AutoCleanPolicy]
  'run-now': [policy: AutoCleanPolicy]
  'refresh-site-cache': []
}>()

const activeTab = ref<'overview' | 'hr' | 'cleanup'>('overview')
const previewDialogOpen = ref(false)

const form = reactive<AutoCleanPolicy>({ ...props.policy })
const excludeTagsText = ref('')
const excludeDomainsText = ref('')
const hrTagsText = ref('')
const ruleRows = ref<HRRuleRow[]>([])
const ruleComments = ref<string[]>([])
const ruleRawExtras = ref<string[]>([])
const savedSnapshot = ref('')

function hydrateFromPolicy(src: AutoCleanPolicy) {
  Object.assign(form, {
    ...src,
    exclude_tags: [...(src.exclude_tags ?? [])],
    exclude_domains: [...(src.exclude_domains ?? [])],
    hr_tags: [...(src.hr_tags ?? ['H&R', 'HR'])],
    hr_detail_verify_domains: [...(src.hr_detail_verify_domains ?? [])],
  })
  excludeTagsText.value = serializeCsvTokens(src.exclude_tags)
  excludeDomainsText.value = serializeCsvTokens(src.exclude_domains)
  hrTagsText.value = serializeCsvTokens(src.hr_tags?.length ? src.hr_tags : [src.hr_tag || 'HR'])
  const parsed = parseHrRulesText(src.hr_site_rules)
  ruleRows.value = parsed.rows
  ruleComments.value = parsed.comments
  ruleRawExtras.value = parsed.rawExtras
  savedSnapshot.value = JSON.stringify(buildPayload(true))
}

function buildPayload(dryRun: boolean): AutoCleanPolicy {
  const hrTags = parseCsvTokens(hrTagsText.value)
  const finalHrTags = hrTags.length ? hrTags : ['H&R', 'HR']
  return {
    ...form,
    exclude_tags: parseCsvTokens(excludeTagsText.value),
    exclude_domains: parseCsvTokens(excludeDomainsText.value),
    hr_tags: finalHrTags,
    hr_tag: finalHrTags[0] || 'H&R',
    hr_detail_verify_domains: parseCsvTokens(form.hr_detail_verify_domains),
    hr_site_rules: serializeHrRules(ruleRows.value, ruleComments.value, ruleRawExtras.value),
    max_delete_per_run: Math.max(1, Math.round(Number(form.max_delete_per_run) || 50)),
    after_complete_minutes: Math.max(0, Math.round(Number(form.after_complete_minutes) || 0)),
    min_seeding_hours: Math.max(0, Math.round(Number(form.min_seeding_hours) || 0)),
    min_ratio: Math.max(0, Number(form.min_ratio) || 0),
    default_hr_hours: Math.max(1, Math.round(Number(form.default_hr_hours) || 168)),
    hr_buffer_hours: Math.max(0, Number(form.hr_buffer_hours) || 0),
    default_hr_ratio: Math.max(0, Number(form.default_hr_ratio) || 0),
    hr_mode: form.hr_mode === 'all' ? 'all' : 'any',
    hr_unknown_site_policy: form.hr_unknown_site_policy === 'never_delete' ? 'never_delete' : 'default_rule',
    site_tag_prefix: String(form.site_tag_prefix || '').trim(),
    base_tag: String(form.base_tag || '').trim() || 'YOMUSE',
    add_media_tag: Boolean(form.add_media_tag),
    set_category: Boolean(form.set_category),
    dry_run: dryRun,
  }
}

const isDirty = computed(() => savedSnapshot.value !== '' && JSON.stringify(buildPayload(true)) !== savedSnapshot.value)

const previewItems = computed(() => {
  const rep = props.previewReport
  if (!rep) return []
  return [
    ...(rep.normal_candidates ?? []).map(i => ({ ...i, is_hr: false })),
    ...(rep.hr_released ?? []).map(i => ({ ...i, is_hr: true })),
  ]
})

watch(
  () => props.modelValue,
  open => {
    if (open) {
      activeTab.value = 'overview'
      hydrateFromPolicy(props.policy)
    }
  },
)

watch(
  () => props.policy,
  next => {
    if (props.modelValue && !isDirty.value) {
      hydrateFromPolicy(next)
    }
  },
  { deep: true },
)

watch(
  () => props.previewReport,
  rep => {
    if (rep && rep.dry_run && props.modelValue) {
      previewDialogOpen.value = true
    }
  },
)

function onSave() {
  const payload = buildPayload(true)
  emit('save-policy', payload)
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
    <VCard class="ym-butler-modal">
      <!-- Fixed Header -->
      <header class="ym-butler-head">
        <div class="ym-butler-brand">
          <div class="ym-butler-mark">QB</div>
          <div class="ym-butler-head-copy">
            <div class="ym-butler-title-row">
              <h2 class="ym-butler-title">QB 任务管家</h2>
              <span class="ym-ver-pill tabular-nums">v{{ status.version || '1.4.3' }}</span>
              <VChip size="x-small" :color="form.enabled ? 'success' : 'default'" variant="tonal">
                {{ form.enabled ? '定时巡检中' : '手动 / 演练' }}
              </VChip>
            </div>
            <div class="ym-butler-sub tabular-nums">
              上次巡检：{{ status.last_run?.time || '暂无' }}
              <template v-if="status.last_run?.summary"> · {{ status.last_run.summary }}</template>
            </div>
          </div>
        </div>
        <div class="ym-butler-actions">
          <VBtn
            size="small"
            color="default"
            variant="outlined"
            :loading="busyAction === 'refresh'"
            :disabled="busy"
            @click="emit('refresh-site-cache')"
          >
            核验站方 H&amp;R
          </VBtn>
          <VBtn
            size="small"
            color="primary"
            variant="tonal"
            :loading="busyAction === 'dry'"
            :disabled="busy"
            @click="emit('dry-run', buildPayload(true))"
          >
            模拟演练
          </VBtn>
          <VBtn
            size="small"
            color="error"
            variant="tonal"
            :loading="busyAction === 'run'"
            :disabled="busy"
            @click="emit('run-now', buildPayload(false))"
          >
            立即清理
          </VBtn>
          <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="emit('update:modelValue', false)" />
        </div>
      </header>

      <!-- Scrollable Body -->
      <div class="ym-butler-body">
        <div class="ym-butler-tabs-bar">
          <nav class="ym-segmented" role="tablist">
            <button type="button" class="ym-seg-btn" :class="{ 'is-active': activeTab === 'overview' }" @click="activeTab = 'overview'">
              监控总览
            </button>
            <button type="button" class="ym-seg-btn" :class="{ 'is-active': activeTab === 'hr' }" @click="activeTab = 'hr'">
              H&amp;R 与站点规则
            </button>
            <button type="button" class="ym-seg-btn" :class="{ 'is-active': activeTab === 'cleanup' }" @click="activeTab = 'cleanup'">
              基础清理与标签
            </button>
          </nav>
          <span class="ym-safety-pill">
            {{ form.delete_files ? '当前模式：删种并删除下载目录源文件' : '安全边界：仅删 qB 任务 · 完整保留本地文件' }}
          </span>
        </div>

        <div v-if="status.warnings?.length" class="ym-warn-banner">
          配置提示：{{ status.warnings.join('；') }}
        </div>

        <ButlerOverviewTab v-show="activeTab === 'overview'" :status="status" />
        <ButlerHrRulesTab
          v-show="activeTab === 'hr'"
          :form="form"
          :hr-tags-text="hrTagsText"
          :rule-rows="ruleRows"
          :sites="status.sites"
          @patch="Object.assign(form, $event)"
          @update:hr-tags-text="hrTagsText = $event"
          @update:rule-rows="ruleRows = $event"
        />
        <ButlerCleanupTab
          v-show="activeTab === 'cleanup'"
          :form="form"
          :exclude-tags-text="excludeTagsText"
          :exclude-domains-text="excludeDomainsText"
          @patch="Object.assign(form, $event)"
          @update:exclude-tags-text="excludeTagsText = $event"
          @update:exclude-domains-text="excludeDomainsText = $event"
        />
      </div>

      <!-- Fixed Footer -->
      <footer class="ym-butler-foot">
        <span class="ym-foot-note">
          {{ isDirty ? '存在未保存的策略修改，保存后定时巡检与站方核验将立即生效' : '策略已同步至 YOMUSE 本地配置' }}
        </span>
        <div class="ym-butler-actions">
          <VBtn v-if="isDirty" size="small" color="default" variant="text" :disabled="busy" @click="hydrateFromPolicy(policy)">
            还原改动
          </VBtn>
          <VBtn size="small" color="primary" variant="flat" :loading="busyAction === 'save'" :disabled="busy" @click="onSave">
            保存策略
          </VBtn>
        </div>
      </footer>
    </VCard>
  </VDialog>

  <!-- Dry-run Preview Sub-Dialog -->
  <VDialog v-model="previewDialogOpen" max-width="700" scrollable>
    <VCard v-if="previewReport" class="ym-tool-modal">
      <div class="ym-tool-modal-head">
        <div class="ym-tool-modal-heading">
          <h3 class="ym-tool-modal-title">模拟演练结果预览（未修改 qBittorrent）</h3>
          <p class="ym-tool-modal-sub tabular-nums">{{ previewReport.summary || '演练完成' }}</p>
        </div>
        <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="previewDialogOpen = false" />
      </div>
      <div class="ym-tool-modal-body">
        <div v-if="previewItems.length" class="ym-preview-list">
          <div v-for="item in previewItems" :key="item.hash" class="ym-preview-item">
            <div class="ym-preview-top">
              <VChip size="x-small" :color="item.is_hr ? 'success' : 'primary'" variant="tonal">
                {{ item.is_hr ? 'H&R 达标' : '非 H&R' }}
              </VChip>
              <strong class="ym-preview-name">{{ item.name }}</strong>
              <span v-if="item.site" class="ym-t-meta">{{ item.site }}</span>
            </div>
            <div class="ym-t-meta">{{ item.reason }}</div>
          </div>
        </div>
        <div v-else class="ym-preview-empty">
          本轮没有可删除候选任务，所有未满期、未入库或受保护任务均已安全保留。
        </div>
        <div v-if="previewReport.unused_tags?.length" class="ym-preview-tags">
          预计回收孤儿空标签（{{ previewReport.unused_tags.length }} 个）：{{ previewReport.unused_tags.join('、') }}
        </div>
      </div>
      <div class="ym-tool-modal-foot">
        <VSpacer />
        <VBtn size="small" color="default" variant="outlined" @click="previewDialogOpen = false">关闭</VBtn>
      </div>
    </VCard>
  </VDialog>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-butler-modal {
  display: flex;
  flex-direction: column;
  max-block-size: 86vh;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-modal);
  background: var(--ym-surface);
  overflow: hidden;
}

.ym-butler-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 16px 22px;
  border-bottom: 1px solid var(--ym-border);
  background: var(--ym-surface);
}

.ym-butler-brand {
  display: flex;
  align-items: center;
  gap: 12px;
  min-inline-size: 0;
}

.ym-butler-mark {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  inline-size: 38px;
  block-size: 38px;
  border-radius: 10px;
  background: var(--ym-primary-soft);
  color: var(--ym-primary);
  font-size: 0.875rem;
  font-weight: 800;
  letter-spacing: 0.04em;
}

.ym-butler-title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.ym-butler-title {
  margin: 0;
  color: var(--ym-ink);
  font-size: 1.05rem;
  font-weight: 700;
}

.ym-ver-pill {
  padding: 2px 7px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-pill);
  color: var(--ym-ink-muted);
  font-size: 0.7rem;
}

.ym-butler-sub {
  margin-top: 3px;
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}

.ym-butler-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.ym-butler-body {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  gap: 14px;
  overflow-y: auto;
  padding: 16px 22px;
}

.ym-butler-tabs-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.ym-segmented {
  display: inline-flex;
  padding: 3px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-ctrl);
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
  transition: background var(--ym-duration) var(--ym-ease), color var(--ym-duration) var(--ym-ease);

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
  border-radius: var(--ym-radius-pill);
  background: var(--ym-bg-subtle);
  color: var(--ym-ink-secondary);
  font-size: 0.73rem;
}

.ym-warn-banner {
  padding: 10px 14px;
  border: 1px solid var(--ym-warning);
  border-radius: var(--ym-radius-ctrl);
  background: var(--ym-warning-soft);
  color: var(--ym-ink);
  font-size: 0.78rem;
}

.ym-butler-foot {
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

.ym-preview-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ym-preview-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 10px 12px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-ctrl);
  background: var(--ym-bg-subtle);
}

.ym-preview-top {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.ym-preview-name {
  color: var(--ym-ink);
  font-size: 0.82rem;
}

.ym-preview-empty {
  padding: 20px 12px;
  color: var(--ym-ink-muted);
  font-size: 0.82rem;
  text-align: center;
}

.ym-preview-tags {
  padding: 10px 12px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-ctrl);
  background: var(--ym-primary-soft);
  color: var(--ym-ink-secondary);
  font-size: 0.78rem;
}
</style>

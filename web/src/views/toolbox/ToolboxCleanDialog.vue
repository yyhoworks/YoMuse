<script setup lang="ts">
import type { AutoCleanPolicy, AutoCleanReport } from './toolboxTypes'

const props = defineProps<{
  modelValue: boolean
  busy: boolean
  cleanPolicy: AutoCleanPolicy
  cleanReport: AutoCleanReport | null
}>()

const emit = defineEmits<{
  'update:modelValue': [open: boolean]
  'save-policy': [policy: AutoCleanPolicy]
  'run-clean': [policy: AutoCleanPolicy, dryRun: boolean]
}>()

const cleanForm = reactive<AutoCleanPolicy>({ ...props.cleanPolicy })
const excludeTagsInput = ref(props.cleanPolicy.exclude_tags.join(', '))

const hrModeOptions = [
  { title: '满足保种时长 或 分享率达标即结束 HR（推荐）', value: 'any' },
  { title: '保种时长 与 分享率必须同时达标（严格）', value: 'all' },
]

watch(
  () => props.modelValue,
  open => {
    if (open) {
      Object.assign(cleanForm, props.cleanPolicy)
      excludeTagsInput.value = (props.cleanPolicy.exclude_tags ?? []).join(', ')
    }
  },
)

function buildCleanPayload(dryRun: boolean): AutoCleanPolicy {
  const tags = excludeTagsInput.value
    .split(/[,，]/)
    .map(item => item.trim())
    .filter(Boolean)
  return {
    ...cleanForm,
    exclude_tags: tags,
    max_delete_per_run: Math.max(1, Math.round(Number(cleanForm.max_delete_per_run) || 10)),
    after_complete_minutes: Math.max(0, Math.round(Number(cleanForm.after_complete_minutes) || 0)),
    min_seeding_hours: Math.max(0, Math.round(Number(cleanForm.min_seeding_hours) || 0)),
    min_ratio: Math.max(0, Number(cleanForm.min_ratio) || 0),
    hr_tag: cleanForm.hr_tag.trim() || 'HR',
    default_hr_hours: Math.max(1, Math.round(Number(cleanForm.default_hr_hours) || 72)),
    default_hr_ratio: Math.max(0, Number(cleanForm.default_hr_ratio) || 0),
    hr_mode: cleanForm.hr_mode === 'all' ? 'all' : 'any',
    dry_run: dryRun,
  }
}
</script>

<template>
  <VDialog
    :model-value="modelValue"
    max-width="640"
    scrollable
    @update:model-value="emit('update:modelValue', $event)"
  >
    <VCard class="ym-tool-modal">
      <div class="ym-tool-modal-head">
        <div class="ym-tool-modal-heading">
          <h2 class="ym-tool-modal-title">保种安全清理</h2>
          <p class="ym-tool-modal-sub">qBittorrent 双轨策略 · 非 HR 快清与 HR 到期释放</p>
        </div>
        <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="emit('update:modelValue', false)" />
      </div>

      <div class="ym-tool-modal-body">
        <section class="ym-form-group">
          <div class="ym-group-title">自动巡检与防误删保护</div>
          <div class="ym-toggle-list">
            <div class="ym-toggle-row">
              <div class="ym-toggle-copy">
                <div class="ym-toggle-label">启用定时自动清理</div>
                <div class="ym-toggle-desc">每 10 分钟巡检一次，建议先试运行核对名单后再开启</div>
              </div>
              <VSwitch v-model="cleanForm.enabled" color="success" density="compact" hide-details />
            </div>
            <div class="ym-toggle-row">
              <div class="ym-toggle-copy">
                <div class="ym-toggle-label">仅清理已成功整理入库的种子</div>
                <div class="ym-toggle-desc">核对整理记录，避免尚未硬链接入库就被提前删掉源文件</div>
              </div>
              <VSwitch v-model="cleanForm.require_transferred" color="primary" density="compact" hide-details />
            </div>
            <div class="ym-toggle-row">
              <div class="ym-toggle-copy">
                <div class="ym-toggle-label">仅清理 YoMuse / MP 托管标签种子</div>
                <div class="ym-toggle-desc">手动添加到 qBittorrent 的个人种子不受影响</div>
              </div>
              <VSwitch v-model="cleanForm.mponly" color="primary" density="compact" hide-details />
            </div>
            <div class="ym-toggle-row">
              <div class="ym-toggle-copy">
                <div class="ym-toggle-label">跳过已暂停或停止的种子</div>
                <div class="ym-toggle-desc">保持手动暂停中的种子不被清理</div>
              </div>
              <VSwitch v-model="cleanForm.skip_paused" color="primary" density="compact" hide-details />
            </div>
            <div class="ym-toggle-row">
              <div class="ym-toggle-copy">
                <div class="ym-toggle-label">删种时同时删除下载目录源文件</div>
                <div class="ym-toggle-desc">硬链接模式下不会影响媒体库文件，请按需开启</div>
              </div>
              <VSwitch v-model="cleanForm.delete_files" color="error" density="compact" hide-details />
            </div>
          </div>
        </section>

        <section class="ym-form-group">
          <div class="ym-group-head">
            <span class="ym-group-title">非 HR 普通种子清理</span>
            <span class="ym-group-tip">设为 0 则不按完成分钟清理</span>
          </div>
          <div class="ym-field-grid ym-field-grid--2">
            <VTextField
              v-model.number="cleanForm.after_complete_minutes"
              label="完成后等待删除（分钟）"
              type="number"
              step="1"
              min="0"
              density="compact"
              variant="outlined"
              hide-details
            />
            <VTextField
              v-model.number="cleanForm.max_delete_per_run"
              label="单次最多清理（个）"
              type="number"
              step="1"
              min="1"
              density="compact"
              variant="outlined"
              hide-details
            />
          </div>
        </section>

        <section class="ym-form-group">
          <div class="ym-group-head">
            <span class="ym-group-title">HR 种子保护与到期释放</span>
            <span class="ym-group-tip">优先使用站点配置，未填时回退下方默认值</span>
          </div>
          <div class="ym-field-grid ym-field-grid--3">
            <VTextField v-model="cleanForm.hr_tag" label="HR 标签名" placeholder="HR" density="compact" variant="outlined" hide-details />
            <VTextField
              v-model.number="cleanForm.default_hr_hours"
              label="默认保种（小时）"
              type="number"
              step="1"
              min="1"
              density="compact"
              variant="outlined"
              hide-details
            />
            <VTextField
              v-model.number="cleanForm.default_hr_ratio"
              label="默认达标分享率"
              type="number"
              step="0.1"
              min="0"
              density="compact"
              variant="outlined"
              hide-details
            />
          </div>
          <div class="ym-field-stack">
            <VSelect v-model="cleanForm.hr_mode" :items="hrModeOptions" label="HR 结束判定模式" density="compact" variant="outlined" hide-details />
            <VTextField
              v-model="excludeTagsInput"
              label="永久排除标签（逗号分隔）"
              placeholder="例如 keep, 保种, 珍藏"
              density="compact"
              variant="outlined"
              hide-details
            />
          </div>
        </section>

        <div v-if="cleanReport" class="ym-tool-report">
          <div class="ym-tool-report-title">
            {{ cleanReport.dry_run ? '试运行预览结果（未删除任何种子）' : '清理执行结果' }}
          </div>
          <div class="ym-tool-report-nums tabular-nums">
            <span>已扫描 {{ cleanReport.scanned }}</span>
            <span>普通待删 {{ cleanReport.normal_candidates?.length ?? 0 }}</span>
            <span>HR 达标待删 {{ cleanReport.hr_released?.length ?? 0 }}</span>
            <span>HR 保护跳过 {{ cleanReport.skipped_hr }}</span>
            <span v-if="cleanReport.skipped_untransferred">未入库跳过 {{ cleanReport.skipped_untransferred }}</span>
            <span v-if="!cleanReport.dry_run">实际删除 {{ cleanReport.deleted }}</span>
          </div>
          <div v-if="cleanReport.normal_candidates?.length || cleanReport.hr_released?.length || cleanReport.hr_protected?.length" class="ym-report-list">
            <div v-for="item in (cleanReport.normal_candidates ?? []).slice(0, 5)" :key="`n-${item.hash}`" class="ym-report-row">
              <VChip size="x-small" color="primary" variant="tonal">普通待删</VChip>
              <span class="ym-report-name">{{ item.name }}</span>
              <span class="ym-report-reason">{{ item.reason }}</span>
            </div>
            <div v-for="item in (cleanReport.hr_released ?? []).slice(0, 5)" :key="`r-${item.hash}`" class="ym-report-row">
              <VChip size="x-small" color="success" variant="tonal">HR 达标</VChip>
              <span class="ym-report-name">{{ item.name }}</span>
              <span class="ym-report-reason">{{ item.reason }}</span>
            </div>
            <div v-for="item in (cleanReport.hr_protected ?? []).slice(0, 5)" :key="`p-${item.hash}`" class="ym-report-row">
              <VChip size="x-small" color="warning" variant="tonal">HR 保护</VChip>
              <span class="ym-report-name">{{ item.name }}</span>
              <span class="ym-report-reason">{{ item.reason }}</span>
            </div>
          </div>
        </div>
      </div>

      <div class="ym-tool-modal-foot">
        <VBtn size="small" color="default" variant="outlined" :disabled="busy" @click="emit('save-policy', buildCleanPayload(true))">
          保存默认策略
        </VBtn>
        <VSpacer />
        <VBtn size="small" color="primary" variant="tonal" :loading="busy" @click="emit('run-clean', buildCleanPayload(true), true)">
          试运行预览
        </VBtn>
        <VBtn size="small" color="error" variant="tonal" :loading="busy" @click="emit('run-clean', buildCleanPayload(false), false)">
          执行清理
        </VBtn>
      </div>
    </VCard>
  </VDialog>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-tool-report {
  padding: 14px 16px;
  border: 1px solid var(--ym-border-strong);
  border-radius: 14px;
  background: var(--ym-bg-subtle);
}

.ym-tool-report-title {
  margin-bottom: 6px;
  color: var(--ym-ink);
  font-size: 0.8125rem;
  font-weight: 650;
}

.ym-tool-report-nums {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  color: var(--ym-ink-secondary);
  font-size: 0.78125rem;
}

.ym-report-list {
  display: flex;
  flex-direction: column;
  gap: 7px;
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px solid var(--ym-border);
}

.ym-report-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  font-size: 0.75rem;
}

.ym-report-name {
  max-inline-size: 250px;
  overflow: hidden;
  color: var(--ym-ink);
  font-weight: 550;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-report-reason {
  color: var(--ym-ink-muted);
}
</style>

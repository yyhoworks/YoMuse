<script setup lang="ts">
import type { SubscribeGuardConfig } from './toolboxTypes'

const props = defineProps<{
  form: SubscribeGuardConfig
  trackerKeywordsText: string
  excludeTagsText: string
}>()

const emit = defineEmits<{
  'patch': [partial: Partial<SubscribeGuardConfig>]
  'update:trackerKeywordsText': [val: string]
  'update:excludeTagsText': [val: string]
}>()
</script>

<template>
  <div class="ym-tab-stack">
    <section class="ym-form-group">
      <div class="ym-group-head">
        <span class="ym-group-title">死种超时处理与安全边界</span>
        <span class="ym-group-tip">自动删种默认关闭，命中 H&amp;R 或排除标签永不自动删种</span>
      </div>

      <div class="ym-toggle-list">
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">超时卡死或 Tracker 异常时自动删除 qB 死种并换源</div>
            <div class="ym-toggle-desc">关闭时仅拉黑并触发换源重搜，不删除原 qB 任务</div>
          </div>
          <VSwitch
            :model-value="props.form.auto_delete_stalled"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { auto_delete_stalled: Boolean($event), delete_stalled_files: $event ? props.form.delete_stalled_files : false })"
          />
        </div>

        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">删死种时同时删除下载目录残留源文件（谨慎开启）</div>
            <div class="ym-toggle-desc">仅作用于未完成卡死任务；已做种或命中 H&amp;R 保护标签绝不触碰</div>
          </div>
          <VSwitch
            :model-value="props.form.delete_stalled_files"
            :disabled="!props.form.auto_delete_stalled"
            color="error"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { delete_stalled_files: Boolean($event) })"
          />
        </div>
      </div>

      <div class="ym-field-grid ym-field-grid--3">
        <VTextField
          :model-value="props.form.stall_hours"
          label="卡死超时阈值（小时）"
          type="number"
          min="1"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { stall_hours: Math.max(1, Number($event) || 12) })"
        />
        <VTextField
          :model-value="props.form.min_progress_delta"
          label="周期最小进度增量（%）"
          type="number"
          min="0"
          step="0.5"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { min_progress_delta: Math.max(0, Number($event) || 0) })"
        />
        <VTextField
          :model-value="props.form.blacklist_days"
          label="坏种拉黑防重下（天）"
          type="number"
          min="1"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { blacklist_days: Math.max(1, Number($event) || 7) })"
        />
      </div>

      <div class="ym-field-grid ym-field-grid--2">
        <VTextField
          :model-value="props.form.debounce_missing_cycles"
          label="手动删种连续缺失确认轮数"
          type="number"
          min="1"
          max="5"
          density="compact"
          variant="outlined"
          hint="设为 2 以上可防 qB 短暂断连误判为手动删种"
          persistent-hint
          @update:model-value="emit('patch', { debounce_missing_cycles: Math.max(1, Math.min(5, Number($event) || 1)) })"
        />
        <VTextField
          :model-value="props.excludeTagsText"
          label="绝不自动删除的排除标签（逗号分隔）"
          density="compact"
          variant="outlined"
          hint="自动合并「QB 任务管家」的 H&R 保护标签与排除标签"
          persistent-hint
          @update:model-value="emit('update:excludeTagsText', String($event ?? ''))"
        />
      </div>
    </section>

    <section class="ym-form-group">
      <div class="ym-group-head">
        <span class="ym-group-title">Tracker 死种响应关键字</span>
        <span class="ym-group-tip">每行一条关键字（忽略大小写），未完成种子 Tracker 消息命中即换源</span>
      </div>
      <VTextarea
        :model-value="props.trackerKeywordsText"
        rows="4"
        density="compact"
        variant="outlined"
        placeholder="unregistered&#10;not exist&#10;torrent deleted&#10;banned"
        hide-details
        @update:model-value="emit('update:trackerKeywordsText', String($event ?? ''))"
      />
    </section>
  </div>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-tab-stack {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
</style>

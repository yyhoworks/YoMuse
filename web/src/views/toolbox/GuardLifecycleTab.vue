<script setup lang="ts">
import type { SubscribeGuardConfig } from './toolboxTypes'

const props = defineProps<{
  form: SubscribeGuardConfig
}>()

const emit = defineEmits<{
  patch: [partial: Partial<SubscribeGuardConfig>]
}>()
</script>

<template>
  <div class="ym-tab-stack">
    <section class="ym-form-group">
      <div class="ym-group-head">
        <span class="ym-group-title">全局巡检与自动暂停唤醒（S 状态）</span>
        <span class="ym-group-tip">减少未开播与停播长间隔剧集的无效轮询</span>
      </div>

      <div class="ym-toggle-list">
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">启用追剧保护后台自动巡检</div>
            <div class="ym-toggle-desc">每 30 分钟按当前策略巡检所有订阅、在途下载任务与完结快照</div>
          </div>
          <VSwitch
            :model-value="props.form.enabled"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { enabled: Boolean($event) })"
          />
        </div>

        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">未上映 / 未开播自动暂停，临近开播自动恢复</div>
            <div class="ym-toggle-desc">读取 TMDB 上映日或季首播日，未到窗口自动挂 S，进入开播窗口自动恢复 R</div>
          </div>
          <VSwitch
            :model-value="props.form.pause_before_air"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { pause_before_air: Boolean($event) })"
          />
        </div>

        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">停播 / 周更长间隔自动暂停</div>
            <div class="ym-toggle-desc">剧集冬歇或两集播出间隔超过阈值时自动暂停，下集临近按时唤醒</div>
          </div>
          <VSwitch
            :model-value="props.form.pause_air_gap"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { pause_air_gap: Boolean($event) })"
          />
        </div>
      </div>

      <div class="ym-field-grid ym-field-grid--3">
        <VTextField
          :model-value="props.form.resume_before_air_days"
          label="开播前提前恢复（天）"
          type="number"
          min="0"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { resume_before_air_days: Math.max(0, Number($event) || 0) })"
        />
        <VTextField
          :model-value="props.form.air_gap_days"
          label="播出间隔暂停阈值（天）"
          type="number"
          min="3"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { air_gap_days: Math.max(3, Number($event) || 14) })"
        />
        <VTextField
          :model-value="props.form.idle_days"
          label="长期无更新自动休眠（天）"
          type="number"
          min="7"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { idle_days: Math.max(7, Number($event) || 45) })"
        />
      </div>
    </section>

    <section class="ym-form-group">
      <div class="ym-group-head">
        <span class="ym-group-title">完结守卫、下载待定（P）与加更复活</span>
        <span class="ym-group-tip">防止 TMDB 总集数漏填导致提前误完结</span>
      </div>

      <div class="ym-toggle-list">
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">下载中自动挂起「下载待定（P）」</div>
            <div class="ym-toggle-desc">检测到 qB 存在在途下载任务时暂停重复搜索，完成或入库后自动释放</div>
          </div>
          <VSwitch
            :model-value="props.form.download_pending"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { download_pending: Boolean($event) })"
          />
        </div>

        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">完结前观察守卫</div>
            <div class="ym-toggle-desc">普通剧集集齐后先观察数日；若观察期 TMDB 总集数增长则自动恢复追更</div>
          </div>
          <VSwitch
            :model-value="props.form.completion_guard"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { completion_guard: Boolean($event) })"
          />
        </div>

        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">完结后自动纠错（TMDB 加更自动复活订阅）</div>
            <div class="ym-toggle-desc">保存完结时集数快照并定期复查 TMDB，发现新增番外/加更集自动重建追更</div>
          </div>
          <VSwitch
            :model-value="props.form.auto_correct_completed"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { auto_correct_completed: Boolean($event) })"
          />
        </div>
      </div>

      <div class="ym-field-grid ym-field-grid--2">
        <VTextField
          :model-value="props.form.observe_days"
          label="完结前观察天数（天）"
          type="number"
          min="1"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { observe_days: Math.max(1, Number($event) || 3) })"
        />
        <VTextField
          :model-value="props.form.recheck_hours"
          label="完结快照复查周期（小时）"
          type="number"
          min="6"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { recheck_hours: Math.max(6, Number($event) || 24) })"
        />
      </div>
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

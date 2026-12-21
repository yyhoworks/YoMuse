<script setup lang="ts">
import ButlerSitePicker from './ButlerSitePicker.vue'
import { makeRuleId, parseCsvTokens } from './butlerHelpers'
import type { AutoCleanPolicy, HRRuleRow, SiteDirectoryEntry } from './toolboxTypes'

const props = defineProps<{
  form: AutoCleanPolicy
  hrTagsText: string
  ruleRows: HRRuleRow[]
  sites: SiteDirectoryEntry[]
}>()

const emit = defineEmits<{
  patch: [partial: Partial<AutoCleanPolicy>]
  'update:hrTagsText': [value: string]
  'update:ruleRows': [rows: HRRuleRow[]]
}>()

const hrModeOptions = [
  { title: '满足保种时长 或 分享率达标即结束 H&R（推荐）', value: 'any' },
  { title: '保种时长 与 分享率必须同时达标（严格）', value: 'all' },
]

const unknownSitePolicyOptions = [
  { title: '按全局默认保种时长 + 缓冲考核（默认）', value: 'default_rule' },
  { title: '未配置单站规则的 H&R 站点永不自动清理（保守）', value: 'never_delete' },
]

const unitOptions = [
  { title: '小时', value: 'h' },
  { title: '天', value: 'd' },
  { title: '分钟', value: 'm' },
]

const rowModeOptions = [
  { title: '仅时长', value: 'time' },
  { title: '或分享率', value: 'or' },
  { title: '且分享率', value: 'and' },
]

const primaryHrTag = computed(() => parseCsvTokens(props.hrTagsText)[0] || 'H&R')

function addHrRule() {
  emit('update:ruleRows', [
    ...props.ruleRows,
    { _id: makeRuleId(), pattern: '', duration: 72, unit: 'h', ratio: 0, mode: 'time' },
  ])
}

function updateHrRule(idx: number, patch: Partial<HRRuleRow>) {
  const next = props.ruleRows.map((row, i) => (i === idx ? { ...row, ...patch } : row))
  emit('update:ruleRows', next)
}

function removeHrRule(idx: number) {
  const next = [...props.ruleRows]
  next.splice(idx, 1)
  emit('update:ruleRows', next)
}
</script>

<template>
  <div class="ym-butler-stack">
    <!-- 1. H&R Core Switches -->
    <section class="ym-form-group">
      <div class="ym-group-head">
        <span class="ym-group-title">H&amp;R 识别与双重核验策略</span>
        <span class="ym-group-tip">入库辨别真/假 H&amp;R，删前再查站方页面，任一异常一律 fail-closed 保护</span>
      </div>
      <div class="ym-toggle-list">
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">下载时核验单种详情页 H&amp;R</div>
            <div class="ym-toggle-desc">推种时请求 1 次 details.php（隔离导航栏与 NFO），识别 H3/H5 与单种考核时长</div>
          </div>
          <VSwitch
            :model-value="form.hr_detail_verify_enabled"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { hr_detail_verify_enabled: Boolean($event) })"
          />
        </div>
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">启用 H&amp;R 满期自动清理</div>
            <div class="ym-toggle-desc">关闭时所有已识别的 H&amp;R 种子永久保留；开启后满足做种时长 + 安全缓冲才放行</div>
          </div>
          <VSwitch
            :model-value="form.hr_enabled"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { hr_enabled: Boolean($event) })"
          />
        </div>
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">满期清理前核验站方 H&amp;R 状态页</div>
            <div class="ym-toggle-desc">本地满期后删前核对 myhr.php / hnr.php（30 分钟凭据隔离缓存），未达标或分页未覆盖一律拦截</div>
          </div>
          <VSwitch
            :model-value="form.hr_site_verify_before_clean"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { hr_site_verify_before_clean: Boolean($event) })"
          />
        </div>
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">自动为 H&amp;R 种子补打 qBittorrent 标签</div>
            <div class="ym-toggle-desc">巡检或核验发现 H&amp;R 时自动写入主标签（当前为 <code>{{ primaryHrTag }}</code>）</div>
          </div>
          <VSwitch
            :model-value="form.hr_auto_tag"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { hr_auto_tag: Boolean($event) })"
          />
        </div>
      </div>
    </section>

    <!-- 2. Detail Verify Site Picker -->
    <ButlerSitePicker
      :domains="form.hr_detail_verify_domains"
      :sites="sites"
      @update:domains="emit('patch', { hr_detail_verify_domains: $event })"
    />

    <!-- 3. Structured Site H&R Rules Editor -->
    <section class="ym-form-group">
      <div class="ym-group-head">
        <div>
          <span class="ym-group-title">兜底站点 H&amp;R 考核规则（结构化编辑）</span>
          <div class="ym-group-tip">覆盖站点默认考核；保存后自动生成标准规则文本并保留注释行</div>
        </div>
        <VBtn size="x-small" color="primary" variant="tonal" prepend-icon="mdi-plus" @click="addHrRule">
          添加站点规则
        </VBtn>
      </div>

      <div v-if="ruleRows.length" class="ym-rule-list">
        <div v-for="(row, idx) in ruleRows" :key="row._id" class="ym-rule-row">
          <VTextField
            :model-value="row.pattern"
            label="域名或站名"
            placeholder="demo.example.test"
            density="compact"
            variant="outlined"
            hide-details
            @update:model-value="updateHrRule(idx, { pattern: String($event ?? '') })"
          />
          <VTextField
            :model-value="row.duration"
            label="最短做种"
            type="number"
            min="0"
            density="compact"
            variant="outlined"
            hide-details
            @update:model-value="updateHrRule(idx, { duration: Number($event) || 0 })"
          />
          <VSelect
            :model-value="row.unit"
            :items="unitOptions"
            label="单位"
            density="compact"
            variant="outlined"
            hide-details
            @update:model-value="updateHrRule(idx, { unit: $event === 'd' || $event === 'm' ? $event : 'h' })"
          />
          <VTextField
            :model-value="row.ratio"
            label="达标分享率"
            type="number"
            min="0"
            step="0.1"
            placeholder="0"
            density="compact"
            variant="outlined"
            hide-details
            @update:model-value="updateHrRule(idx, { ratio: Number($event) || 0 })"
          />
          <VSelect
            :model-value="row.mode"
            :items="rowModeOptions"
            label="模式"
            density="compact"
            variant="outlined"
            hide-details
            @update:model-value="updateHrRule(idx, { mode: $event === 'or' || $event === 'and' ? $event : 'time' })"
          />
          <VBtn icon="mdi-delete-outline" size="small" color="error" variant="text" aria-label="删除规则" @click="removeHrRule(idx)" />
        </div>
      </div>
      <div v-else class="ym-group-tip">
        尚未添加自定义规则行（将自动继承 YOMUSE 站点管理中的单站 H&amp;R 配置及下方全局兜底阈值）。
      </div>
    </section>

    <!-- 4. Default H&R Thresholds -->
    <section class="ym-form-group">
      <div class="ym-group-title">全局默认 H&amp;R 考核与安全缓冲</div>
      <div class="ym-field-grid ym-field-grid--4">
        <VTextField
          :model-value="hrTagsText"
          label="识别 H&R 标签（逗号分隔）"
          placeholder="H&R, HR"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('update:hrTagsText', String($event ?? ''))"
        />
        <VTextField
          :model-value="form.default_hr_hours"
          label="默认保种（小时）"
          type="number"
          min="1"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { default_hr_hours: Number($event) || 1 })"
        />
        <VTextField
          :model-value="form.hr_buffer_hours"
          label="安全缓冲（小时）"
          type="number"
          min="0"
          step="0.5"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { hr_buffer_hours: Number($event) || 0 })"
        />
        <VTextField
          :model-value="form.default_hr_ratio"
          label="默认达标分享率"
          type="number"
          min="0"
          step="0.1"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { default_hr_ratio: Number($event) || 0 })"
        />
      </div>
      <div class="ym-field-grid ym-field-grid--2">
        <VSelect
          :model-value="form.hr_mode"
          :items="hrModeOptions"
          label="默认 H&R 结束判定模式"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { hr_mode: $event === 'all' ? 'all' : 'any' })"
        />
        <VSelect
          :model-value="form.hr_unknown_site_policy"
          :items="unknownSitePolicyOptions"
          label="未配规则 H&R 站点策略"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { hr_unknown_site_policy: $event === 'never_delete' ? 'never_delete' : 'default_rule' })"
        />
      </div>
    </section>
  </div>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-butler-stack {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.ym-rule-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.ym-rule-row {
  display: grid;
  grid-template-columns: minmax(150px, 1.8fr) minmax(88px, 0.8fr) minmax(88px, 0.8fr) minmax(96px, 0.9fr) minmax(110px, 1fr) auto;
  align-items: center;
  gap: 8px;
}

.ym-field-grid--4 {
  grid-template-columns: repeat(4, minmax(0, 1fr));
}

@media (max-width: 820px) {
  .ym-field-grid--4,
  .ym-rule-row {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>

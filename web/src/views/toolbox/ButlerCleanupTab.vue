<script setup lang="ts">
import YmHelpTip from '@/components/YmHelpTip.vue'
import type { AutoCleanPolicy } from './toolboxTypes'

defineProps<{
  form: AutoCleanPolicy
  excludeTagsText: string
  excludeDomainsText: string
}>()

const emit = defineEmits<{
  patch: [partial: Partial<AutoCleanPolicy>]
  'update:excludeTagsText': [value: string]
  'update:excludeDomainsText': [value: string]
}>()
</script>

<template>
  <div class="ym-butler-stack">
    <!-- 1. Execution & Safety Guards -->
    <section class="ym-form-group">
      <div class="ym-group-head">
        <span class="ym-group-title">自动巡检与安全边界</span>
        <span class="ym-group-tip">建议先「模拟演练」再开启</span>
      </div>
      <div class="ym-toggle-list">
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">定时自动巡检（每 10 分钟）</div>
          </div>
          <VSwitch
            :model-value="form.enabled"
            color="success"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { enabled: Boolean($event) })"
          />
        </div>
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">
              仅清理已整理入库的种子
              <YmHelpTip text="核对整理历史，避免多集季包未完全入库就被误清。" />
            </div>
          </div>
          <VSwitch
            :model-value="form.require_transferred"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { require_transferred: Boolean($event) })"
          />
        </div>
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">
              仅管理托管标签种子
              <YmHelpTip text="手动添加到 qBittorrent 的个人种子不受影响。" />
            </div>
          </div>
          <VSwitch
            :model-value="form.mponly"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { mponly: Boolean($event) })"
          />
        </div>
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">跳过已暂停或停止的种子</div>
          </div>
          <VSwitch
            :model-value="form.skip_paused"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { skip_paused: Boolean($event) })"
          />
        </div>
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">同时删除本地源文件</div>
            <div class="ym-toggle-desc">关闭时仅删 qB 任务，保留本地文件与硬链接；软链接始终跳过</div>
          </div>
          <VSwitch
            :model-value="form.delete_files"
            color="error"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { delete_files: Boolean($event) })"
          />
        </div>
      </div>
    </section>

    <!-- 2. Non-HR Cleanup Thresholds -->
    <section class="ym-form-group">
      <div class="ym-group-head">
        <span class="ym-group-title">非 H&amp;R 清理与豁免</span>
        <span class="ym-group-tip">排除项优先于全部清理规则</span>
      </div>
      <div class="ym-field-grid ym-field-grid--3">
        <VTextField
          :model-value="form.after_complete_minutes"
          label="完成后等待（分钟）"
          type="number"
          min="0"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { after_complete_minutes: Number($event) || 0 })"
        />
        <VTextField
          :model-value="form.max_delete_per_run"
          label="单次最多清理（个）"
          type="number"
          min="1"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { max_delete_per_run: Number($event) || 1 })"
        />
        <VTextField
          :model-value="form.min_ratio"
          label="非 H&R 最低分享率"
          type="number"
          min="0"
          step="0.1"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { min_ratio: Number($event) || 0 })"
        />
      </div>
      <div class="ym-field-grid ym-field-grid--2">
        <VTextField
          :model-value="excludeTagsText"
          label="永久排除标签（逗号分隔）"
          placeholder="keep, 保种, 保留"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('update:excludeTagsText', String($event ?? ''))"
        />
        <VTextField
          :model-value="excludeDomainsText"
          label="永久排除站点域名或站名（逗号分隔）"
          placeholder="例如 archive.example.test, 珍藏站"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('update:excludeDomainsText', String($event ?? ''))"
        />
      </div>
    </section>

    <!-- 3. Push & Inventory Tag Management + Orphan Tag GC -->
    <section class="ym-form-group">
      <div class="ym-group-head">
        <span class="ym-group-title">标签与分类管理</span>
      </div>
      <div class="ym-field-grid ym-field-grid--2">
        <VTextField
          :model-value="form.base_tag"
          label="托管主标签（逗号分隔）"
          placeholder="YOMUSE"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { base_tag: String($event ?? '') })"
        />
        <VTextField
          :model-value="form.site_tag_prefix"
          label="站点标签前缀（可选）"
          placeholder="留空直接写站名，例如 PT-"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { site_tag_prefix: String($event ?? '') })"
        />
      </div>
      <div class="ym-toggle-list">
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">
              自动打来源站点标签
              <YmHelpTip text="推种时附加站名标签，巡检时按 Tracker 为存量任务补打。" />
            </div>
          </div>
          <VSwitch
            :model-value="form.site_tag_enabled"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { site_tag_enabled: Boolean($event) })"
          />
        </div>
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">推种时自动附加媒体类型标签</div>
          </div>
          <VSwitch
            :model-value="form.add_media_tag"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { add_media_tag: Boolean($event) })"
          />
        </div>
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">推种时自动写入 qBittorrent 分类</div>
          </div>
          <VSwitch
            :model-value="form.set_category"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { set_category: Boolean($event) })"
          />
        </div>
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">
              自动清理无任务空标签
              <YmHelpTip text="跳过内置、豁免、H&R 与近期新打标签，防止误删。" />
            </div>
          </div>
          <VSwitch
            :model-value="form.clean_unused_tags"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { clean_unused_tags: Boolean($event) })"
          />
        </div>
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
</style>

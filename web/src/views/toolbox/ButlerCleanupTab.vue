<script setup lang="ts">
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
        <span class="ym-group-tip">建议先在「模拟演练」中确认候选列表后再开启定时巡检</span>
      </div>
      <div class="ym-toggle-list">
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">启用定时自动巡检（每 10 分钟）</div>
            <div class="ym-toggle-desc">自动执行非 H&amp;R 清理、H&amp;R 满期释放、标签补打与孤儿空标签回收</div>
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
            <div class="ym-toggle-label">仅清理已成功整理入库的种子</div>
            <div class="ym-toggle-desc">核对 YOMUSE 整理历史，避免多集季包尚未完全硬链接入库就被提前清理</div>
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
            <div class="ym-toggle-label">仅管理 YOMUSE / MP 托管标签种子</div>
            <div class="ym-toggle-desc">开启后手动添加到 qBittorrent 的个人种子不受影响</div>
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
            <div class="ym-toggle-desc">兼容 qB 4.x paused* 与 5.x stopped*，校验/移动等不安全状态自动跳过</div>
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
            <div class="ym-toggle-label">删种时同时删除下载目录源文件（慎用）</div>
            <div class="ym-toggle-desc">默认关闭：仅删除 qB 任务、完整保留本地文件与硬链接；软链接整理自动拦截不删</div>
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
        <span class="ym-group-title">非 H&amp;R 普通任务清理与豁免</span>
        <span class="ym-group-tip">永久排除优先级高于所有清理规则</span>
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
        <span class="ym-group-title">推种与存量标签管理</span>
        <span class="ym-group-tip">统一管理推种打标、分类写入、存量补标与孤儿空标签清理（主标签同步 TORRENT_TAG）</span>
      </div>
      <div class="ym-field-grid ym-field-grid--2">
        <VTextField
          :model-value="form.base_tag"
          label="托管主标签（多个用逗号分隔）"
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
            <div class="ym-toggle-label">自动打来源站点中文名标签</div>
            <div class="ym-toggle-desc">推种时立即附加来源站名标签，巡检时通过完整 Tracker 反查为存量任务补打（不为待删任务无效打标）</div>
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
            <div class="ym-toggle-desc">订阅或搜索推种时按「电影 / 电视剧」自动附加标签</div>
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
            <div class="ym-toggle-label">推种时自动设置 qBittorrent 分类</div>
            <div class="ym-toggle-desc">推送至 qBittorrent 时同步写入对应媒体分类</div>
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
            <div class="ym-toggle-label">自动清理 qBittorrent 孤儿空标签</div>
            <div class="ym-toggle-desc">串行加锁并二次回读任务列表，自动跳过内置、豁免、H&amp;R 与近期新打标签</div>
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

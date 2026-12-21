<script setup lang="ts">
import type { SubscribeGuardConfig } from './toolboxTypes'

const props = defineProps<{
  form: SubscribeGuardConfig
}>()

const emit = defineEmits<{
  patch: [partial: Partial<SubscribeGuardConfig>]
}>()

const scopeOptions = [
  { title: '电影 + 电视剧全部', value: 'all' },
  { title: '仅电视剧', value: 'tv' },
  { title: '仅电影', value: 'movie' },
]
</script>

<template>
  <div class="ym-tab-stack">
    <section class="ym-form-group">
      <div class="ym-group-head">
        <span class="ym-group-title">自动洗版全生命周期</span>
        <span class="ym-group-tip">完结自动接棒洗版，超时自动收口避免长期空跑</span>
      </div>

      <div class="ym-toggle-list">
        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">普通订阅完结后自动创建洗版订阅</div>
            <div class="ym-toggle-desc">例如先追完 1080p 热播剧，完结观察通过后自动挂起 4K / HDR 洗版订阅</div>
          </div>
          <VSwitch
            :model-value="props.form.auto_create_wash"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { auto_create_wash: Boolean($event) })"
          />
        </div>

        <div class="ym-toggle-row">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">分集洗版集齐后自动提升为全季洗版</div>
            <div class="ym-toggle-desc">目标集数已齐且无进行中下载时切换为整季包优先</div>
          </div>
          <VSwitch
            :model-value="props.form.promote_full_season"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="emit('patch', { promote_full_season: Boolean($event) })"
          />
        </div>
      </div>

      <div class="ym-field-grid ym-field-grid--2">
        <VSelect
          :model-value="props.form.auto_wash_scope"
          :items="scopeOptions"
          label="自动创建洗版适用范围"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { auto_wash_scope: ($event as 'all' | 'tv' | 'movie') || 'all' })"
        />
      </div>

      <div class="ym-field-grid ym-field-grid--3">
        <VTextField
          :model-value="props.form.movie_wash_max_days"
          label="电影洗版时限（天）"
          type="number"
          min="1"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { movie_wash_max_days: Math.max(1, Number($event) || 14) })"
        />
        <VTextField
          :model-value="props.form.season_wash_max_days"
          label="全季洗版时限（天）"
          type="number"
          min="1"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { season_wash_max_days: Math.max(1, Number($event) || 30) })"
        />
        <VTextField
          :model-value="props.form.episode_wash_max_days"
          label="分集洗版时限（天）"
          type="number"
          min="1"
          density="compact"
          variant="outlined"
          hide-details
          @update:model-value="emit('patch', { episode_wash_max_days: Math.max(1, Number($event) || 21) })"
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

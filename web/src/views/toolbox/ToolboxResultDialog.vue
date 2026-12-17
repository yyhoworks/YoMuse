<script setup lang="ts">
import type { ToolResultRecord } from './toolboxTypes'

const props = defineProps<{
  record: ToolResultRecord | null
  busy: boolean
}>()

const emit = defineEmits<{
  'close': []
  'rerun': [toolId: string]
  'toggle-ignore': [label: string]
}>()

const filter = ref<'all' | 'ok' | 'skip' | 'error'>('all')
const keyword = ref('')

watch(
  () => props.record?.toolId,
  () => {
    filter.value = 'all'
    keyword.value = ''
  },
)

const counts = computed(() => {
  const items = props.record?.items ?? []
  return {
    all: items.length,
    ok: items.filter(i => i.status === 'ok').length,
    skip: items.filter(i => i.status === 'skip').length,
    error: items.filter(i => i.status === 'error').length,
  }
})

const filteredItems = computed(() => {
  const items = props.record?.items ?? []
  const kw = keyword.value.trim().toLowerCase()
  return items.filter(item => {
    if (filter.value !== 'all' && item.status !== filter.value) return false
    if (kw && !item.label.toLowerCase().includes(kw) && !item.detail.toLowerCase().includes(kw)) return false
    return true
  })
})
</script>

<template>
  <VDialog :model-value="record !== null" max-width="740" scrollable @update:model-value="!$event && emit('close')">
    <VCard v-if="record" class="ym-tool-modal">
      <div class="ym-tool-modal-head">
        <div class="ym-tool-modal-heading">
          <div class="ym-res-title-row">
            <h2 class="ym-tool-modal-title">{{ record.title }}</h2>
            <span class="ym-res-time tabular-nums">{{ record.time }}</span>
          </div>
          <p class="ym-tool-modal-sub">{{ record.summary }}</p>
        </div>
        <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="emit('close')" />
      </div>

      <div v-if="record.items.length > 0" class="ym-res-toolbar">
        <div class="ym-res-filters">
          <button type="button" class="ym-res-pill" :class="{ 'is-active': filter === 'all' }" @click="filter = 'all'">
            全部 ({{ counts.all }})
          </button>
          <button
            v-if="counts.ok > 0"
            type="button"
            class="ym-res-pill is-ok"
            :class="{ 'is-active': filter === 'ok' }"
            @click="filter = 'ok'"
          >
            成功 ({{ counts.ok }})
          </button>
          <button
            v-if="counts.skip > 0"
            type="button"
            class="ym-res-pill"
            :class="{ 'is-active': filter === 'skip' }"
            @click="filter = 'skip'"
          >
            无签到页 / 跳过 ({{ counts.skip }})
          </button>
          <button
            v-if="counts.error > 0"
            type="button"
            class="ym-res-pill is-err"
            :class="{ 'is-active': filter === 'error' }"
            @click="filter = 'error'"
          >
            失败 ({{ counts.error }})
          </button>
        </div>
        <input v-model="keyword" type="text" class="ym-res-search" placeholder="筛选名称或原因…" />
      </div>

      <div class="ym-res-body">
        <div v-if="record.items.length === 0" class="ym-res-empty">
          <VIcon
            :icon="record.level === 'error' ? 'mdi-alert-circle-outline' : 'mdi-check-circle-outline'"
            :color="record.level === 'error' ? 'error' : 'success'"
            size="28"
          />
          <div class="ym-res-empty-text">{{ record.summary }}</div>
        </div>

        <div v-else-if="filteredItems.length === 0" class="ym-res-empty">
          <div class="ym-res-empty-text">当前筛选条件下暂无记录</div>
        </div>

        <div v-else class="ym-res-grid">
          <div
            v-for="item in filteredItems"
            :key="item.key"
            class="ym-res-card"
            :class="{ 'is-ignored': item.ignored }"
          >
            <div class="ym-res-card-top">
              <span class="ym-res-card-name" :title="item.label">{{ item.label }}</span>
              <VChip
                size="x-small"
                :color="item.ignored ? 'default' : item.status === 'ok' ? 'success' : item.status === 'error' ? 'error' : 'default'"
                variant="tonal"
              >
                {{ item.ignored ? '已忽略' : item.badge }}
              </VChip>
            </div>
            <div class="ym-res-card-bot">
              <span class="ym-res-card-msg" :title="item.detail">{{ item.detail }}</span>
              <button
                v-if="item.ignorable"
                type="button"
                class="ym-res-ignore-btn"
                :class="{ 'is-on': item.ignored }"
                @click="emit('toggle-ignore', item.label)"
              >
                {{ item.ignored ? '恢复签到' : '忽略签到' }}
              </button>
            </div>
          </div>
        </div>
      </div>

      <div class="ym-tool-modal-foot">
        <span v-if="record.hintText" class="ym-res-foot-hint">{{ record.hintText }}</span>
        <VSpacer />
        <VBtn size="small" color="default" variant="text" :disabled="busy" @click="emit('close')">关闭</VBtn>
        <VBtn
          v-if="record.rerunLabel"
          size="small"
          color="primary"
          variant="flat"
          :loading="busy"
          @click="emit('rerun', record.toolId)"
        >
          {{ record.rerunLabel }}
        </VBtn>
      </div>
    </VCard>
  </VDialog>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-res-title-row {
  display: flex;
  align-items: baseline;
  gap: 10px;
}

.ym-res-time {
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}

.ym-res-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 12px 24px;
  border-bottom: 1px solid var(--ym-border);
  background: var(--ym-bg-subtle);
}

.ym-res-filters {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.ym-res-pill {
  padding: 5px 11px;
  border: 1px solid var(--ym-border);
  border-radius: 999px;
  background: var(--ym-surface);
  color: var(--ym-ink-secondary);
  font-size: 0.75rem;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ym-border-strong);
    color: var(--ym-ink);
  }

  &.is-active {
    border-color: var(--mp-primary-border);
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
  }

  &.is-ok.is-active {
    border-color: var(--mp-success-border);
    background: var(--ym-success-soft);
    color: var(--ym-success);
  }

  &.is-err.is-active {
    border-color: var(--mp-destructive-border);
    background: var(--ym-danger-soft);
    color: var(--mp-destructive-fg);
  }
}

.ym-res-search {
  inline-size: 185px;
  block-size: 32px;
  padding: 0 11px;
  border: 1px solid var(--ym-border-strong);
  border-radius: 9px;
  background: var(--ym-bg);
  color: var(--ym-ink);
  font-size: 0.78125rem;
  outline: none;

  &:focus {
    border-color: var(--ym-primary);
  }
}

.ym-res-body {
  padding: 16px 24px;
  max-block-size: 440px;
  overflow-y: auto;
}

.ym-res-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 36px 16px;
  text-align: center;
}

.ym-res-empty-text {
  color: var(--ym-ink-secondary);
  font-size: 0.84375rem;
}

.ym-res-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.ym-res-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 11px 13px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-bg-subtle);
  transition: border-color 140ms ease;

  &:hover {
    border-color: var(--ym-border-strong);
  }

  &.is-ignored {
    opacity: 0.58;
  }
}

.ym-res-card-top,
.ym-res-card-bot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.ym-res-card-name {
  overflow: hidden;
  color: var(--ym-ink);
  font-size: 0.84375rem;
  font-weight: 650;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-res-card-msg {
  overflow: hidden;
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-res-ignore-btn {
  flex-shrink: 0;
  padding: 2px 6px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--ym-ink-muted);
  font-size: 0.71875rem;
  cursor: pointer;

  &:hover {
    background: var(--ym-surface-2);
    color: var(--ym-ink);
  }

  &.is-on {
    color: var(--ym-primary);
  }
}

.ym-res-foot-hint {
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}

@media (max-width: 640px) {
  .ym-res-grid {
    grid-template-columns: 1fr;
  }
}
</style>

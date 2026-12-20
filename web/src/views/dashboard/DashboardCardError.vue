<script setup lang="ts">
const props = withDefaults(
  defineProps<{
    mode?: 'inline' | 'stale'
    title?: string
    subtitle?: string
    loading?: boolean
  }>(),
  {
    mode: 'inline',
    title: '状态拉取失败',
    subtitle: '',
    loading: false,
  },
)

const emit = defineEmits<{
  retry: []
}>()
</script>

<template>
  <button
    v-if="props.mode === 'stale'"
    type="button"
    class="ym-card-stale-pill"
    :disabled="props.loading"
    aria-label="刷新失败，点击重试"
    @click="emit('retry')"
  >
    <span class="ym-card-err-dot is-warn" aria-hidden="true" />
    <span>{{ props.loading ? '重试中...' : '刷新失败 · 重试' }}</span>
  </button>

  <div v-else class="ym-card-err-box" role="alert">
    <div class="ym-card-err-copy">
      <span class="ym-card-err-dot is-danger" aria-hidden="true" />
      <div class="ym-card-err-text">
        <div class="ym-card-err-title">{{ props.title }}</div>
        <div v-if="props.subtitle" class="ym-card-err-sub">{{ props.subtitle }}</div>
      </div>
    </div>
    <VBtn
      size="x-small"
      variant="tonal"
      color="primary"
      :loading="props.loading"
      @click="emit('retry')"
    >
      重试
    </VBtn>
  </div>
</template>

<style lang="scss" scoped>
.ym-card-stale-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 9px;
  border: 1px solid color-mix(in srgb, var(--ym-warning) 34%, transparent);
  border-radius: 999px;
  background: color-mix(in srgb, var(--ym-warning) 14%, transparent);
  color: var(--ym-warning);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 600;
  line-height: 1.3;
  cursor: pointer;
  white-space: nowrap;
  transition: background 150ms ease, border-color 150ms ease;

  &:hover:not(:disabled) {
    background: color-mix(in srgb, var(--ym-warning) 22%, transparent);
    border-color: color-mix(in srgb, var(--ym-warning) 48%, transparent);
  }

  &:disabled {
    cursor: wait;
  }
}

.ym-card-err-box {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  inline-size: 100%;
  padding: 12px 14px;
  border: 1px solid color-mix(in srgb, var(--ym-danger) 30%, transparent);
  border-radius: 12px;
  background: color-mix(in srgb, var(--ym-danger) 10%, transparent);
}

.ym-card-err-copy {
  display: flex;
  align-items: center;
  gap: 10px;
  min-inline-size: 0;
}

.ym-card-err-dot {
  inline-size: 7px;
  block-size: 7px;
  border-radius: 999px;
  flex-shrink: 0;

  &.is-danger {
    background: var(--ym-danger);
  }

  &.is-warn {
    background: var(--ym-warning);
  }
}

.ym-card-err-text {
  min-inline-size: 0;
}

.ym-card-err-title {
  color: var(--ym-ink);
  font-size: var(--ym-text-sm, 13px);
  font-weight: 600;
  line-height: 1.35;
}

.ym-card-err-sub {
  margin-block-start: 2px;
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  line-height: 1.35;
}
</style>

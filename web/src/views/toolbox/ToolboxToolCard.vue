<script setup lang="ts">
defineProps<{
  icon: string
  tone: 'sky' | 'emerald' | 'amber' | 'rose' | 'slate'
  name: string
  meta: string
  description: string
  badgeText: string
  badgeColor: string
  originTag?: string
  stateText: string
  enabled: boolean
  saving?: boolean
}>()

const emit = defineEmits<{
  enable: []
}>()
</script>

<template>
  <VCard class="ym-tool-card" :class="{ 'is-disabled': !enabled }">
    <div class="ym-tool-head">
      <div class="ym-tool-icon" :class="`ym-tool-icon--${tone}`">
        <VIcon :icon="icon" size="21" />
      </div>
      <div class="ym-tool-titles">
        <div class="ym-tool-name-row">
          <span class="ym-tool-name">{{ name }}</span>
          <span v-if="originTag" class="ym-tool-origin-tag">{{ originTag }}</span>
        </div>
        <div class="ym-tool-meta">{{ meta }}</div>
      </div>
      <VChip size="x-small" :color="enabled ? badgeColor : 'default'" variant="tonal">
        {{ enabled ? badgeText : '已停用' }}
      </VChip>
    </div>

    <p class="ym-tool-desc">{{ description }}</p>

    <div v-if="$slots.caps" class="ym-tool-caps">
      <slot name="caps" />
    </div>

    <div class="ym-tool-foot">
      <span class="ym-tool-state tabular-nums">{{ stateText }}</span>
      <div class="ym-tool-actions">
        <VBtn
          v-if="!enabled"
          size="small"
          color="primary"
          variant="outlined"
          :loading="saving"
          @click="emit('enable')"
        >
          重新启用
        </VBtn>
        <slot name="actions" />
      </div>
    </div>
  </VCard>
</template>

<style scoped lang="scss">
.ym-tool-card {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 20px 22px;
  transition: border-color 160ms var(--ym-ease, ease), background-color 160ms var(--ym-ease, ease);

  &:hover {
    border-color: var(--ym-border-strong);
  }

  &.is-disabled {
    border-style: dashed;
    background: var(--ym-surface-2);

    .ym-tool-name,
    .ym-tool-desc {
      color: var(--ym-ink-muted);
    }
  }
}

.ym-tool-head {
  display: flex;
  align-items: center;
  gap: 13px;
}

.ym-tool-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  inline-size: 42px;
  block-size: 42px;
  border-radius: 12px;
  flex-shrink: 0;

  &--sky {
    border: 1px solid var(--mp-primary-border);
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
  }

  &--emerald {
    border: 1px solid var(--mp-success-border);
    background: var(--ym-success-soft);
    color: var(--ym-success);
  }

  &--amber {
    border: 1px solid var(--mp-warning-border);
    background: var(--ym-warning-soft);
    color: var(--ym-warning);
  }

  &--rose {
    border: 1px solid var(--mp-destructive-border);
    background: var(--ym-danger-soft);
    color: var(--mp-destructive-fg);
  }

  &--slate {
    border: 1px solid var(--ym-border-strong);
    background: var(--ym-surface-2);
    color: var(--ym-ink-secondary);
  }
}

.ym-tool-titles {
  flex: 1;
  min-inline-size: 0;
}

.ym-tool-name-row {
  display: flex;
  align-items: center;
  gap: 6px;
  min-inline-size: 0;
}

.ym-tool-name {
  color: var(--ym-ink);
  font-size: 0.96875rem;
  font-weight: 680;
  letter-spacing: -0.01em;
  line-height: 1.3;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-tool-origin-tag {
  flex-shrink: 0;
  padding: 1px 6px;
  border: 1px solid var(--ym-border-strong);
  border-radius: 6px;
  background: var(--ym-surface-2);
  color: var(--ym-ink-muted);
  font-size: 0.6875rem;
  font-weight: 620;
}

.ym-tool-meta {
  margin-top: 3px;
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
  line-height: 1.3;
}

.ym-tool-desc {
  margin: 0;
  color: var(--ym-ink-secondary);
  font-size: 0.84375rem;
  line-height: 1.62;
}

.ym-tool-caps {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;

  :deep(.ym-cap-pill) {
    padding: 2px 8px;
    border: 1px solid var(--ym-border);
    border-radius: 6px;
    background: var(--ym-bg-subtle);
    color: var(--ym-ink-muted);
    font-family: var(--ym-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
    font-size: 0.7rem;
  }

  :deep(.ym-cap-pill--ev) {
    border-color: var(--ym-border-strong);
    background: var(--ym-success-soft);
    color: var(--ym-success);
  }

  :deep(.ym-cap-pill--hook) {
    border-color: var(--ym-border-strong);
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
  }

  :deep(.ym-cap-pill--perm) {
    border-color: var(--ym-border-strong);
    background: var(--ym-warning-soft);
    color: var(--ym-warning);
  }

  :deep(.ym-cap-pill--danger) {
    border-color: var(--mp-destructive-border);
    background: var(--ym-danger-soft);
    color: var(--mp-destructive-fg);
  }
}

.ym-tool-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-top: auto;
  padding-top: 14px;
  border-top: 1px solid var(--ym-border);
}

.ym-tool-state {
  color: var(--ym-ink-muted);
  font-size: 0.78125rem;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.ym-tool-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;

  :deep(.v-btn) {
    min-block-size: 32px;
    padding-inline: 12px;
    font-size: 0.8125rem;
  }
}
</style>

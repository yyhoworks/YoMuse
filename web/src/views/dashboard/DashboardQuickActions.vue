<script setup lang="ts">
import { useShortcutTools } from '@/composables/useShortcutTools'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
const { visibleShortcuts, openShortcutDialog } = useShortcutTools()
</script>

<template>
  <VCard class="dashboard-quick-card dashboard-grid-fill">
    <div class="dashboard-quick-strip">
      <span class="dashboard-quick-lead">
        <VIcon icon="mdi-flash-outline" size="15" color="primary" />
        <span>{{ t('dashboard.quickActions.title') }}</span>
      </span>

      <div class="dashboard-quick-pills">
        <button
          v-for="action in visibleShortcuts"
          :key="action.dialog"
          type="button"
          class="dashboard-quick-pill dashboard-grid-no-drag"
          @click="openShortcutDialog(action)"
        >
          <VIcon :icon="action.icon" size="15" />
          <span>{{ action.title }}</span>
        </button>
      </div>
    </div>
  </VCard>
</template>

<style lang="scss" scoped>
.dashboard-quick-card {
  display: flex;
  flex-direction: column;
  block-size: 100%;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card, 14px);
  background: var(--ym-surface);
}

.dashboard-quick-strip {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  padding: 10px 14px;
}

.dashboard-quick-lead {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding-inline-end: 10px;
  border-inline-end: 1px solid var(--ym-border);
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 650;
  white-space: nowrap;
}

.dashboard-quick-pills {
  display: flex;
  flex: 1 1 auto;
  flex-wrap: wrap;
  gap: 8px;
}

.dashboard-quick-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5.5px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 999px;
  background: var(--ym-surface-2);
  color: var(--ym-ink-secondary);
  font-size: var(--ym-text-xs, 12px);
  font-weight: 560;
  white-space: nowrap;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ym-primary);
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
  }

  &:focus-visible {
    outline: 2px solid var(--ym-primary);
    outline-offset: 2px;
  }
}
</style>

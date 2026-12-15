<script lang="ts" setup>
import type { ShellTelemetry } from '@/composables/useShellTelemetry'

defineProps<{
  telemetry: ShellTelemetry
  collapsed?: boolean
}>()
</script>

<template>
  <RouterLink to="/strm" class="ym-engine-card" :class="{ 'is-collapsed': collapsed }">
    <template v-if="collapsed">
      <span class="ym-engine-dot" :class="{ 'is-offline': !telemetry.online }" />
    </template>
    <template v-else>
      <div class="ym-engine-row">
        <span class="ym-engine-title">单容器引擎</span>
        <span class="ym-engine-state ym-mono" :class="{ 'is-offline': !telemetry.online }">
          {{ telemetry.online ? 'ONLINE' : 'OFFLINE' }}
        </span>
      </div>
      <div class="ym-engine-meta ym-mono tabular-nums">
        RAM {{ telemetry.ramMB > 0 ? `${telemetry.ramMB}MB` : '--' }} · {{ telemetry.channelsReady }} 通道
      </div>
    </template>
  </RouterLink>
</template>

<style lang="scss" scoped>
.ym-engine-card {
  display: block;
  padding: 10px 11px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-surface-2);
  color: var(--ym-ink);
  font-size: 11.5px;
  text-decoration: none;
  transition: border-color var(--ym-duration) var(--ym-ease);

  &:hover {
    border-color: var(--ym-border-strong);
  }

  &.is-collapsed {
    display: flex;
    justify-content: center;
    padding: 10px 0;
  }
}

.ym-engine-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-weight: 650;
}

.ym-engine-state {
  color: var(--ym-success);
  font-size: 10.5px;
  font-weight: 700;
  letter-spacing: 0.04em;

  &.is-offline {
    color: var(--ym-danger);
  }
}

.ym-engine-meta {
  margin-block-start: 4px;
  color: var(--ym-ink-muted);
  font-size: 11px;
}

.ym-engine-dot {
  display: inline-block;
  border-radius: 999px;
  background: var(--ym-success);
  block-size: 8px;
  inline-size: 8px;

  &.is-offline {
    background: var(--ym-danger);
  }
}
</style>

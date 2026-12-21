<script lang="ts" setup>
import type { ShellTelemetry } from '@/composables/useShellTelemetry'

const props = defineProps<{
  telemetry: ShellTelemetry
  collapsed?: boolean
  strmEnabled?: boolean
}>()

const targetRoute = computed(() => (props.strmEnabled === false ? '/toolbox' : '/strm'))

const tooltipText = computed(() => {
  const status = props.telemetry.online ? '运行正常' : '连接异常'
  const ch =
    props.strmEnabled !== false && props.telemetry.channelsReady > 0
      ? ` · ${props.telemetry.channelsReady} 个网盘通道在线`
      : ''
  return `${status}${ch}`
})
</script>

<template>
  <RouterLink
    :to="targetRoute"
    class="ym-engine-bar"
    :class="{ 'is-collapsed': collapsed }"
    :title="tooltipText"
  >
    <span class="ym-engine-left">
      <span class="ym-engine-dot" :class="{ 'is-offline': !telemetry.online }" />
      <span v-if="!collapsed" class="ym-engine-label">
        {{ telemetry.online ? '运行正常' : '连接异常' }}
      </span>
    </span>
    <span v-if="!collapsed && telemetry.version" class="ym-engine-ver ym-mono tabular-nums">
      {{ telemetry.version }}
    </span>
  </RouterLink>
</template>

<style lang="scss" scoped>
.ym-engine-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 11px 6px 3px;
  border-block-start: 1px solid var(--ym-border);
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  text-decoration: none;
  transition: color 140ms ease;

  &:hover {
    color: var(--ym-ink);
  }

  &.is-collapsed {
    justify-content: center;
    padding: 10px 0 2px;
  }
}

.ym-engine-left {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-inline-size: 0;
}

.ym-engine-label {
  font-weight: 550;
  white-space: nowrap;
}

.ym-engine-ver {
  color: var(--ym-ink-muted);
  font-size: var(--ym-text-xs, 12px);
  opacity: 0.85;
}

.ym-engine-dot {
  display: inline-block;
  flex-shrink: 0;
  inline-size: 8px;
  block-size: 8px;
  border-radius: 999px;
  background: var(--ym-success);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--ym-success) 20%, transparent);

  &.is-offline {
    background: var(--ym-danger);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--ym-danger) 20%, transparent);
  }
}
</style>

<script setup lang="ts">
withDefaults(
  defineProps<{
    text: string
    location?: 'top' | 'bottom' | 'start' | 'end'
    maxWidth?: number
  }>(),
  {
    location: 'top',
    maxWidth: 280,
  },
)
</script>

<template>
  <VTooltip :location="location" :max-width="maxWidth" open-on-click>
    <template #activator="{ props: tipProps }">
      <button
        v-bind="tipProps"
        type="button"
        class="ym-help-tip"
        :aria-label="text"
        @click.stop
      >
        ?
      </button>
    </template>
    <span>{{ text }}</span>
  </VTooltip>
</template>

<style lang="scss" scoped>
.ym-help-tip {
  display: inline-grid;
  flex-shrink: 0;
  border: 1px solid var(--ym-border-strong);
  border-radius: 999px;
  background: var(--ym-surface-2);
  block-size: 16px;
  color: var(--ym-ink-muted);
  cursor: pointer;
  font-size: 10.5px;
  font-weight: 700;
  inline-size: 16px;
  line-height: 1;
  padding: 0;
  place-items: center;
  transition:
    border-color 150ms cubic-bezier(0.22, 1, 0.36, 1),
    color 150ms cubic-bezier(0.22, 1, 0.36, 1),
    background-color 150ms cubic-bezier(0.22, 1, 0.36, 1);

  &:hover {
    border-color: var(--ym-primary);
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
  }

  &:focus-visible {
    border-color: var(--ym-primary);
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
    outline: 2px solid var(--ym-primary);
    outline-offset: 2px;
  }
}
</style>

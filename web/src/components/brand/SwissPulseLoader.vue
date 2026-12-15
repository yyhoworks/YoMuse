<script setup lang="ts">
import { computed } from 'vue'

interface Props {
  size?: number | string
  label?: string
  inline?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  size: 28,
  label: '',
  inline: false,
})

const pixelSize = computed(() => (typeof props.size === 'number' ? `${props.size}px` : props.size))
</script>

<template>
  <span class="ym-pulse-loader" :class="{ 'ym-pulse-loader--inline': inline }" role="status" :aria-label="label || '加载中'">
    <svg
      xmlns="http://www.w3.org/2000/svg"
      viewBox="0 0 64 64"
      fill="none"
      class="ym-pulse-loader__svg"
      :style="{ width: pixelSize, height: pixelSize }"
      aria-hidden="true"
    >
      <rect class="ym-loader-bar b1" x="13.75" y="18" width="6.5" height="28" rx="3.25" fill="var(--ym-col-1, #f5f5f7)" />
      <rect class="ym-loader-bar b2" x="23.75" y="24" width="6.5" height="22" rx="3.25" fill="var(--ym-col-2, #94a3b8)" />
      <rect class="ym-loader-bar b3" x="33.75" y="24" width="6.5" height="22" rx="3.25" fill="var(--ym-col-3, #34d399)" />
      <rect class="ym-loader-bar b4" x="43.75" y="28" width="6.5" height="18" rx="3.25" fill="var(--ym-col-4, #38bdf8)" />
      <circle class="ym-loader-dot" cx="47" cy="20.5" r="3.4" fill="var(--ym-col-4, #38bdf8)" />
    </svg>
    <span v-if="label" class="ym-pulse-loader__label">{{ label }}</span>
  </span>
</template>

<style scoped>
.ym-pulse-loader {
  display: inline-flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
}

.ym-pulse-loader--inline {
  flex-direction: row;
  gap: 6px;
}

.ym-pulse-loader__svg {
  display: block;
  flex-shrink: 0;
}

.ym-pulse-loader__label {
  font-family: var(--font-mono, ui-monospace, monospace);
  font-size: 12px;
  color: var(--ym-ink-muted, #8892a4);
  font-variant-numeric: tabular-nums;
}

@keyframes ymColWave {
  0%,
  100% {
    transform: scaleY(0.55);
    opacity: 0.7;
  }

  50% {
    transform: scaleY(1);
    opacity: 1;
  }
}

@keyframes ymDotPulse {
  0%,
  100% {
    opacity: 0.45;
    transform: scale(0.86);
  }

  50% {
    opacity: 1;
    transform: scale(1.12);
  }
}

.ym-loader-bar {
  transform-box: fill-box;
  transform-origin: center bottom;
  animation: ymColWave 1.3s ease-in-out infinite;
}

.ym-loader-bar.b2 {
  animation-delay: 0.16s;
}

.ym-loader-bar.b3 {
  animation-delay: 0.32s;
}

.ym-loader-bar.b4 {
  animation-delay: 0.48s;
}

.ym-loader-dot {
  transform-box: fill-box;
  transform-origin: center;
  animation: ymDotPulse 1.3s ease-in-out infinite;
}

@media (prefers-reduced-motion: reduce) {
  .ym-loader-bar,
  .ym-loader-dot {
    animation: none;
    opacity: 1;
    transform: none;
  }
}
</style>

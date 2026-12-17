<script setup lang="ts">
import { computed } from 'vue'

interface Props {
  variant?: 'main' | 'symbol' | 'mono'
  layout?: 'horizontal' | 'vertical' | 'icon-only'
  showWordmark?: boolean
  iconSize?: number | string
  wordmarkHeight?: number | string
  gap?: number | string
  decorative?: boolean
  colorScheme?: 'dark' | 'light'
  animated?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  variant: 'main',
  layout: 'horizontal',
  showWordmark: true,
  iconSize: 26,
  wordmarkHeight: 13.5,
  gap: 9,
  decorative: false,
  colorScheme: undefined,
  animated: false,
})

const effectiveIconSize = computed(() =>
  typeof props.iconSize === 'number' ? `${props.iconSize}px` : props.iconSize,
)
const effectiveWordmarkHeight = computed(() =>
  typeof props.wordmarkHeight === 'number' ? `${props.wordmarkHeight}px` : props.wordmarkHeight,
)
const effectiveGap = computed(() => (typeof props.gap === 'number' ? `${props.gap}px` : props.gap))
const rendersWordmark = computed(() => props.showWordmark && props.layout !== 'icon-only')
</script>

<template>
  <span
    class="ym-brand-logo"
    :class="[`ym-brand-logo--${layout}`, `ym-brand-logo--${variant}`, { 'ym-brand-logo--animated': animated }]"
    :style="{ gap: effectiveGap }"
    :role="decorative ? undefined : 'img'"
    :aria-label="decorative ? undefined : 'YOMUSE'"
    :aria-hidden="decorative ? 'true' : undefined"
  >
    <!-- Swiss Columns App Icon (64x64 Grid) -->
    <svg
      xmlns="http://www.w3.org/2000/svg"
      viewBox="0 0 64 64"
      fill="none"
      class="ym-brand-logo__mark"
      :style="{ width: effectiveIconSize, height: effectiveIconSize }"
      aria-hidden="true"
    >
      <rect
        v-if="variant === 'main'"
        x="4"
        y="4"
        width="56"
        height="56"
        rx="15"
        fill="#111318"
        stroke="#ffffff"
        stroke-opacity="0.16"
        stroke-width="1.5"
      />
      <rect
        class="ym-col-bar ym-col-bar--1"
        x="13.75"
        y="18"
        width="6.5"
        height="28"
        rx="3.25"
        :fill="variant === 'mono' ? 'currentColor' : variant === 'symbol' && colorScheme === 'light' ? '#111318' : '#f5f5f7'"
      />
      <rect
        class="ym-col-bar ym-col-bar--2"
        x="23.75"
        y="24"
        width="6.5"
        height="22"
        rx="3.25"
        :fill="variant === 'mono' ? 'currentColor' : variant === 'symbol' && colorScheme === 'light' ? '#64748b' : '#94a3b8'"
        :fill-opacity="variant === 'mono' ? 0.72 : 1"
      />
      <rect
        class="ym-col-bar ym-col-bar--3"
        x="33.75"
        y="24"
        width="6.5"
        height="22"
        rx="3.25"
        :fill="variant === 'mono' ? 'currentColor' : variant === 'symbol' && colorScheme === 'light' ? '#10b981' : '#34d399'"
        :fill-opacity="variant === 'mono' ? 0.86 : 1"
      />
      <rect
        class="ym-col-bar ym-col-bar--4"
        x="43.75"
        y="28"
        width="6.5"
        height="18"
        rx="3.25"
        :fill="variant === 'mono' ? 'currentColor' : variant === 'symbol' && colorScheme === 'light' ? '#0284c7' : '#38bdf8'"
      />
      <circle
        class="ym-col-dot"
        cx="47"
        cy="20.5"
        r="3.4"
        :fill="variant === 'mono' ? 'currentColor' : variant === 'symbol' && colorScheme === 'light' ? '#0284c7' : '#38bdf8'"
      />
    </svg>

    <!-- Locked 04 · YOMUSE Wide Wordmark (Exact Vector Paths from DESIGN.md 2.2) -->
    <slot v-if="rendersWordmark" name="wordmark">
      <svg
        xmlns="http://www.w3.org/2000/svg"
        viewBox="0 0 224 32"
        fill="none"
        class="ym-brand-logo__wordmark"
        :style="{ height: effectiveWordmarkHeight }"
        aria-hidden="true"
      >
        <path d="M2 2 H7.2 L14.2 14.4 L21.2 2 H26.4 L16.5 18.4 V30 H11.9 V18.4 Z" fill="currentColor" />
        <circle cx="45.0" cy="16.0" r="12.15" stroke="currentColor" stroke-width="4.2" />
        <path
          d="M73.5 30 V2 H78.0 L88.0 19.2 L98.0 2 H102.5 V30 H98.9 V8.6 L89.5 24.4 H86.5 L77.1 8.6 V30 Z"
          fill="currentColor"
          opacity="0.90"
        />
        <path
          d="M117.2 2 V18.2 C117.2 24.3 121.0 28.35 127.0 28.35 C133.0 28.35 136.8 24.3 136.8 18.2 V2"
          stroke="currentColor"
          stroke-width="3.7"
          stroke-linecap="butt"
          opacity="0.90"
        />
        <path
          d="M170.6 7.5 C169.0 4.7 166.2 3.65 162.4 3.65 C157.4 3.65 154.2 6.0 154.2 9.6 C154.2 13.2 157.8 14.5 162.8 15.6 C168.0 16.7 171.8 18.3 171.8 22.4 C171.8 26.4 168.0 28.4 162.6 28.4 C158.4 28.4 155.2 27.0 153.4 24.2"
          stroke="currentColor"
          stroke-width="3.7"
          stroke-linecap="butt"
          opacity="0.90"
        />
        <path
          d="M206.8 3.85 H189.6 V28.15 H207.2 M189.6 15.7 H204.2"
          stroke="currentColor"
          stroke-width="3.7"
          stroke-linecap="butt"
          stroke-linejoin="miter"
          opacity="0.90"
        />
        <rect x="215.6" y="24.6" width="5.4" height="5.4" rx="1.6" fill="var(--ym-primary, #38bdf8)" />
      </svg>
    </slot>
  </span>
</template>

<style scoped>
.ym-brand-logo {
  display: inline-flex;
  align-items: center;
  color: var(--ym-ink, #f5f5f7);
  line-height: 1;
  user-select: none;
  flex-shrink: 0;
}

.ym-brand-logo--vertical {
  flex-direction: column;
  justify-content: center;
}

.ym-brand-logo__mark {
  display: block;
  flex-shrink: 0;
}

.ym-brand-logo__wordmark {
  display: block;
  width: auto;
  flex-shrink: 0;
}

@keyframes ymColWaveGentle {
  0%,
  100% {
    transform: scaleY(0.76);
    opacity: 0.84;
  }

  50% {
    transform: scaleY(1);
    opacity: 1;
  }
}

@keyframes ymDotBreatheGentle {
  0%,
  100% {
    opacity: 0.58;
    transform: scale(0.9);
  }

  50% {
    opacity: 1;
    transform: scale(1.1);
  }
}

.ym-brand-logo--animated .ym-col-bar {
  transform-box: fill-box;
  transform-origin: center bottom;
  animation: ymColWaveGentle 2.8s ease-in-out infinite;
}

.ym-brand-logo--animated .ym-col-bar--2 {
  animation-delay: 0.32s;
}

.ym-brand-logo--animated .ym-col-bar--3 {
  animation-delay: 0.64s;
}

.ym-brand-logo--animated .ym-col-bar--4 {
  animation-delay: 0.96s;
}

.ym-brand-logo--animated .ym-col-dot {
  transform-box: fill-box;
  transform-origin: center;
  animation: ymDotBreatheGentle 2.8s ease-in-out infinite;
}

@media (prefers-reduced-motion: reduce) {
  .ym-brand-logo--animated .ym-col-bar,
  .ym-brand-logo--animated .ym-col-dot {
    animation: none;
  }
}
</style>

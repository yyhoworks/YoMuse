<script lang="ts" setup>
import BrandLogo from '@/components/brand/BrandLogo.vue'
import type { Component } from 'vue'
import { useDisplay } from 'vuetify'

interface Props {
  tag?: string | Component
  isOverlayNavActive: boolean
  toggleIsOverlayNavActive: (value: boolean) => void
  collapsed?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  tag: 'aside',
  collapsed: false,
})

const { mdAndDown } = useDisplay()
const refNav = ref()
const route = useRoute()

watch(
  () => route.path,
  () => {
    props.toggleIsOverlayNavActive(false)
  },
)

const isVerticalNavScrolled = ref(false)
const updateIsVerticalNavScrolled = (val: boolean) => (isVerticalNavScrolled.value = val)

function handleNavScroll(evt: Event) {
  isVerticalNavScrolled.value = (evt.target as HTMLElement).scrollTop > 0
}
</script>

<template>
  <Component
    :is="props.tag"
    ref="refNav"
    class="layout-vertical-nav touch-none"
    :class="{
      'visible': isOverlayNavActive,
      'scrolled': isVerticalNavScrolled,
      'overlay-nav': mdAndDown,
    }"
  >
    <div class="nav-header">
      <slot name="nav-header">
        <RouterLink to="/dashboard" class="app-logo" :title="props.collapsed ? 'YOMUSE' : undefined">
          <BrandLogo
            :layout="props.collapsed && !mdAndDown ? 'icon-only' : 'horizontal'"
            :icon-size="28"
            :wordmark-height="14.5"
            :gap="10"
            animated
          />
        </RouterLink>
      </slot>
    </div>
    <div v-if="$slots['before-nav-items']" class="nav-before-slot">
      <slot name="before-nav-items" />
    </div>
    <slot name="nav-items" :update-is-vertical-nav-scrolled="updateIsVerticalNavScrolled">
      <PerfectScrollbar
        tag="ul"
        class="nav-items"
        :options="{ wheelPropagation: false, suppressScrollX: true }"
        @ps-scroll-y="handleNavScroll"
      >
        <slot />
      </PerfectScrollbar>
    </slot>

    <div v-if="$slots['after-nav-items']" class="nav-footer-slot">
      <slot name="after-nav-items" />
    </div>
  </Component>
</template>

<style lang="scss">
@use '@configured-variables' as variables;
@use '@layouts/styles/mixins';

.visible {
  visibility: visible !important;
}

.layout-vertical-nav {
  position: fixed;
  z-index: variables.$layout-vertical-nav-z-index;
  display: flex;
  flex-direction: column;
  border-inline-end: 1px solid var(--ym-border);
  background: var(--ym-bg-subtle);
  block-size: 100%;
  inline-size: variables.$layout-vertical-nav-width;
  inset-block-start: 0;
  inset-inline-start: 0;
  transition:
    transform 0.22s var(--ym-ease, cubic-bezier(0.22, 1, 0.36, 1)),
    inline-size 0.22s var(--ym-ease, cubic-bezier(0.22, 1, 0.36, 1));
  visibility: hidden;
  will-change: transform, inline-size;

  &:not(.overlay-nav) {
    position: sticky;
    visibility: visible;
    inset-block-start: 20px;
    inset-inline-start: auto;
    block-size: calc(100dvh - 40px);
    inline-size: 100%;
    border: 1px solid var(--ym-border-strong);
    border-radius: 18px;
    background: var(--ym-sidebar-glass, var(--ym-bg-subtle));
    backdrop-filter: blur(22px);
    -webkit-backdrop-filter: blur(22px);
    box-shadow: var(--ym-shadow);
  }

  .nav-header {
    display: flex;
    align-items: center;
    block-size: 3.75rem;
    padding-inline: 18px;
  }

  .nav-before-slot {
    flex-shrink: 0;
    padding: 0 12px 6px;
  }

  .app-logo {
    display: inline-flex;
    align-items: center;
    text-decoration: none;
  }

  .nav-items {
    flex: 1 1 auto;
    min-block-size: 0;
    padding-block: 6px;
    overflow-x: hidden;

    :deep(.ps__rail-x) {
      display: none !important;
    }
  }

  .nav-footer-slot {
    flex-shrink: 0;
    padding: 10px 12px calc(12px + env(safe-area-inset-bottom, 0px));
  }

  .nav-item-title {
    overflow: hidden;
    margin-inline-end: auto;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .layout-vertical-nav-collapsed & {
    &:not(.overlay-nav) {
      inline-size: variables.$layout-vertical-nav-collapsed-width;
    }
  }

  &.overlay-nav {
    &:not(.visible) {
      transform: translateX(-#{variables.$layout-vertical-nav-width});

      @include mixins.rtl {
        transform: translateX(variables.$layout-vertical-nav-width);
      }
    }
  }
}
</style>

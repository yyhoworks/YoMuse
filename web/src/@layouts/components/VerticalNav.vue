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
        <RouterLink to="/dashboard" class="app-logo" :title="props.collapsed ? 'YoMuse' : undefined">
          <BrandLogo
            :layout="props.collapsed && !mdAndDown ? 'icon-only' : 'horizontal'"
            :icon-size="26"
            :wordmark-height="13.5"
            :gap="9"
          />
        </RouterLink>
      </slot>
    </div>
    <slot name="nav-items" :update-is-vertical-nav-scrolled="updateIsVerticalNavScrolled">
      <PerfectScrollbar
        tag="ul"
        class="nav-items"
        :options="{ wheelPropagation: false }"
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
    visibility: visible;
  }

  .nav-header {
    display: flex;
    align-items: center;
    block-size: variables.$layout-vertical-nav-navbar-height;
    border-block-end: 1px solid var(--ym-border);
    padding-inline: 16px;
  }

  .app-logo {
    display: inline-flex;
    align-items: center;
    text-decoration: none;
  }

  .nav-items {
    flex: 1 1 auto;
    min-block-size: 0;
    padding-block: 10px 6px;
  }

  .nav-footer-slot {
    flex-shrink: 0;
    padding: 10px 10px calc(12px + env(safe-area-inset-bottom, 0px));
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

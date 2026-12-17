<script lang="ts" setup>
import type { NavLink } from '@layouts/types'
import { computed } from 'vue'
import { useRoute } from 'vue-router'

const props = defineProps<{
  item: NavLink
}>()

const route = useRoute()

const isActive = computed(() => {
  const path = route.path || '/'
  if (props.item.matchPrefixes?.some(prefix => path === prefix || path.startsWith(`${prefix}/`))) {
    return true
  }
  const target = typeof props.item.to === 'string' ? props.item.to : ''
  if (!target) return false
  return path === target || path.startsWith(`${target}/`)
})

const formattedBadge = computed(() => {
  if (!props.item.badge || props.item.badge <= 0) return ''
  return props.item.badge > 99 ? '99+' : String(props.item.badge)
})
</script>

<template>
  <li class="nav-link" :class="{ disabled: item.disable }">
    <Component
      :is="item.to ? 'RouterLink' : 'a'"
      :to="item.to"
      :href="item.href"
      class="ym-nav-item"
      :class="{ 'is-active': isActive }"
    >
      <VIcon :icon="item.icon as string" class="nav-item-icon" />
      <span class="nav-item-title">{{ item.title }}</span>
      <span
        v-if="formattedBadge"
        class="ym-nav-pill-count tabular-nums"
        :class="item.badgeTone ? `is-${item.badgeTone}` : 'is-primary'"
      >
        {{ formattedBadge }}
      </span>
    </Component>
  </li>
</template>

<style lang="scss">
.layout-vertical-nav {
  .nav-link {
    list-style: none;
  }

  .nav-link a.ym-nav-item {
    display: flex;
    align-items: center;
    gap: 0.6875rem;
    padding: 0.5625rem 0.75rem;
    margin-inline: 0.625rem;
    margin-block: 0.125rem;
    border-radius: var(--ym-radius-ctrl, 10px) !important;
    color: var(--ym-ink-secondary);
    cursor: pointer;
    font-size: var(--ym-text-base, 0.875rem);
    font-weight: 500;
    line-height: 1.4;
    text-decoration: none;
    transition:
      background-color var(--ym-duration, 180ms) var(--ym-ease, cubic-bezier(0.22, 1, 0.36, 1)),
      color var(--ym-duration, 180ms) var(--ym-ease, cubic-bezier(0.22, 1, 0.36, 1));

    &:hover {
      background-color: var(--ym-surface-2);
      color: var(--ym-ink);
    }

    &.is-active,
    &.router-link-active {
      background-color: var(--ym-primary-soft);
      color: var(--ym-primary);
      font-weight: 600;
    }

    .nav-item-icon {
      flex-shrink: 0;
      font-size: 1.25rem;
      opacity: 0.86;
    }

    &.is-active .nav-item-icon,
    &.router-link-active .nav-item-icon {
      opacity: 1;
    }
  }

  .ym-nav-pill-count {
    flex-shrink: 0;
    margin-inline-start: auto;
    padding: 1px 7px;
    border-radius: 999px;
    font-family: var(--font-mono);
    font-size: var(--ym-text-xs, 12px);
    font-weight: 600;
    line-height: 1.4;

    &.is-primary {
      background: var(--ym-primary-soft);
      color: var(--ym-primary);
    }

    &.is-danger {
      background: var(--ym-danger-soft);
      color: var(--ym-danger);
    }

    &.is-warning {
      background: var(--ym-warning-soft);
      color: var(--ym-warning);
    }

    &.is-muted {
      background: var(--ym-surface-2);
      color: var(--ym-ink-muted);
    }
  }
}
</style>

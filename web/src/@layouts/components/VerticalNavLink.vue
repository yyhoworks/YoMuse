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
      <VIcon :icon="item.icon as string" size="18" class="nav-item-icon" />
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
    gap: 10px;
    padding: 8px 11px;
    margin-inline: 10px;
    margin-block: 1px;
    border-radius: var(--ym-radius-ctrl, 10px) !important;
    color: var(--ym-ink-secondary);
    cursor: pointer;
    font-size: 13px;
    font-weight: 500;
    line-height: 1.35;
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
    padding: 1px 6px;
    border-radius: 999px;
    font-family: var(--font-mono);
    font-size: 11px;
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

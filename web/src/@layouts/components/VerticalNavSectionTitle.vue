<script lang="ts" setup>
import type { NavSectionTitle } from '@layouts/types'

defineProps<{
  item: NavSectionTitle
}>()
</script>

<template>
  <li class="nav-section-title">
    <div class="title-wrapper">
      <span class="title-text">{{ item.heading }}</span>
    </div>
  </li>
</template>

<style lang="scss">
.layout-vertical-nav {
  .nav-section-title {
    list-style: none;
    margin-block-start: 16px;
    margin-block-end: 5px;
    padding-inline: 18px 12px;

    .title-text {
      color: var(--ym-ink-muted);
      font-size: var(--ym-text-xs, 12px);
      font-weight: 650;
      letter-spacing: 0.06em;
      text-transform: uppercase;
    }
  }
}
</style>

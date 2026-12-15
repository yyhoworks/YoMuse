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
    margin-block-start: 14px;
    margin-block-end: 4px;
    padding-inline: 18px 12px;

    .title-text {
      color: var(--ym-ink-muted);
      font-size: 10.5px;
      font-weight: 650;
      letter-spacing: 0.08em;
      text-transform: uppercase;
    }
  }
}
</style>

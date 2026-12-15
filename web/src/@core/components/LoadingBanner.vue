<script lang="ts" setup>
import SwissPulseLoader from '@/components/brand/SwissPulseLoader.vue'

const props = defineProps({
  text: String,
})
</script>

<template>
  <div class="w-full text-center text-medium-emphasis text-sm flex flex-col items-center my-5">
    <div class="initial-loading-container">
      <div class="initial-loading-content" :class="{ 'initial-loading-content--with-text': Boolean(props.text) }">
        <SwissPulseLoader :size="32" inline />
        <div v-if="props.text" class="initial-loading-text">{{ props.text }}</div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.initial-loading-container {
  display: flex;
  align-items: center;
  justify-content: center;
  min-block-size: 18vh;
}

.initial-loading-content {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 14px;
}

.initial-loading-content--with-text {
  padding: 1rem 1.75rem;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card);
  background: var(--ym-surface);
}

.initial-loading-text {
  color: var(--ym-ink-muted);
  font-size: 0.875rem;
  font-weight: 500;
  letter-spacing: 0.04em;
}
</style>

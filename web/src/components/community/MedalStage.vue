<script setup lang="ts">
import { computed, ref } from 'vue'
import MedalCard from '@/components/community/MedalCard.vue'
import { medalArt } from '@/utils/communityMedalArt'
import type { MedalEngraving, MedalKey } from '@/utils/communityMedals'

const props = defineProps<{
  medalKey: MedalKey
  engraving: MedalEngraving
  tier?: number
  reducedMotion: boolean
  upcoming?: { medalKey: MedalKey; tier?: number; engraving: MedalEngraving }[]
}>()

defineEmits<{
  bounds: [value: { top: number; bottom: number } | null]
}>()

const art = computed(() => medalArt(props.medalKey, props.tier))
const host = ref<HTMLElement | null>(null)

function snapshot(root: HTMLElement | null): string | null {
  if (art.value) return art.value.front
  const svg = root?.querySelector('.medal-card__face svg')
  if (!svg) return null
  const markup = new XMLSerializer().serializeToString(svg)
  return 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(markup)
}

defineExpose({ snapshot: async () => snapshot(host.value) })
</script>

<template>
  <div ref="host" class="medal-stage">
    <MedalCard
      :key="medalKey + (tier ?? '')"
      :medal-key="medalKey"
      :art="art"
      :engraving="engraving"
      :reduced-motion="reducedMotion"
    />
  </div>
</template>

<style lang="scss" scoped>
.medal-stage {
  position: relative;
  inline-size: 100%;
  aspect-ratio: 1;
}
</style>

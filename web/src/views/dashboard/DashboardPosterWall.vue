<script setup lang="ts">
import { useGlobalSettingsStore } from '@/stores'
import { getDisplayImageUrl } from '@/utils/imageUtils'
import { useRouter } from 'vue-router'

export interface PosterWallItem {
  id: string
  title: string
  subtitle: string
  posterPath?: string
  typeTag: string
  sourceTag: string
  statusText: string
  statusTone: 'success' | 'primary' | 'muted'
  to: string
}

defineProps<{
  items: PosterWallItem[]
  loading?: boolean
}>()

const router = useRouter()
const globalSettings = useGlobalSettingsStore()
const failedImages = ref<Record<string, boolean>>({})

function resolvePoster(path?: string) {
  if (!path) return ''
  const normalized = path.replace('original', 'w500')
  return getDisplayImageUrl(normalized, Boolean(globalSettings.get('GLOBAL_IMAGE_CACHE')))
}

function handleImgError(id: string) {
  failedImages.value = { ...failedImages.value, [id]: true }
}
</script>

<template>
  <section class="ym-section">
    <div class="ym-section-head">
      <div class="ym-section-title-wrap">
        <h2 class="ym-section-title">最近入库与热门片源</h2>
        <span class="ym-section-caption ym-mono">2:3 CINEMA GRID</span>
      </div>
      <RouterLink to="/recommend" class="ym-section-link">
        <span>查看全部片库</span>
        <VIcon icon="mdi-arrow-right" size="15" />
      </RouterLink>
    </div>

    <div v-if="loading && items.length === 0" class="ym-poster-row">
      <div v-for="idx in 4" :key="idx" class="ym-poster-card ym-poster-card--skeleton">
        <div class="ym-poster-art" />
        <div class="ym-poster-meta">
          <div class="ym-skeleton-line" />
          <div class="ym-skeleton-line is-short" />
        </div>
      </div>
    </div>

    <div v-else-if="items.length > 0" class="ym-poster-row">
      <article
        v-for="(item, index) in items"
        :key="item.id"
        class="ym-poster-card"
        tabindex="0"
        @click="router.push(item.to)"
        @keydown.enter="router.push(item.to)"
      >
        <div class="ym-poster-art" :class="`ym-poster-fallback-${(index % 4) + 1}`">
          <img
            v-if="item.posterPath && !failedImages[item.id]"
            :src="resolvePoster(item.posterPath)"
            :alt="item.title"
            class="ym-poster-img"
            loading="lazy"
            @error="handleImgError(item.id)"
          />
          <div class="ym-poster-scrim" />
          <div class="ym-poster-top-tags">
            <span class="ym-spec-tag">{{ item.typeTag }}</span>
            <span class="ym-spec-tag" :class="`is-${item.statusTone}`">{{ item.sourceTag }}</span>
          </div>
          <div v-if="!item.posterPath || failedImages[item.id]" class="ym-poster-art-title">
            {{ item.title }}
          </div>
        </div>
        <div class="ym-poster-meta">
          <div class="ym-poster-title" :title="item.title">{{ item.title }}</div>
          <div class="ym-poster-sub tabular-nums">
            <span>{{ item.subtitle }}</span>
            <span :class="`ym-tone-${item.statusTone}`">{{ item.statusText }}</span>
          </div>
        </div>
      </article>
    </div>

    <div v-else class="ym-empty-strip">
      <span>暂无整理或推荐片源，可通过</span>
      <RouterLink to="/discover" class="ym-inline-link">探索发现</RouterLink>
      <span>添加第一部订阅。</span>
    </div>
  </section>
</template>

<style lang="scss" scoped>
.ym-section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-block-end: 12px;
}

.ym-section-title-wrap {
  display: flex;
  align-items: baseline;
  gap: 10px;
}

.ym-section-title {
  margin: 0;
  color: var(--ym-ink);
  font-size: 14px;
  font-weight: 700;
  letter-spacing: -0.01em;
}

.ym-section-caption {
  color: var(--ym-ink-muted);
  font-size: 10.5px;
  font-weight: 600;
  letter-spacing: 0.06em;
}

.ym-section-link {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--ym-primary);
  font-size: 12px;
  font-weight: 600;
  text-decoration: none;

  &:hover {
    text-decoration: underline;
  }
}

.ym-poster-row {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.ym-poster-card {
  overflow: hidden;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card, 14px);
  background: var(--ym-surface);
  cursor: pointer;
  transition:
    border-color var(--ym-duration) var(--ym-ease),
    transform var(--ym-duration) var(--ym-ease);

  &:hover,
  &:focus-visible {
    border-color: var(--ym-border-strong);
    outline: none;
    transform: translateY(-2px);
  }
}

.ym-poster-art {
  position: relative;
  aspect-ratio: 2 / 3;
  overflow: hidden;
  background: var(--ym-surface-2);
}

.ym-poster-fallback-1 {
  background: linear-gradient(155deg, color-mix(in srgb, var(--ym-primary) 18%, var(--ym-surface-2)) 0%, var(--ym-bg) 100%);
}
.ym-poster-fallback-2 {
  background: linear-gradient(155deg, color-mix(in srgb, var(--ym-col-4) 22%, var(--ym-surface)) 0%, var(--ym-bg) 100%);
}
.ym-poster-fallback-3 {
  background: linear-gradient(155deg, color-mix(in srgb, var(--ym-success) 18%, var(--ym-surface-2)) 0%, var(--ym-bg) 100%);
}
.ym-poster-fallback-4 {
  background: linear-gradient(155deg, color-mix(in srgb, var(--ym-col-2) 18%, var(--ym-surface-2)) 0%, var(--ym-bg) 100%);
}

.ym-poster-img {
  position: absolute;
  inset: 0;
  block-size: 100%;
  inline-size: 100%;
  object-fit: cover;
}

.ym-poster-scrim {
  position: absolute;
  inset: 0;
  background: linear-gradient(180deg, var(--ym-poster-scrim-top) 0%, transparent 38%, var(--ym-poster-scrim-bottom) 100%);
  pointer-events: none;
}

.ym-poster-top-tags {
  position: relative;
  z-index: 1;
  display: flex;
  justify-content: space-between;
  gap: 6px;
  padding: 9px;
}

.ym-spec-tag {
  padding: 2px 7px;
  border: 1px solid var(--ym-poster-badge-border);
  border-radius: 6px;
  background: var(--ym-poster-badge-bg);
  color: var(--ym-poster-ink);
  font-family: var(--font-mono);
  font-size: 10px;
  font-weight: 650;
  letter-spacing: 0.03em;

  &.is-success {
    color: var(--ym-success);
  }

  &.is-primary {
    color: var(--ym-primary);
  }
}

.ym-poster-art-title {
  position: absolute;
  inset-inline: 12px;
  inset-block-end: 12px;
  color: #f5f5f7;
  font-size: 14px;
  font-weight: 700;
  line-height: 1.3;
}

.ym-poster-meta {
  padding: 10px 11px;
  border-block-start: 1px solid var(--ym-border);
}

.ym-poster-title {
  overflow: hidden;
  color: var(--ym-ink);
  font-size: 12.5px;
  font-weight: 650;
  line-height: 1.35;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-poster-sub {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  margin-block-start: 4px;
  color: var(--ym-ink-muted);
  font-size: 11px;
}

.ym-tone-success {
  color: var(--ym-success);
  font-weight: 600;
}

.ym-tone-primary {
  color: var(--ym-primary);
  font-weight: 600;
}

.ym-tone-muted {
  color: var(--ym-ink-muted);
}

.ym-empty-strip {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 18px 16px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-card);
  background: var(--ym-surface);
  color: var(--ym-ink-muted);
  font-size: 13px;
}

.ym-inline-link {
  color: var(--ym-primary);
  font-weight: 600;
  text-decoration: none;
}

.ym-skeleton-line {
  block-size: 12px;
  border-radius: 6px;
  background: var(--ym-surface-2);

  &.is-short {
    inline-size: 62%;
    margin-block-start: 6px;
  }
}

@media (max-width: 1100px) {
  .ym-poster-row {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>

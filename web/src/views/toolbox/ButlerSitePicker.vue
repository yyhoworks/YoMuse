<script setup lang="ts">
import type { SiteDirectoryEntry } from './toolboxTypes'

const props = defineProps<{
  domains: string[]
  sites: SiteDirectoryEntry[]
}>()

const emit = defineEmits<{
  'update:domains': [domains: string[]]
}>()

const pickerOpen = ref(false)
const siteKeyword = ref('')
const customDomainInput = ref('')

const siteByDomainMap = computed(() => {
  const m = new Map<string, SiteDirectoryEntry>()
  for (const s of props.sites) {
    if (s.domain) m.set(s.domain.toLowerCase(), s)
  }
  return m
})

const isWildcardSelected = computed(() => props.domains.some(d => d.trim() === '*'))
const isAllSitesMode = computed(() => isWildcardSelected.value || props.domains.length === 0)

const selectedDomainSet = computed(
  () => new Set(props.domains.filter(d => d.trim() !== '*').map(d => d.toLowerCase())),
)

const selectedDisplaySites = computed(() =>
  props.domains
    .filter(d => d.trim() !== '*')
    .map(dom => {
      const matched = siteByDomainMap.value.get(dom.toLowerCase())
      return {
        domain: dom,
        name: matched?.name || dom,
        kind: matched ? (matched.is_nexusphp ? 'NexusPHP' : matched.kind || '自定义') : '手动添加',
      }
    }),
)

const unselectedSites = computed(() =>
  props.sites.filter(s => s.domain && !selectedDomainSet.value.has(s.domain.toLowerCase())),
)

function matchKeyword(s: SiteDirectoryEntry): boolean {
  const kw = siteKeyword.value.trim().toLowerCase()
  if (!kw) return true
  return s.name.toLowerCase().includes(kw) || s.domain.toLowerCase().includes(kw)
}

const filteredUnselectedNexus = computed(() => unselectedSites.value.filter(s => s.is_nexusphp && matchKeyword(s)))
const filteredUnselectedOther = computed(() => unselectedSites.value.filter(s => !s.is_nexusphp && matchKeyword(s)))

function addDomain(domain: string) {
  const clean = domain.trim().toLowerCase().replace(/^https?:\/\//, '').split('/')[0]
  if (!clean) return
  const next = props.domains.filter(d => d.trim() !== '*')
  if (!next.some(d => d.toLowerCase() === clean)) {
    emit('update:domains', [...next, clean])
  }
}

function removeDomain(domain: string) {
  const low = domain.toLowerCase()
  emit('update:domains', props.domains.filter(d => d.toLowerCase() !== low))
}

function selectAllNexusSites() {
  const domains = props.sites
    .filter(s => s.is_nexusphp && s.domain)
    .map(s => s.domain.toLowerCase())
  emit('update:domains', Array.from(new Set(domains)))
}

function addCustomDomain() {
  const val = customDomainInput.value.trim()
  if (!val) return
  addDomain(val)
  customDomainInput.value = ''
}
</script>

<template>
  <section class="ym-form-group">
    <div class="ym-group-head">
      <div>
        <span class="ym-group-title">详情页 H&amp;R 核验站点</span>
        <div class="ym-group-tip">仅展示已启用站点（点 × 直接移除）；需新增时按需展开 YOMUSE 站点候选面板</div>
      </div>
      <div class="ym-inline-actions">
        <VBtn size="x-small" color="primary" variant="tonal" @click="selectAllNexusSites">
          一键填入 NexusPHP 站
        </VBtn>
        <VBtn
          v-if="selectedDisplaySites.length || isWildcardSelected"
          size="x-small"
          color="default"
          variant="text"
          @click="emit('update:domains', [])"
        >
          清空
        </VBtn>
      </div>
    </div>

    <div v-if="isAllSitesMode" class="ym-info-banner">
      当前未限定具体站点（{{ isWildcardSelected ? '通配符 *' : '列表为空' }}），开启详情页核验后将核验全部带详情页链接的站点。
    </div>

    <div v-if="selectedDisplaySites.length" class="ym-selected-chips">
      <span
        v-for="item in selectedDisplaySites"
        :key="item.domain"
        class="ym-site-chip is-selected"
        :title="item.domain"
      >
        <span>{{ item.name }}</span>
        <span v-if="item.kind !== 'NexusPHP'" class="ym-chip-sub">{{ item.kind }}</span>
        <button
          type="button"
          class="ym-chip-remove"
          :aria-label="`移除 ${item.name}`"
          @click="removeDomain(item.domain)"
        >
          <VIcon icon="mdi-close" size="13" />
        </button>
      </span>
    </div>

    <div class="ym-picker-bar">
      <VBtn
        size="small"
        color="default"
        variant="outlined"
        :prepend-icon="pickerOpen ? 'mdi-chevron-up' : 'mdi-plus'"
        @click="pickerOpen = !pickerOpen"
      >
        {{ pickerOpen ? '收起站点候选' : `从 YOMUSE 站点添加（剩余 ${unselectedSites.length} 站）` }}
      </VBtn>
      <div class="ym-custom-domain">
        <VTextField
          v-model="customDomainInput"
          placeholder="手动输入域名添加..."
          density="compact"
          variant="outlined"
          hide-details
          @keydown.enter.prevent="addCustomDomain"
        />
        <VBtn size="small" color="default" variant="tonal" @click="addCustomDomain">添加</VBtn>
      </div>
    </div>

    <div v-if="pickerOpen" class="ym-picker-drawer">
      <VTextField
        v-model="siteKeyword"
        placeholder="搜索未添加的站名或域名..."
        prepend-inner-icon="mdi-magnify"
        density="compact"
        variant="outlined"
        hide-details
      />
      <div v-if="filteredUnselectedNexus.length" class="ym-picker-group">
        <div class="ym-group-tip">未添加的 NexusPHP 站点（点击加入）</div>
        <div class="ym-selected-chips">
          <button
            v-for="s in filteredUnselectedNexus"
            :key="s.domain"
            type="button"
            class="ym-site-chip is-candidate"
            :title="s.domain"
            @click="addDomain(s.domain)"
          >
            + {{ s.name }}
          </button>
        </div>
      </div>
      <div v-if="filteredUnselectedOther.length" class="ym-picker-group">
        <div class="ym-group-tip">其他未添加站点</div>
        <div class="ym-selected-chips">
          <button
            v-for="s in filteredUnselectedOther"
            :key="s.domain"
            type="button"
            class="ym-site-chip is-candidate"
            :title="s.domain"
            @click="addDomain(s.domain)"
          >
            + {{ s.name }}
            <span class="ym-chip-sub">{{ s.kind || '站点' }}</span>
          </button>
        </div>
      </div>
      <div v-if="!filteredUnselectedNexus.length && !filteredUnselectedOther.length" class="ym-group-tip">
        {{ unselectedSites.length ? '没有匹配的未添加站点。' : 'YOMUSE 中全部站点均已添加。' }}
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-inline-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.ym-info-banner {
  padding: 9px 12px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-ctrl);
  background: var(--ym-primary-soft);
  color: var(--ym-ink-secondary);
  font-size: 0.76rem;
}

.ym-selected-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.ym-site-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 10px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-pill);
  font-size: 0.76rem;
  transition: background var(--ym-duration) var(--ym-ease), border-color var(--ym-duration) var(--ym-ease);

  &.is-selected {
    border-color: var(--ym-primary);
    background: var(--ym-primary-soft);
    color: var(--ym-ink);
  }

  &.is-candidate {
    background: var(--ym-surface);
    color: var(--ym-ink-secondary);
    cursor: pointer;

    &:hover {
      border-color: var(--ym-primary);
      background: var(--ym-surface-hover);
      color: var(--ym-ink);
    }
  }
}

.ym-chip-sub {
  color: var(--ym-ink-muted);
  font-size: 0.68rem;
}

.ym-chip-remove {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 1px;
  border: none;
  border-radius: 50%;
  background: transparent;
  color: var(--ym-ink-muted);
  cursor: pointer;

  &:hover {
    color: var(--ym-danger);
  }
}

.ym-picker-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.ym-custom-domain {
  display: flex;
  align-items: center;
  gap: 8px;
  min-inline-size: 260px;
}

.ym-picker-drawer {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 12px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-ctrl);
  background: var(--ym-surface);
}

.ym-picker-group {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
</style>

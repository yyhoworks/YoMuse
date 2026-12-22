<script setup lang="ts">
import ToolboxToolCard from './ToolboxToolCard.vue'
import type { ToolboxRegistryItem } from './toolboxTypes'
import { scriptResultKey } from './useToolboxScripts'

defineProps<{
  tools: ToolboxRegistryItem[]
  busy: boolean
  runningToolId: string | null
  savingToolId: string | null
  hasResult: (tool: ToolboxRegistryItem) => boolean
  formatState: (tool: ToolboxRegistryItem) => string
}>()

const emit = defineEmits<{
  'enable': [id: string]
  'open-result': [tool: ToolboxRegistryItem]
  'open-view': [tool: ToolboxRegistryItem]
  'open-edit': [id: string, tab: 'code' | 'triggers' | 'sim']
  'open-config': [tool: ToolboxRegistryItem]
  'check-update': [url: string]
  'run': [tool: ToolboxRegistryItem]
}>()

function resolveTone(tone: string): 'sky' | 'emerald' | 'amber' | 'rose' | 'slate' {
  if (tone === 'sky' || tone === 'emerald' || tone === 'amber' || tone === 'rose' || tone === 'slate') return tone
  return 'sky'
}

function badgeColor(tool: ToolboxRegistryItem): string {
  if (tool.load_error) return 'error'
  if (tool.has_schedule || (tool.events && tool.events.length > 0)) return 'success'
  if (tool.webhook) return 'primary'
  return 'warning'
}

function hasCaps(tool: ToolboxRegistryItem): boolean {
  return Boolean((tool.events && tool.events.length > 0) || tool.webhook || (tool.permissions && tool.permissions.length > 0))
}

function isHighRiskPerm(perm: string): boolean {
  return perm === 'downloader.delete' || perm === 'fs.delete'
}
</script>

<template>
  <ToolboxToolCard
    v-for="tool in tools"
    :key="tool.id"
    :icon="tool.icon || 'mdi-script-text-outline'"
    :tone="resolveTone(tool.tone)"
    :name="tool.name"
    :meta="tool.meta"
    :description="tool.description"
    :origin-tag="tool.version ? `v${tool.version}` : '脚本扩展'"
    :badge-text="tool.load_error ? '语法错误' : tool.schedule_text"
    :badge-color="badgeColor(tool)"
    :state-text="formatState(tool)"
    :enabled="tool.enabled"
    :saving="savingToolId === tool.id"
    @enable="emit('enable', tool.id)"
  >
    <template v-if="hasCaps(tool)" #caps>
      <span v-for="ev in tool.events ?? []" :key="`ev-${ev}`" class="ym-cap-pill ym-cap-pill--ev">
        on:{{ ev }}
      </span>
      <span v-if="tool.webhook" class="ym-cap-pill ym-cap-pill--hook">
        /hook/{{ tool.id }}
      </span>
      <span
        v-for="perm in tool.permissions ?? []"
        :key="`perm-${perm}`"
        class="ym-cap-pill"
        :class="isHighRiskPerm(perm) ? 'ym-cap-pill--danger' : 'ym-cap-pill--perm'"
      >
        {{ isHighRiskPerm(perm) ? `高危:${perm}` : `perm:${perm}` }}
      </span>
    </template>
    <template #actions>
      <VBtn
        v-if="tool.has_view && tool.enabled && !tool.load_error"
        size="small"
        color="primary"
        variant="outlined"
        @click="emit('open-view', tool)"
      >
        面板
      </VBtn>
      <VBtn
        v-if="hasResult(tool)"
        size="small"
        color="default"
        variant="text"
        @click="emit('open-result', tool)"
      >
        看结果
      </VBtn>
      <VBtn
        v-if="tool.update_url"
        size="small"
        color="default"
        variant="text"
        @click="emit('check-update', tool.update_url)"
      >
        更新
      </VBtn>
      <VBtn
        size="small"
        color="default"
        variant="outlined"
        @click="emit('open-edit', tool.id, 'code')"
      >
        代码
      </VBtn>
      <VBtn
        v-if="tool.config_mode === 'schema' && !tool.load_error"
        size="small"
        color="default"
        variant="outlined"
        @click="emit('open-config', tool)"
      >
        配置
      </VBtn>
      <VBtn
        v-if="tool.enabled && !tool.load_error && tool.has_run !== false"
        size="small"
        color="primary"
        variant="tonal"
        :loading="runningToolId === scriptResultKey(tool.id)"
        :disabled="busy || (runningToolId !== null && runningToolId !== scriptResultKey(tool.id))"
        @click="emit('run', tool)"
      >
        立即执行
      </VBtn>
      <VBtn
        v-else-if="tool.enabled && !tool.load_error"
        size="small"
        color="primary"
        variant="tonal"
        @click="emit('open-edit', tool.id, 'sim')"
      >
        试跑
      </VBtn>
    </template>
  </ToolboxToolCard>
</template>

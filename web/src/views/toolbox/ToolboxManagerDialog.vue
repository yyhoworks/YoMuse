<script setup lang="ts">
import type { ToolboxPresetId, ToolboxRegistryItem } from './toolboxTypes'

const props = defineProps<{
  modelValue: boolean
  busy: boolean
  savingToolId: string | null
  preset: string
  strmEnabled: boolean
  tools: ToolboxRegistryItem[]
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  'apply-preset': [preset: ToolboxPresetId]
  'update-tool': [payload: { id: string; enabled?: boolean; visible?: boolean }]
}>()

const dialogOpen = computed({
  get: () => props.modelValue,
  set: (v: boolean) => emit('update:modelValue', v),
})

const presets: Array<{ id: ToolboxPresetId; title: string; desc: string }> = [
  {
    id: 'full',
    title: '全功能（PT + 网盘）',
    desc: '开启 STRM 模块，启用并显示全部内置工具',
  },
  {
    id: 'local',
    title: '纯本地 PT 玩家',
    desc: '关闭 STRM 模块，保留本地保种、追剧与本地联动',
  },
  {
    id: 'lite',
    title: '极简追剧模式',
    desc: '仅保留「QB 任务管家」与「追剧保护助手」',
  },
]
</script>

<template>
  <VDialog v-model="dialogOpen" max-width="760" scrollable>
    <VCard class="ym-tool-modal">
      <div class="ym-tool-modal-head">
        <div class="ym-tool-modal-heading">
          <h3 class="ym-tool-modal-title">管理工具箱</h3>
          <p class="ym-tool-modal-sub">
            按场景切换预设，或单独控制每项工具的「后台启用」与「卡片显示」；停用后对应定时任务将立即暂停。
          </p>
        </div>
        <VBtn icon="mdi-close" size="small" variant="text" aria-label="关闭弹窗" @click="dialogOpen = false" />
      </div>

      <VCardText class="ym-tool-modal-body">
        <div class="ym-form-group">
          <div class="ym-group-head">
            <span class="ym-group-title">场景一键预设</span>
            <span class="ym-group-tip">预设不会自动开启 QB 任务管家的自动删种总开关</span>
          </div>
          <div class="ym-mgr-presets">
            <button
              v-for="p in presets"
              :key="p.id"
              type="button"
              class="ym-mgr-preset"
              :class="{ 'is-active': preset === p.id }"
              :disabled="busy"
              @click="emit('apply-preset', p.id)"
            >
              <strong>{{ p.title }}</strong>
              <span>{{ p.desc }}</span>
            </button>
          </div>
        </div>

        <div class="ym-form-group">
          <div class="ym-group-head">
            <span class="ym-group-title">逐项控制（启用运行 vs 显示卡片）</span>
            <span class="ym-group-tip">当前 STRM 模块：{{ strmEnabled ? '已开启' : '已关闭（纯本地）' }}</span>
          </div>

          <div class="ym-mgr-table">
            <div class="ym-mgr-row ym-mgr-row--head">
              <span>工具名称</span>
              <span class="ym-mgr-col">后台启用</span>
              <span class="ym-mgr-col">显示卡片</span>
            </div>

            <div
              v-for="tool in tools"
              :key="tool.id"
              class="ym-mgr-row"
              :class="{ 'is-paused': !tool.enabled }"
            >
              <div class="ym-mgr-meta">
                <div class="ym-mgr-name-line">
                  <span class="ym-mgr-name">{{ tool.name }}</span>
                  <VChip
                    v-if="tool.origin === 'script'"
                    size="x-small"
                    color="primary"
                    variant="tonal"
                  >
                    脚本扩展
                  </VChip>
                </div>
                <span class="ym-mgr-schedule">
                  {{ tool.has_schedule ? `定时任务：${tool.schedule_text}` : '手动按需工具' }}
                </span>
              </div>

              <div class="ym-mgr-col">
                <VSwitch
                  :model-value="tool.enabled"
                  color="primary"
                  density="compact"
                  hide-details
                  :disabled="busy || savingToolId === tool.id"
                  :aria-label="`后台启用 ${tool.name}`"
                  @update:model-value="emit('update-tool', { id: tool.id, enabled: Boolean($event) })"
                />
              </div>

              <div class="ym-mgr-col">
                <VSwitch
                  :model-value="tool.visible"
                  color="primary"
                  density="compact"
                  hide-details
                  :disabled="busy || savingToolId === tool.id"
                  :aria-label="`显示卡片 ${tool.name}`"
                  @update:model-value="emit('update-tool', { id: tool.id, visible: Boolean($event) })"
                />
              </div>
            </div>
          </div>
        </div>
      </VCardText>

      <div class="ym-tool-modal-foot">
        <span class="ym-mgr-foot-note">每次切换即时保存并同步调度器状态</span>
        <VSpacer />
        <VBtn color="primary" variant="tonal" @click="dialogOpen = false">完成</VBtn>
      </div>
    </VCard>
  </VDialog>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-mgr-presets {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.ym-mgr-preset {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 11px 13px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-surface);
  color: var(--ym-ink);
  font: inherit;
  text-align: left;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease;

  strong {
    color: var(--ym-ink);
    font-size: 0.84375rem;
    font-weight: 700;
  }

  span {
    color: var(--ym-ink-muted);
    font-size: 0.75rem;
    line-height: 1.45;
  }

  &:hover:not(:disabled) {
    border-color: var(--ym-primary);
  }

  &.is-active {
    border-color: var(--ym-primary);
    background: var(--ym-primary-soft);
  }

  &:disabled {
    cursor: not-allowed;
  }
}

.ym-mgr-table {
  display: flex;
  flex-direction: column;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-surface);
  overflow: hidden;
}

.ym-mgr-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 92px 92px;
  align-items: center;
  gap: 12px;
  padding: 10px 14px;

  & + & {
    border-top: 1px solid var(--ym-border);
  }

  &--head {
    background: var(--ym-surface-2);
    color: var(--ym-ink-muted);
    font-size: 0.75rem;
    font-weight: 650;
  }

  &.is-paused .ym-mgr-name {
    color: var(--ym-ink-muted);
  }
}

.ym-mgr-meta {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-inline-size: 0;
}

.ym-mgr-name-line {
  display: flex;
  align-items: center;
  gap: 6px;
}

.ym-mgr-name {
  color: var(--ym-ink);
  font-size: 0.875rem;
  font-weight: 640;
}

.ym-mgr-schedule {
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}

.ym-mgr-col {
  display: flex;
  align-items: center;
  justify-content: center;
}

.ym-mgr-foot-note {
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}

@media (max-width: 680px) {
  .ym-mgr-presets {
    grid-template-columns: 1fr;
  }

  .ym-mgr-row {
    grid-template-columns: minmax(0, 1fr) 74px 74px;
    padding: 10px;
  }
}
</style>

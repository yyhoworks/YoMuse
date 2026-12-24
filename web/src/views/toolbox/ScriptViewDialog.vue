<script setup lang="ts">
import type { ScriptViewPayload, ToolboxRegistryItem } from './toolboxTypes'

const props = defineProps<{
  modelValue: boolean
  tool: ToolboxRegistryItem | null
  payload: ScriptViewPayload | null
  loading: boolean
  busyAction: string
}>()

const emit = defineEmits<{
  'update:modelValue': [val: boolean]
  'refresh': []
  'action': [actionId: string]
}>()

const searchKeyword = ref('')
const pendingConfirm = ref<{ id: string; label: string; confirm: string } | null>(null)

watch(
  () => props.modelValue,
  open => {
    if (open) {
      searchKeyword.value = ''
      pendingConfirm.value = null
    }
  },
)

const filteredRows = computed(() => {
  const rows = props.payload?.table?.rows ?? []
  const kw = searchKeyword.value.trim().toLowerCase()
  if (!kw) return rows
  return rows.filter(r =>
    `${r.cells.join(' ')} ${r.badge?.text ?? ''}`.toLowerCase().includes(kw),
  )
})

function toneToColor(tone?: string): string {
  switch (tone) {
    case 'primary': return 'primary'
    case 'success': return 'success'
    case 'warning': return 'warning'
    case 'danger': return 'error'
    default: return 'default'
  }
}

function triggerAction(act: { id: string; label: string; confirm?: string }) {
  if (act.confirm) {
    pendingConfirm.value = { id: act.id, label: act.label, confirm: act.confirm }
    return
  }
  emit('action', act.id)
}

function confirmPending() {
  if (!pendingConfirm.value) return
  const id = pendingConfirm.value.id
  pendingConfirm.value = null
  emit('action', id)
}
</script>

<template>
  <VDialog :model-value="modelValue" max-width="920" scrollable @update:model-value="emit('update:modelValue', $event)">
    <VCard class="ym-tool-modal">
      <div class="ym-tool-modal-head">
        <div class="ym-tool-modal-heading">
          <h2 class="ym-tool-modal-title">{{ payload?.title || tool?.name || '脚本工作台' }}</h2>
          <p v-if="payload?.subtitle || tool?.description" class="ym-tool-modal-sub">{{ payload?.subtitle || tool?.description }}</p>
        </div>
        <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="emit('update:modelValue', false)" />
      </div>

      <div class="ym-tool-modal-body">
        <div v-if="loading && !payload" class="ym-view-empty">正在加载脚本面板数据…</div>
        <template v-else-if="payload">
          <div v-if="payload.kpis.length > 0" class="ym-view-kpis">
            <div v-for="(k, idx) in payload.kpis" :key="idx" class="ym-view-kpi">
              <span class="ym-view-kpi-label">{{ k.label }}</span>
              <span class="ym-view-kpi-val tabular-nums" :class="`tone-${k.tone || 'default'}`">{{ k.value }}</span>
            </div>
          </div>

          <div v-if="payload.notice" class="ym-view-notice">{{ payload.notice }}</div>

          <div v-if="pendingConfirm" class="ym-confirm-bar">
            <span class="ym-confirm-text">{{ pendingConfirm.confirm }}</span>
            <div class="ym-confirm-btns">
              <VBtn size="x-small" color="default" variant="text" @click="pendingConfirm = null">取消</VBtn>
              <VBtn size="x-small" color="error" variant="flat" @click="confirmPending">确认执行</VBtn>
            </div>
          </div>

          <section v-if="payload.table" class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title tabular-nums">数据明细（{{ filteredRows.length }} / {{ payload.table.rows.length }}）</span>
              <VTextField
                v-if="payload.table.searchable"
                v-model="searchKeyword"
                label="筛选关键字"
                density="compact"
                variant="outlined"
                hide-details
                clearable
                style="max-inline-size: 260px"
              />
            </div>
            <div v-if="filteredRows.length === 0" class="ym-view-empty">暂无匹配数据</div>
            <div v-else class="ym-view-table-wrap">
              <table class="ym-view-table">
                <thead>
                  <tr>
                    <th v-for="(col, ci) in payload.table.columns" :key="ci">{{ col }}</th>
                    <th style="inline-size: 110px">状态</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="row in filteredRows" :key="row.id">
                    <td v-for="(cell, ci) in row.cells" :key="ci">{{ cell }}</td>
                    <td>
                      <VChip v-if="row.badge" size="x-small" :color="toneToColor(row.badge.tone)" variant="tonal">
                        {{ row.badge.text }}
                      </VChip>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>
        </template>
      </div>

      <div class="ym-tool-modal-foot">
        <span class="ym-foot-meta tabular-nums">刷新时间：{{ payload?.updated_at || '-' }}</span>
        <VSpacer />
        <VBtn size="small" color="default" variant="outlined" :loading="loading" @click="emit('refresh')">刷新</VBtn>
        <VBtn
          v-for="act in payload?.actions ?? []"
          :key="act.id"
          size="small"
          :color="toneToColor(act.tone)"
          :variant="act.tone === 'primary' ? 'flat' : 'tonal'"
          :loading="busyAction === act.id"
          :disabled="loading || (busyAction !== '' && busyAction !== act.id)"
          @click="triggerAction(act)"
        >
          {{ act.label }}
        </VBtn>
        <VBtn size="small" color="default" variant="text" @click="emit('update:modelValue', false)">关闭</VBtn>
      </div>
    </VCard>
  </VDialog>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-view-kpis {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
  gap: 10px;
}

.ym-view-kpi {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 10px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-bg-subtle);
}

.ym-view-kpi-label {
  color: var(--ym-ink-muted);
  font-size: 0.725rem;
}

.ym-view-kpi-val {
  color: var(--ym-ink);
  font-size: 1.2rem;
  font-weight: 700;

  &.tone-primary { color: var(--ym-primary); }
  &.tone-success { color: var(--ym-success); }
  &.tone-warning { color: var(--ym-warning); }
  &.tone-danger { color: var(--ym-danger); }
}

.ym-view-notice {
  padding: 9px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-primary-soft);
  color: var(--ym-ink-secondary);
  font-size: 0.78rem;
}

.ym-confirm-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 12px;
  border: 1px solid var(--ym-danger);
  border-radius: 10px;
  background: var(--ym-danger-soft);
}

.ym-confirm-text {
  color: var(--ym-ink);
  font-size: 0.8rem;
  font-weight: 600;
}

.ym-confirm-btns {
  display: flex;
  gap: 6px;
}

.ym-view-table-wrap {
  max-block-size: 320px;
  overflow: auto;
}

.ym-view-table {
  inline-size: 100%;
  border-collapse: collapse;
  font-size: 0.78rem;

  th {
    text-align: left;
    padding: 7px 10px;
    border-bottom: 1px solid var(--ym-border);
    color: var(--ym-ink-muted);
    font-weight: 600;
  }

  td {
    padding: 8px 10px;
    border-bottom: 1px solid var(--ym-border);
    color: var(--ym-ink-secondary);
  }
}

.ym-view-empty,
.ym-foot-meta {
  color: var(--ym-ink-muted);
  font-size: 0.78rem;
}
</style>

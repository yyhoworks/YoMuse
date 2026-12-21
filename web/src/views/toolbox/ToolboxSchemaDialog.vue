<script setup lang="ts">
import type { ToolboxFieldSchema, ToolboxRegistryItem } from './toolboxTypes'

const props = defineProps<{
  modelValue: boolean
  busy: boolean
  tool: ToolboxRegistryItem | null
  initialConfig: Record<string, unknown>
  configuredSecretKeys: string[]
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  save: [payload: { id: string; config: Record<string, unknown> }]
}>()

const dialogOpen = computed({
  get: () => props.modelValue,
  set: (v: boolean) => emit('update:modelValue', v),
})

const form = reactive<Record<string, unknown>>({})

const fields = computed<ToolboxFieldSchema[]>(() => props.tool?.schema ?? [])
const secretSet = computed(() => new Set(props.configuredSecretKeys))

watch(
  () => [props.modelValue, props.tool?.id, props.initialConfig] as const,
  ([open]) => {
    if (!open || !props.tool) return
    for (const k of Object.keys(form)) delete form[k]
    for (const f of fields.value) {
      if (f.type === 'password') {
        form[f.key] = ''
      } else if (Object.prototype.hasOwnProperty.call(props.initialConfig, f.key)) {
        form[f.key] = props.initialConfig[f.key]
      } else if (f.default !== undefined) {
        form[f.key] = f.default
      } else if (f.type === 'switch') {
        form[f.key] = false
      } else if (f.type === 'number') {
        form[f.key] = 0
      } else {
        form[f.key] = ''
      }
    }
  },
  { immediate: true },
)

function submit() {
  if (!props.tool) return
  const payload: Record<string, unknown> = {}
  for (const f of fields.value) {
    if (f.type === 'number') {
      const n = Number(form[f.key])
      payload[f.key] = Number.isFinite(n) ? n : 0
    } else if (f.type === 'switch') {
      payload[f.key] = Boolean(form[f.key])
    } else {
      payload[f.key] = form[f.key] ?? ''
    }
  }
  emit('save', { id: props.tool.id, config: payload })
}
</script>

<template>
  <VDialog v-model="dialogOpen" max-width="640" scrollable>
    <VCard v-if="tool" class="ym-tool-modal">
      <div class="ym-tool-modal-head">
        <div class="ym-tool-modal-heading">
          <h3 class="ym-tool-modal-title">配置 · {{ tool.name }}</h3>
          <p class="ym-tool-modal-sub">
            由脚本声明的 Schema 自动生成；密码 / Token 字段将在后端加密存储，留空保存可保持原密钥不变。
          </p>
        </div>
        <VBtn icon="mdi-close" size="small" variant="text" aria-label="关闭弹窗" @click="dialogOpen = false" />
      </div>

      <VCardText class="ym-tool-modal-body">
        <div v-if="fields.length === 0" class="ym-schema-empty">
          该脚本工具未声明可配置字段，可直接点击执行。
        </div>

        <div v-else class="ym-form-group">
          <div class="ym-field-stack">
            <template v-for="field in fields" :key="field.key">
              <div v-if="field.type === 'switch'" class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">{{ field.label }}</div>
                  <div v-if="field.hint" class="ym-toggle-desc">{{ field.hint }}</div>
                </div>
                <VSwitch
                  :model-value="Boolean(form[field.key])"
                  color="primary"
                  density="compact"
                  hide-details
                  @update:model-value="form[field.key] = Boolean($event)"
                />
              </div>

              <VSelect
                v-else-if="field.type === 'select'"
                v-model="form[field.key]"
                :label="field.label"
                :items="field.options ?? []"
                :hint="field.hint"
                :persistent-hint="Boolean(field.hint)"
                variant="outlined"
                density="comfortable"
              />

              <VTextarea
                v-else-if="field.type === 'textarea'"
                v-model="form[field.key]"
                :label="field.label"
                :placeholder="field.placeholder"
                :hint="field.hint"
                :persistent-hint="Boolean(field.hint)"
                rows="3"
                auto-grow
                variant="outlined"
                density="comfortable"
              />

              <VTextField
                v-else-if="field.type === 'number'"
                v-model.number="form[field.key]"
                type="number"
                :label="field.label"
                :placeholder="field.placeholder"
                :hint="field.hint"
                :persistent-hint="Boolean(field.hint)"
                variant="outlined"
                density="comfortable"
              />

              <VTextField
                v-else-if="field.type === 'password'"
                v-model="form[field.key]"
                type="password"
                autocomplete="new-password"
                :label="field.label"
                :placeholder="secretSet.has(field.key) ? '已加密配置（留空保持不变）' : (field.placeholder || '输入凭据或 Token')"
                :hint="field.hint || (secretSet.has(field.key) ? '当前已保存密钥，如需覆盖请填入新值' : undefined)"
                :persistent-hint="Boolean(field.hint) || secretSet.has(field.key)"
                persistent-placeholder
                variant="outlined"
                density="comfortable"
              />

              <VTextField
                v-else
                v-model="form[field.key]"
                :label="field.label"
                :placeholder="field.placeholder"
                :hint="field.hint"
                :persistent-hint="Boolean(field.hint)"
                variant="outlined"
                density="comfortable"
              />
            </template>
          </div>
        </div>
      </VCardText>

      <div class="ym-tool-modal-foot">
        <span class="ym-schema-id ym-mono">/data/tools/{{ tool.id }}.js</span>
        <VSpacer />
        <VBtn variant="text" @click="dialogOpen = false">取消</VBtn>
        <VBtn color="primary" variant="flat" :loading="busy" @click="submit">保存配置</VBtn>
      </div>
    </VCard>
  </VDialog>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-schema-empty {
  padding: 20px;
  color: var(--ym-ink-muted);
  font-size: 0.875rem;
  text-align: center;
}

.ym-schema-id {
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}
</style>

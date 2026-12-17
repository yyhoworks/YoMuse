<script setup lang="ts">
import type { CloudAccount, StrmRule } from './strmTypes'

export interface RuleDraft {
  id?: string
  name: string
  account_id: string
  remote_dir: string
  remote_path: string
  output_dir: string
  sync_subtitles: boolean
  sync_nfo: boolean
  linked_delete: boolean
  enabled: boolean
}

export interface AccountDraft {
  id?: string
  name: string
  provider: string
  root: string
  drive: string
  allow_proxy: boolean
  disabled: boolean
  secretValue: string
  accessToken: string
  refreshEndpoint: string
}

const props = defineProps<{
  modelValue: boolean
  kind: 'rule' | 'account'
  accounts: CloudAccount[]
  initialRule?: StrmRule | null
  initialAccount?: CloudAccount | null
  errorText?: string
  saving?: boolean
  busy?: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [open: boolean]
  'save-rule': [draft: RuleDraft]
  'delete-rule': [id: string]
  'save-account': [draft: AccountDraft]
  'delete-account': [id: string]
  'browse-remote': [accountId: string]
}>()

const providerOptions = [
  { title: '115 网盘', value: '115' },
  { title: '移动云盘 (139)', value: '139' },
  { title: '夸克网页', value: 'quark' },
  { title: '夸克 TV', value: 'quarktv' },
  { title: '阿里云盘 OpenAPI', value: 'ali' },
]

const ruleForm = reactive<RuleDraft>({
  name: '',
  account_id: '',
  remote_dir: '0',
  remote_path: '/',
  output_dir: '',
  sync_subtitles: true,
  sync_nfo: false,
  linked_delete: true,
  enabled: true,
})

const accountForm = reactive<AccountDraft>({
  name: '',
  provider: '115',
  root: '0',
  drive: '',
  allow_proxy: false,
  disabled: false,
  secretValue: '',
  accessToken: '',
  refreshEndpoint: '',
})

const isEditing = computed(() =>
  props.kind === 'rule' ? Boolean(ruleForm.id) : Boolean(accountForm.id),
)

function syncFromProps() {
  if (props.kind === 'rule') {
    const r = props.initialRule
    Object.assign(ruleForm, {
      id: r?.id,
      name: r?.name ?? '',
      account_id: r?.account_id ?? props.accounts[0]?.id ?? '',
      remote_dir: r?.remote_dir ?? '0',
      remote_path: r?.remote_path ?? '/',
      output_dir: r?.output_dir ?? '',
      sync_subtitles: r?.sync_subtitles ?? true,
      sync_nfo: r?.sync_nfo ?? false,
      linked_delete: r?.linked_delete ?? true,
      enabled: r?.enabled ?? true,
    })
  } else {
    const a = props.initialAccount
    Object.assign(accountForm, {
      id: a?.id,
      name: a?.name ?? '',
      provider: a?.provider ?? '115',
      root: a?.root ?? '0',
      drive: a?.drive ?? '',
      allow_proxy: a?.allow_proxy ?? false,
      disabled: a?.disabled ?? false,
      secretValue: '',
      accessToken: '',
      refreshEndpoint: '',
    })
  }
}

function applyPickedDirectory(folderId: string, remotePath: string, accountId?: string) {
  if (accountId) {
    ruleForm.account_id = accountId
  }
  ruleForm.remote_dir = folderId
  ruleForm.remote_path = remotePath
  if (!ruleForm.name.trim()) {
    const seg = remotePath.split('/').filter(Boolean).pop()
    if (seg) ruleForm.name = seg
  }
}

defineExpose({ applyPickedDirectory })

watch(
  () => [props.modelValue, props.kind, props.initialRule?.id, props.initialAccount?.id],
  ([open]) => {
    if (open) syncFromProps()
  },
)
</script>

<template>
  <VDialog
    :model-value="modelValue"
    max-width="540"
    scrollable
    @update:model-value="emit('update:modelValue', $event)"
  >
    <VCard class="ym-drawer-shell">
      <div class="ym-drawer-head">
        <span class="ym-drawer-title">
          {{ kind === 'rule' ? (isEditing ? '编辑规则' : '新增规则') : (isEditing ? '编辑网盘' : '添加网盘') }}
        </span>
        <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="emit('update:modelValue', false)" />
      </div>

      <div class="ym-drawer-body">
        <VAlert v-if="errorText" type="error" variant="tonal" density="compact" class="mb-3">
          {{ errorText }}
        </VAlert>
        <template v-if="kind === 'rule'">
          <VTextField v-model="ruleForm.name" label="规则名称" density="compact" variant="outlined" class="mb-3" />
          <VSelect
            v-model="ruleForm.account_id"
            :items="accounts"
            item-title="name"
            item-value="id"
            label="所属网盘"
            density="compact"
            variant="outlined"
            class="mb-3"
          />
          <div class="d-flex align-start gap-2 mb-3">
            <VTextField
              v-model="ruleForm.remote_path"
              label="云端路径"
              density="compact"
              variant="outlined"
              hide-details
              class="flex-grow-1"
            />
            <VBtn
              size="small"
              color="primary"
              variant="tonal"
              height="40"
              :disabled="!ruleForm.account_id"
              @click="emit('browse-remote', ruleForm.account_id)"
            >
              浏览
            </VBtn>
          </div>
          <VTextField
            v-model="ruleForm.remote_dir"
            label="云端目录 ID"
            density="compact"
            variant="outlined"
            class="mb-3"
          />
          <VTextField
            v-model="ruleForm.output_dir"
            label="本地 STRM 输出目录"
            density="compact"
            variant="outlined"
            class="mb-3"
          />
          <div class="ym-switch-list">
            <VSwitch v-model="ruleForm.enabled" label="启用规则" color="primary" density="compact" hide-details />
            <VSwitch v-model="ruleForm.sync_subtitles" label="同步外挂字幕" color="primary" density="compact" hide-details />
            <VSwitch v-model="ruleForm.linked_delete" label="Emby 延迟回收站联动删除" color="primary" density="compact" hide-details />
          </div>
        </template>

        <template v-else>
          <VTextField v-model="accountForm.name" label="账号名称" density="compact" variant="outlined" class="mb-3" />
          <VSelect
            v-model="accountForm.provider"
            :items="providerOptions"
            label="网盘通道"
            density="compact"
            variant="outlined"
            class="mb-3"
          />
          <VTextField v-model="accountForm.root" label="根目录 ID（默认 0）" density="compact" variant="outlined" class="mb-3" />
          <VTextField
            v-if="accountForm.provider === 'ali'"
            v-model="accountForm.drive"
            label="阿里 drive_id"
            density="compact"
            variant="outlined"
            class="mb-3"
          />
          <template v-if="accountForm.provider === 'quarktv'">
            <VTextarea
              v-model="accountForm.accessToken"
              :label="isEditing ? '更新 Access Token（留空保留原值）' : 'Access Token（推荐直接填写）'"
              rows="2"
              density="compact"
              variant="outlined"
              class="mb-3"
            />
            <VTextarea
              v-model="accountForm.secretValue"
              :label="isEditing ? '更新 Refresh Token（可选，配合 HTTPS 续期服务）' : 'Refresh Token（可选，配合 HTTPS 续期服务）'"
              rows="2"
              density="compact"
              variant="outlined"
              class="mb-3"
            />
            <VTextField
              v-model="accountForm.refreshEndpoint"
              label="HTTPS 续期服务地址（可选，仅用 Refresh Token 时必填）"
              placeholder="例如 https://refresh.example.test/quarktv"
              density="compact"
              variant="outlined"
              class="mb-3"
            />
          </template>
          <VTextarea
            v-else
            v-model="accountForm.secretValue"
            :label="isEditing ? '更新凭据（留空则保留原凭据）' : '凭据（Cookie / Token）'"
            rows="3"
            density="compact"
            variant="outlined"
            class="mb-3"
          />
          <div class="ym-switch-list">
            <VSwitch v-model="accountForm.allow_proxy" label="允许服务器中转" color="primary" density="compact" hide-details />
            <VSwitch v-if="isEditing" v-model="accountForm.disabled" label="停用此账号" color="warning" density="compact" hide-details />
          </div>
        </template>
      </div>

      <div class="ym-drawer-foot">
        <VBtn
          v-if="isEditing && kind === 'rule' && ruleForm.id"
          size="small"
          color="error"
          variant="tonal"
          :disabled="busy || saving"
          @click="emit('delete-rule', ruleForm.id)"
        >
          删除规则
        </VBtn>
        <VBtn
          v-else-if="isEditing && kind === 'account' && accountForm.id"
          size="small"
          color="error"
          variant="tonal"
          :disabled="busy || saving"
          @click="emit('delete-account', accountForm.id)"
        >
          删除账号
        </VBtn>
        <VSpacer />
        <VBtn size="small" color="default" variant="text" :disabled="busy || saving" @click="emit('update:modelValue', false)">取消</VBtn>
        <VBtn
          size="small"
          color="primary"
          variant="flat"
          :loading="saving"
          :disabled="busy"
          @click="kind === 'rule' ? emit('save-rule', { ...ruleForm }) : emit('save-account', { ...accountForm })"
        >
          保存
        </VBtn>
      </div>
    </VCard>
  </VDialog>
</template>

<style lang="scss" scoped>
.ym-drawer-shell {
  display: flex;
  flex-direction: column;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-modal, 22px);
  background: var(--ym-surface);
  overflow: hidden;
}

.ym-drawer-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 15px 18px;
  border-block-end: 1px solid var(--ym-border);
}

.ym-drawer-title {
  color: var(--ym-ink);
  font-size: 15px;
  font-weight: 700;
}

.ym-drawer-body {
  flex: 1 1 auto;
  overflow-y: auto;
  padding: 18px;
}

.ym-switch-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-block-start: 6px;
  border-block-start: 1px solid var(--ym-border);
}

.ym-drawer-foot {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 13px 18px;
  border-block-start: 1px solid var(--ym-border);
}
</style>

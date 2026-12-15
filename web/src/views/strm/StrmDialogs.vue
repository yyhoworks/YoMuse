<script setup lang="ts">
export interface StrmRuleOption {
  id: string
  name: string
}

export interface CloudAccountOption {
  id: string
  name: string
}

export interface DirFormPayload {
  rule_id: string
  sub_folder_id: string
  sub_rel_path: string
}

export interface AccountFormPayload {
  name: string
  provider: string
  root: string
  drive: string
  allow_proxy: boolean
  secretValue: string
}

export interface RuleFormPayload {
  name: string
  account_id: string
  remote_dir: string
  remote_path: string
  output_dir: string
  sync_subtitles: boolean
  linked_delete: boolean
  enabled: boolean
}

const props = defineProps<{
  dirDialogOpen: boolean
  accountDialogOpen: boolean
  ruleDialogOpen: boolean
  dirForm: DirFormPayload
  accountForm: AccountFormPayload
  ruleForm: RuleFormPayload
  rules: StrmRuleOption[]
  accounts: CloudAccountOption[]
}>()

const emit = defineEmits<{
  'update:dirDialogOpen': [value: boolean]
  'update:accountDialogOpen': [value: boolean]
  'update:ruleDialogOpen': [value: boolean]
  'submitDir': [payload: DirFormPayload]
  'submitAccount': [payload: AccountFormPayload]
  'submitRule': [payload: RuleFormPayload]
}>()

const localDirForm = reactive<DirFormPayload>({ ...props.dirForm })
const localAccountForm = reactive<AccountFormPayload>({ ...props.accountForm })
const localRuleForm = reactive<RuleFormPayload>({ ...props.ruleForm })

watch(
  () => props.dirDialogOpen,
  open => {
    if (open) Object.assign(localDirForm, props.dirForm)
  },
)

watch(
  () => props.accountDialogOpen,
  open => {
    if (open) Object.assign(localAccountForm, props.accountForm)
  },
)

watch(
  () => props.ruleDialogOpen,
  open => {
    if (open) Object.assign(localRuleForm, props.ruleForm)
  },
)
</script>

<template>
  <VDialog :model-value="dirDialogOpen" max-width="500" @update:model-value="emit('update:dirDialogOpen', $event)">
    <VCard>
      <VCardTitle>指定目录生成 STRM</VCardTitle>
      <VCardText>
        <VSelect v-model="localDirForm.rule_id" :items="rules" item-title="name" item-value="id" label="所属 STRM 规则" density="compact" class="mb-3" />
        <VTextField v-model="localDirForm.sub_folder_id" label="云端目录 ID（如 115 cid）" density="compact" class="mb-3" />
        <VTextField v-model="localDirForm.sub_rel_path" label="相对输出子路径（可选，如 电影/4K）" density="compact" />
      </VCardText>
      <VCardActions>
        <VSpacer />
        <VBtn variant="text" @click="emit('update:dirDialogOpen', false)">取消</VBtn>
        <VBtn color="primary" variant="flat" @click="emit('submitDir', { ...localDirForm })">开始生成</VBtn>
      </VCardActions>
    </VCard>
  </VDialog>

  <VDialog :model-value="accountDialogOpen" max-width="500" @update:model-value="emit('update:accountDialogOpen', $event)">
    <VCard>
      <VCardTitle>添加网盘账号</VCardTitle>
      <VCardText>
        <VTextField v-model="localAccountForm.name" label="账号名称" density="compact" class="mb-3" />
        <VSelect
          v-model="localAccountForm.provider"
          :items="[
            { title: '115 网盘', value: '115' },
            { title: '移动云盘 (新版)', value: '139' },
            { title: '夸克网页', value: 'quark' },
            { title: '夸克 TV', value: 'quarktv' },
            { title: '阿里云盘 OpenAPI', value: 'ali' },
          ]"
          label="网盘通道"
          density="compact"
          class="mb-3"
        />
        <VTextField v-model="localAccountForm.root" label="根目录 ID（115 默认 0）" density="compact" class="mb-3" />
        <VTextField v-if="localAccountForm.provider === 'ali'" v-model="localAccountForm.drive" label="阿里 drive_id" density="compact" class="mb-3" />
        <VTextarea v-model="localAccountForm.secretValue" label="凭据（Cookie / Authorization / Refresh Token）" rows="3" density="compact" class="mb-2" />
        <VSwitch v-model="localAccountForm.allow_proxy" label="允许服务器中转（302 失败或夸克网页通道时开启）" color="primary" hide-details />
      </VCardText>
      <VCardActions>
        <VSpacer />
        <VBtn variant="text" @click="emit('update:accountDialogOpen', false)">取消</VBtn>
        <VBtn color="primary" variant="flat" @click="emit('submitAccount', { ...localAccountForm })">保存账号</VBtn>
      </VCardActions>
    </VCard>
  </VDialog>

  <VDialog :model-value="ruleDialogOpen" max-width="500" @update:model-value="emit('update:ruleDialogOpen', $event)">
    <VCard>
      <VCardTitle>新增 STRM 目录规则</VCardTitle>
      <VCardText>
        <VTextField v-model="localRuleForm.name" label="规则名称" density="compact" class="mb-3" />
        <VSelect v-model="localRuleForm.account_id" :items="accounts" item-title="name" item-value="id" label="所属网盘账号" density="compact" class="mb-3" />
        <VTextField v-model="localRuleForm.remote_dir" label="云端起始目录 ID" density="compact" class="mb-3" />
        <VTextField v-model="localRuleForm.remote_path" label="云端路径备注（如 /影视库）" density="compact" class="mb-3" />
        <VTextField v-model="localRuleForm.output_dir" label="本地 STRM 输出目录" density="compact" class="mb-2" />
        <VSwitch v-model="localRuleForm.sync_subtitles" label="同步匹配外挂字幕" color="primary" hide-details />
        <VSwitch v-model="localRuleForm.linked_delete" label="启用 Emby 联动删除（仅移入回收站）" color="primary" hide-details />
      </VCardText>
      <VCardActions>
        <VSpacer />
        <VBtn variant="text" @click="emit('update:ruleDialogOpen', false)">取消</VBtn>
        <VBtn color="primary" variant="flat" @click="emit('submitRule', { ...localRuleForm })">保存规则</VBtn>
      </VCardActions>
    </VCard>
  </VDialog>
</template>

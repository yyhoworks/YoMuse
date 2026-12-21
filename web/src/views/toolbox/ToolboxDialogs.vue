<script setup lang="ts">
import type {
  LinkedDeleteConfig,
  SubscribeGuardConfig,
  ToolboxDialogKind,
} from './toolboxTypes'

const props = defineProps<{
  activeDialog: ToolboxDialogKind
  busy: boolean
  subscribeGuardConfig: SubscribeGuardConfig
  linkedDeleteConfig: LinkedDeleteConfig
  webhookUrl: string
}>()

const emit = defineEmits<{
  'close': []
  'run-tracker-replace': [origUrl: string, newUrl: string]
  'save-linked-delete': [cfg: LinkedDeleteConfig]
  'save-subscribe-guard': [cfg: SubscribeGuardConfig]
  'copy-webhook': []
}>()

const guardForm = reactive<SubscribeGuardConfig>({ ...props.subscribeGuardConfig })
const linkedForm = reactive<LinkedDeleteConfig>({ ...props.linkedDeleteConfig })
const trackerOrig = ref('')
const trackerNew = ref('')

const isOpen = computed(
  () =>
    props.activeDialog === 'tracker_replace' ||
    props.activeDialog === 'linked_delete' ||
    props.activeDialog === 'subscribe_guard',
)

watch(
  () => props.activeDialog,
  dialog => {
    if (dialog === 'subscribe_guard') {
      Object.assign(guardForm, props.subscribeGuardConfig)
    } else if (dialog === 'linked_delete') {
      Object.assign(linkedForm, props.linkedDeleteConfig, { webhook_secret: '' })
    } else if (dialog === 'tracker_replace') {
      trackerOrig.value = ''
      trackerNew.value = ''
    }
  },
)

const dialogMeta = computed(() => {
  switch (props.activeDialog) {
    case 'tracker_replace':
      return { title: '批量替换 Tracker', sub: '在 qBittorrent 全部种子中查找并替换匹配的 Tracker 片段' }
    case 'linked_delete':
      return { title: 'Emby 联动删除', sub: '接收 Emby 删片 Webhook，延迟清理本地文件或移入云端回收站' }
    case 'subscribe_guard':
      return { title: '追剧保护助手', sub: '每 30 分钟自动巡检长期停更休眠、卡种换源与洗版提升' }
    default:
      return { title: '', sub: '' }
  }
})
</script>

<template>
  <VDialog :model-value="isOpen" max-width="640" scrollable @update:model-value="!$event && emit('close')">
    <VCard class="ym-tool-modal">
      <div class="ym-tool-modal-head">
        <div class="ym-tool-modal-heading">
          <h2 class="ym-tool-modal-title">{{ dialogMeta.title }}</h2>
          <p class="ym-tool-modal-sub">{{ dialogMeta.sub }}</p>
        </div>
        <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="emit('close')" />
      </div>

      <div class="ym-tool-modal-body">
        <!-- Tracker Replace -->
        <template v-if="activeDialog === 'tracker_replace'">
          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">Tracker 查找与替换</span>
              <span class="ym-group-tip">执行前请仔细核对原片段与目标片段拼写</span>
            </div>
            <div class="ym-field-stack">
              <VTextField v-model="trackerOrig" label="原 Tracker 域名或关键词" placeholder="例如 old-tracker.example.test" density="compact" variant="outlined" hide-details />
              <VTextField v-model="trackerNew" label="目标 Tracker 域名或关键词" placeholder="例如 new-tracker.example.test" density="compact" variant="outlined" hide-details />
            </div>
          </section>
        </template>

        <!-- Emby Linked Delete -->
        <template v-else-if="activeDialog === 'linked_delete'">
          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">Emby Webhook 回调地址</span>
              <span class="ym-group-tip">在 Emby 勾选 library.deleted 事件</span>
            </div>
            <div class="ym-webhook-row">
              <code class="ym-webhook-url">{{ webhookUrl }}</code>
              <VBtn size="small" color="primary" variant="tonal" prepend-icon="mdi-content-copy" @click="emit('copy-webhook')">
                复制
              </VBtn>
            </div>
            <div class="ym-webhook-hint">
              支持独立 Webhook 密钥，或直接复用已配置的 Emby API Key 鉴权（也支持请求头 X-Webhook-Secret）。
            </div>
          </section>

          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">延迟与鉴权参数</span>
              <span class="ym-group-tip">倒计时结束前可在 STRM 维护页随时撤销</span>
            </div>
            <div class="ym-field-grid ym-field-grid--2">
              <VTextField v-model.number="linkedForm.delay_seconds" label="延迟回收站等待时长（秒）" type="number" min="0" density="compact" variant="outlined" hide-details />
              <VTextField
                v-model="linkedForm.webhook_secret"
                :label="linkedForm.secret_configured ? '更新独立密钥（留空保留）' : '独立 Webhook 密钥（可选）'"
                type="password"
                density="compact"
                variant="outlined"
                hide-details
              />
            </div>
          </section>
        </template>

        <!-- Subscribe Guard -->
        <template v-else-if="activeDialog === 'subscribe_guard'">
          <section class="ym-form-group">
            <div class="ym-group-title">守护开关</div>
            <div class="ym-toggle-list">
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">启用追剧保护自动巡检</div>
                  <div class="ym-toggle-desc">每 30 分钟巡检：自动包含洗版单集转全季与手动删种自动补搜</div>
                </div>
                <VSwitch v-model="guardForm.enabled" color="primary" density="compact" hide-details />
              </div>
            </div>
          </section>

          <section class="ym-form-group">
            <div class="ym-group-title">阈值参数</div>
            <div class="ym-field-grid ym-field-grid--2">
              <VTextField v-model.number="guardForm.idle_days" label="长期无更新自动休眠（天）" type="number" min="7" density="compact" variant="outlined" hide-details />
              <VTextField v-model.number="guardForm.stall_hours" label="种子卡死超时换源（小时）" type="number" min="1" density="compact" variant="outlined" hide-details />
            </div>
          </section>
        </template>
      </div>

      <div class="ym-tool-modal-foot">
        <VSpacer />
        <VBtn size="small" color="default" variant="text" :disabled="busy" @click="emit('close')">取消</VBtn>
        <VBtn
          v-if="activeDialog === 'tracker_replace'"
          size="small"
          color="primary"
          variant="flat"
          :loading="busy"
          :disabled="!trackerOrig.trim() || !trackerNew.trim()"
          @click="emit('run-tracker-replace', trackerOrig.trim(), trackerNew.trim())"
        >
          执行批量替换
        </VBtn>
        <VBtn
          v-else-if="activeDialog === 'linked_delete'"
          size="small"
          color="primary"
          variant="flat"
          :loading="busy"
          @click="emit('save-linked-delete', { ...linkedForm })"
        >
          保存配置
        </VBtn>
        <VBtn
          v-else-if="activeDialog === 'subscribe_guard'"
          size="small"
          color="primary"
          variant="flat"
          :loading="busy"
          @click="emit('save-subscribe-guard', { ...guardForm })"
        >
          保存配置
        </VBtn>
      </div>
    </VCard>
  </VDialog>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-webhook-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ym-webhook-url {
  flex: 1;
  min-inline-size: 0;
  padding: 8px 11px;
  border: 1px solid var(--ym-border);
  border-radius: 9px;
  background: var(--ym-bg);
  color: var(--ym-primary);
  font-size: 0.75rem;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ym-webhook-hint {
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
  line-height: 1.45;
}
</style>

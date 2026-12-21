<script setup lang="ts">
const props = defineProps<{
  mode: 'create' | 'edit'
  scriptId: string
  parsedEvents: string[]
  parsedPermissions: string[]
  parsedWebhook: boolean
  webhookToken: string
  rotatingWebhook: boolean
}>()

const emit = defineEmits<{
  'copy-webhook': [url: string]
  'rotate-webhook': []
}>()

const eventCatalog = [
  { id: 'download.added', desc: '向 qB 推送新种子成功后异步触发，传入标题 / 站点 / 分类 / 标签' },
  { id: 'transfer.done', desc: '媒体整理入库完成后触发，传入 TMDB ID / 季集 / 源路径 / 目标路径' },
  { id: 'subscribe.completed', desc: '追剧保护确认订阅完结时触发，适合外部归档或定制推送' },
  { id: 'emby.webhook', desc: '转发 Emby Webhook 事件（含播放完成与入库），适合 Trakt / 豆瓣同步' },
]

const permissionCatalog = [
  { id: 'qb.write', desc: '允许修改 qB 分类、增删标签、暂停/恢复与限速（永久不含删种）' },
  { id: 'subscribes.write', desc: '允许新建追剧订阅或切换订阅状态（R / S / P）' },
  { id: 'http.extended', desc: '单次 HTTP 请求配额由 30 次放宽至 200 次（批处理媒体库专用）' },
]

const webhookEndpoint = computed(() => {
  const origin = typeof window !== 'undefined' ? window.location.origin : 'http://192.168.1.x:8798'
  const id = props.scriptId || '<script_id>'
  const tok = props.webhookToken || '<保存脚本后自动生成密钥>'
  return `${origin}/api/v1/toolbox/scripts/${encodeURIComponent(id)}/hook?token=${tok}`
})
</script>

<template>
  <div class="ym-tab-stack">
    <section class="ym-form-group">
      <div class="ym-group-head">
        <span class="ym-group-title">已绑定的内核事件触发器（自动解析自 exports.meta.events）</span>
        <span class="ym-group-tip">支持同时组合 Cron 定时、事件钩子与 Webhook</span>
      </div>
      <div class="ym-perm-grid">
        <div v-for="ev in eventCatalog" :key="ev.id" class="ym-perm-card">
          <div class="ym-perm-copy">
            <div class="ym-perm-name ym-mono">{{ ev.id }}</div>
            <div class="ym-perm-desc">{{ ev.desc }}</div>
          </div>
          <VChip
            size="x-small"
            :color="parsedEvents.includes(ev.id) ? 'success' : 'default'"
            variant="tonal"
          >
            {{ parsedEvents.includes(ev.id) ? '已监听' : '未监听' }}
          </VChip>
        </div>
      </div>
    </section>

    <section class="ym-form-group">
      <div class="ym-group-head">
        <span class="ym-group-title">独立 Webhook 回调入口（导出 exports.onWebhook 时启用）</span>
        <VChip size="x-small" :color="parsedWebhook ? 'primary' : 'default'" variant="tonal">
          {{ parsedWebhook ? '已声明 onWebhook' : '未启用' }}
        </VChip>
      </div>
      <div v-if="parsedWebhook" class="ym-webhook-row">
        <code class="ym-webhook-url ym-mono">{{ webhookEndpoint }}</code>
        <VBtn
          size="small"
          color="primary"
          variant="tonal"
          :disabled="!webhookToken"
          @click="emit('copy-webhook', webhookEndpoint)"
        >
          复制地址
        </VBtn>
        <VBtn
          v-if="mode === 'edit'"
          size="small"
          color="default"
          variant="outlined"
          :loading="rotatingWebhook"
          @click="emit('rotate-webhook')"
        >
          重置密钥
        </VBtn>
      </div>
      <div v-else class="ym-perm-desc">
        在代码中声明 <code>exports.meta.webhook = true</code> 并导出 <code>exports.onWebhook = function(req, ctx)</code> 即可获得带独立密钥的外部调用地址。
      </div>
      <div v-if="parsedWebhook && !webhookToken" class="ym-perm-desc">
        首次保存脚本后系统将自动签发独立的加密 Webhook 密钥（支持 URL <code>?token=</code> 或请求头 <code>X-Webhook-Token</code>）。
      </div>
    </section>

    <section class="ym-form-group">
      <div class="ym-group-head">
        <span class="ym-group-title">安全权限审计清单（最小权限原则 · 未声明的写接口将被沙箱拦截）</span>
        <span class="ym-group-tip">磁盘读写、Shell 命令与核心库直连永久隔离</span>
      </div>
      <div class="ym-perm-grid">
        <div v-for="perm in permissionCatalog" :key="perm.id" class="ym-perm-card">
          <div class="ym-perm-copy">
            <div class="ym-perm-name ym-mono">{{ perm.id }}</div>
            <div class="ym-perm-desc">{{ perm.desc }}</div>
          </div>
          <VChip
            size="x-small"
            :color="parsedPermissions.includes(perm.id) ? 'warning' : 'default'"
            variant="tonal"
          >
            {{ parsedPermissions.includes(perm.id) ? '已申请' : '未申请' }}
          </VChip>
        </div>

        <div class="ym-perm-card">
          <div class="ym-perm-copy">
            <div class="ym-perm-name ym-mono">fs / exec / db / qb.delete</div>
            <div class="ym-perm-desc">宿主机磁盘、系统命令、数据库直连与删种能力永久隔离不可申请</div>
          </div>
          <VChip size="x-small" color="error" variant="tonal">永久禁止</VChip>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-tab-stack {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.ym-mono {
  font-family: var(--ym-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
}

.ym-perm-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.ym-perm-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 11px;
  background: var(--ym-surface);
}

.ym-perm-copy {
  min-inline-size: 0;
}

.ym-perm-name {
  color: var(--ym-ink);
  font-size: 0.78125rem;
  font-weight: 600;
}

.ym-perm-desc {
  margin-top: 2px;
  color: var(--ym-ink-muted);
  font-size: 0.725rem;
  line-height: 1.45;
}

.ym-webhook-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.ym-webhook-url {
  flex: 1 1 280px;
  min-inline-size: 0;
  overflow: hidden;
  padding: 8px 11px;
  border: 1px solid var(--ym-border);
  border-radius: 9px;
  background: var(--ym-surface);
  color: var(--ym-primary);
  font-size: 0.75rem;
  text-overflow: ellipsis;
  white-space: nowrap;
}

@media (max-width: 720px) {
  .ym-perm-grid {
    grid-template-columns: 1fr;
  }
}
</style>

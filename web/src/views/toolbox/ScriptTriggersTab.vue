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
  { id: 'qb.write', tier: '常规', risk: 'normal', desc: '修改 qBittorrent 分类、增删标签、暂停/恢复与限速' },
  { id: 'tr.write', tier: '常规', risk: 'normal', desc: '修改 Transmission 标签、暂停/恢复与限速' },
  { id: 'subscribes.write', tier: '常规', risk: 'normal', desc: '新建追剧订阅、更新过滤/洗版/集数规则、切换状态或删除订阅' },
  { id: 'sites.write', tier: '常规', risk: 'normal', desc: '切换站点启用/停用状态（站点 Cookie 与凭据不暴露给脚本）' },
  { id: 'emby.write', tier: '常规', risk: 'normal', desc: '通过相对路径向 Emby / Jellyfin 提交 JSON 写回请求（API Key 由内核代管）' },
  { id: 'fs.read', tier: '常规', risk: 'normal', desc: '读取本地目录列表、文件状态与文本内容（ctx.fs.list / stat / readText）' },
  { id: 'http.extended', tier: '常规', risk: 'normal', desc: '单次 HTTP 请求配额由 30 次放宽至 200 次（批处理媒体库专用）' },
  { id: 'downloader.add', tier: '扩展写', risk: 'extended', desc: '向 QB / TR 推送种子任务（http/https/magnet）' },
  { id: 'fs.write', tier: '扩展写', risk: 'extended', desc: '写入文本、建目录、重命名、硬链接与复制文件（ctx.fs.writeText / mkdir / rename / link / copy）' },
  { id: 'downloader.delete', tier: '高危', risk: 'high', desc: '删除 QB / TR 种子任务（可选 deleteFiles 删文件与 respectHR 跳过 H&R，安装/更新需明确确认）' },
  { id: 'fs.delete', tier: '高危', risk: 'high', desc: '删除本地文件或目录（ctx.fs.remove，支持可选 recursive，安装/更新需明确确认）' },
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
        <span class="ym-group-title">三档安全权限清单（常规 · 扩展写 · 高危 · 未声明接口将被沙箱拦截）</span>
        <span class="ym-group-tip">知情授权模式：声明权限并人工确认后放手执行</span>
      </div>
      <div class="ym-perm-grid">
        <div v-for="perm in permissionCatalog" :key="perm.id" class="ym-perm-card">
          <div class="ym-perm-copy">
            <div class="ym-perm-name ym-mono">
              {{ perm.id }}
              <VChip
                size="x-small"
                :color="perm.risk === 'high' ? 'error' : (perm.risk === 'extended' ? 'warning' : 'default')"
                variant="tonal"
                class="ml-1"
              >
                {{ perm.tier }}
              </VChip>
            </div>
            <div class="ym-perm-desc">{{ perm.desc }}</div>
          </div>
          <VChip
            size="x-small"
            :color="parsedPermissions.includes(perm.id) ? (perm.risk === 'high' ? 'error' : (perm.risk === 'extended' ? 'warning' : 'primary')) : 'default'"
            variant="tonal"
          >
            {{ parsedPermissions.includes(perm.id) ? (perm.risk === 'high' ? '高危 · 已申请' : '已申请') : '未申请' }}
          </VChip>
        </div>

        <div class="ym-perm-card">
          <div class="ym-perm-copy">
            <div class="ym-perm-name ym-mono">exec / raw-db / secrets</div>
            <div class="ym-perm-desc">系统 Shell 命令、SQLite 直连与站方 Cookie/API Key 凭据始终由内核隔离</div>
          </div>
          <VChip size="x-small" color="error" variant="tonal">内核隔离</VChip>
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

<script setup lang="ts">
import type { AutoSignInConfig, SignInHistoryRecord, SiteSignInStatusResponse } from './toolboxUpgradeTypes'

const props = defineProps<{
  modelValue: boolean
  initialTab?: 'history' | 'policy'
  busy: boolean
  busyAction: string
  status: SiteSignInStatusResponse
}>()

const emit = defineEmits<{
  'update:modelValue': [val: boolean]
  'save': [cfg: AutoSignInConfig]
  'run': [siteId: string, force: boolean]
  'clear-cache': []
}>()

const activeTab = ref<'history' | 'policy'>('history')
const historyFilter = ref<'all' | 'ok' | 'warn' | 'skip'>('all')
const form = reactive<AutoSignInConfig>({
  ...props.status.config,
  sign_sites: [...props.status.config.sign_sites],
  login_sites: [...props.status.config.login_sites],
  site_adapters: { ...props.status.config.site_adapters },
})

watch(
  () => [props.modelValue, props.status.config] as const,
  ([open]) => {
    if (open) {
      if (props.initialTab) activeTab.value = props.initialTab
      Object.assign(form, {
        ...props.status.config,
        sign_sites: [...props.status.config.sign_sites],
        login_sites: [...props.status.config.login_sites],
        site_adapters: { ...props.status.config.site_adapters },
      })
    }
  },
  { deep: true },
)

const filteredHistory = computed(() => {
  const list = props.status.history
  if (historyFilter.value === 'all') return list.slice(0, 120)
  if (historyFilter.value === 'ok') return list.filter(h => h.status === 'ok' || h.status === 'login_ok').slice(0, 120)
  if (historyFilter.value === 'warn') return list.filter(h => h.status === 'failed' || h.status === 'cookie_expired').slice(0, 120)
  return list.filter(h => h.status === 'no_page' || h.status === 'skipped' || h.status === 'ignored').slice(0, 120)
})

function isAllSelected(list: string[]) {
  return list.includes('all')
}

function isSiteChecked(list: string[], id: string) {
  return list.includes('all') || list.includes(id)
}

function toggleAll(field: 'sign_sites' | 'login_sites') {
  if (form[field].includes('all')) {
    form[field] = []
  } else {
    form[field] = ['all']
  }
}

function toggleSite(field: 'sign_sites' | 'login_sites', id: string) {
  if (form[field].includes('all')) {
    form[field] = props.status.sites.map(s => s.id).filter(x => x !== id)
    return
  }
  if (form[field].includes(id)) {
    form[field] = form[field].filter(x => x !== id)
  } else {
    form[field] = [...form[field], id]
  }
}

function badgeFor(r: SignInHistoryRecord): { text: string; color: string } {
  switch (r.status) {
    case 'ok':
      return { text: '签到成功', color: 'success' }
    case 'login_ok':
      return { text: '登录保号', color: 'primary' }
    case 'cookie_expired':
      return { text: 'Cookie 失效', color: 'error' }
    case 'failed':
      return { text: '失败', color: 'warning' }
    case 'no_page':
      return { text: '无签到页', color: 'default' }
    case 'ignored':
      return { text: '已忽略', color: 'default' }
    default:
      return { text: '跳过', color: 'default' }
  }
}
</script>

<template>
  <VDialog :model-value="modelValue" max-width="920" scrollable @update:model-value="emit('update:modelValue', $event)">
    <VCard class="ym-tool-modal">
      <div class="ym-tool-modal-head">
        <div class="ym-tool-modal-heading">
          <h2 class="ym-tool-modal-title">站点自动签到工作台</h2>
          <p class="ym-tool-modal-sub">对齐 AutoSignIn 核心能力：签到 + 模拟登录保号双轨、Cookie 失效精判、随机/Cron/时段调度、当日缓存与 14 天历史</p>
        </div>
        <VBtn icon="mdi-close" size="small" color="default" variant="text" aria-label="关闭" @click="emit('update:modelValue', false)" />
      </div>

      <div class="ym-wb-tabs">
        <VBtn size="small" :variant="activeTab === 'history' ? 'tonal' : 'text'" :color="activeTab === 'history' ? 'primary' : 'default'" @click="activeTab = 'history'">
          近 14 天签到与保号明细
        </VBtn>
        <VBtn size="small" :variant="activeTab === 'policy' ? 'tonal' : 'text'" :color="activeTab === 'policy' ? 'primary' : 'default'" @click="activeTab = 'policy'">
          策略与站点选择
        </VBtn>
      </div>

      <div class="ym-tool-modal-body">
        <div class="ym-wb-kpi-grid">
          <div class="ym-wb-kpi">
            <span class="ym-wb-kpi-label">今日签到成功</span>
            <span class="ym-wb-kpi-val ym-wb-kpi-val--success tabular-nums">{{ status.today_stats.signed }}</span>
          </div>
          <div class="ym-wb-kpi">
            <span class="ym-wb-kpi-label">今日模拟登录</span>
            <span class="ym-wb-kpi-val ym-wb-kpi-val--primary tabular-nums">{{ status.today_stats.login_ok }}</span>
          </div>
          <div class="ym-wb-kpi">
            <span class="ym-wb-kpi-label">异常 / Cookie 失效</span>
            <span class="ym-wb-kpi-val ym-wb-kpi-val--danger tabular-nums">{{ status.today_stats.failed + status.today_stats.cookie_expired }}</span>
          </div>
          <div class="ym-wb-kpi">
            <span class="ym-wb-kpi-label">下次计划调度</span>
            <span class="ym-wb-kpi-val ym-wb-kpi-val--sm tabular-nums">{{ status.next_run || '未启用' }}</span>
          </div>
        </div>

        <template v-if="activeTab === 'history'">
          <section class="ym-form-group">
            <div class="ym-filter-bar">
              <div class="ym-filter-pills">
                <VBtn size="x-small" :variant="historyFilter === 'all' ? 'tonal' : 'text'" :color="historyFilter === 'all' ? 'primary' : 'default'" @click="historyFilter = 'all'">
                  全部 ({{ status.history.length }})
                </VBtn>
                <VBtn size="x-small" :variant="historyFilter === 'ok' ? 'tonal' : 'text'" :color="historyFilter === 'ok' ? 'success' : 'default'" @click="historyFilter = 'ok'">
                  成功
                </VBtn>
                <VBtn size="x-small" :variant="historyFilter === 'warn' ? 'tonal' : 'text'" :color="historyFilter === 'warn' ? 'error' : 'default'" @click="historyFilter = 'warn'">
                  异常 / 失效
                </VBtn>
                <VBtn size="x-small" :variant="historyFilter === 'skip' ? 'tonal' : 'text'" :color="historyFilter === 'skip' ? 'default' : 'default'" @click="historyFilter = 'skip'">
                  跳过 / 无签到页
                </VBtn>
              </div>
              <div class="ym-filter-pills">
                <VBtn size="x-small" color="default" variant="outlined" :loading="busyAction === 'signin_cache'" :disabled="busy" @click="emit('clear-cache')">
                  清本日缓存
                </VBtn>
                <VBtn size="x-small" color="primary" variant="tonal" :loading="busyAction === 'signin_run'" :disabled="busy" @click="emit('run', '', false)">
                  立即执行
                </VBtn>
              </div>
            </div>

            <div v-if="filteredHistory.length === 0" class="ym-empty-note">暂无符合条件的 14 天签到/保号记录，点击右上角「立即执行」开始首轮检测。</div>
            <div v-else class="ym-res-grid">
              <div v-for="(r, idx) in filteredHistory" :key="`${r.date}-${r.site_id}-${r.mode}-${idx}`" class="ym-res-card">
                <div class="ym-res-head">
                  <div class="ym-res-title-wrap">
                    <span class="ym-res-site">{{ r.site_name }}</span>
                    <span class="ym-res-adapter">{{ r.adapter }}</span>
                  </div>
                  <VChip size="x-small" :color="badgeFor(r).color" variant="tonal">{{ badgeFor(r).text }}</VChip>
                </div>
                <div class="ym-res-msg">{{ r.message }}</div>
                <div class="ym-res-foot">
                  <span class="ym-res-time tabular-nums">{{ r.date }} {{ r.time }} · {{ r.mode === 'login' ? '模拟登录' : '自动签到' }}</span>
                  <VBtn
                    v-if="!r.ok && r.site_id"
                    size="x-small"
                    color="primary"
                    variant="text"
                    :loading="busyAction === `signin:${r.site_id}`"
                    :disabled="busy"
                    @click="emit('run', r.site_id, true)"
                  >
                    单站重签
                  </VBtn>
                </div>
              </div>
            </div>
          </section>
        </template>

        <template v-else>
          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">执行开关与缓存策略</span>
              <span class="ym-group-tip">纯轻量 HTTP 执行，不引入 Playwright/OCR</span>
            </div>
            <div class="ym-toggle-list">
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">启用定时自动签到 / 模拟登录保号</div>
                  <div class="ym-toggle-desc">按下方调度模式定时运行</div>
                </div>
                <VSwitch v-model="form.enabled" color="primary" hide-details density="compact" />
              </div>
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">当日已成功跳过重复请求</div>
                  <div class="ym-toggle-desc">同日再次调度时仅重试未成功或命中重试关键词的站点</div>
                </div>
                <VSwitch v-model="form.daily_cache" color="primary" hide-details density="compact" />
              </div>
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">完成后推送汇总通知</div>
                  <div class="ym-toggle-desc">推送签到成功、保号成功与 Cookie 失效告警</div>
                </div>
                <VSwitch v-model="form.notify" color="primary" hide-details density="compact" />
              </div>
              <div class="ym-toggle-row">
                <div class="ym-toggle-copy">
                  <div class="ym-toggle-label">允许使用系统代理</div>
                  <div class="ym-toggle-desc">站点启用代理标记时复用设定中的 PROXY_HOST</div>
                </div>
                <VSwitch v-model="form.use_proxy" color="primary" hide-details density="compact" />
              </div>
            </div>
          </section>

          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">调度周期、并发与关键词重试</span>
              <span class="ym-group-tip">今日随机时间点：{{ status.random_times.join(' / ') || '待生成' }}</span>
            </div>
            <div class="ym-filter-pills">
              <VBtn size="x-small" :variant="form.schedule_mode === 'random' ? 'tonal' : 'outlined'" :color="form.schedule_mode === 'random' ? 'primary' : 'default'" @click="form.schedule_mode = 'random'">
                9–23 点随机 2 次
              </VBtn>
              <VBtn size="x-small" :variant="form.schedule_mode === 'cron' ? 'tonal' : 'outlined'" :color="form.schedule_mode === 'cron' ? 'primary' : 'default'" @click="form.schedule_mode = 'cron'">
                自定义 Cron
              </VBtn>
              <VBtn size="x-small" :variant="form.schedule_mode === 'interval' ? 'tonal' : 'outlined'" :color="form.schedule_mode === 'interval' ? 'primary' : 'default'" @click="form.schedule_mode = 'interval'">
                时段间隔（如 2.3/9-23）
              </VBtn>
            </div>
            <div class="ym-field-grid ym-field-grid--3">
              <VTextField
                v-if="form.schedule_mode === 'cron'"
                v-model="form.cron"
                label="5 位 Cron 表达式"
                placeholder="30 8,20 * * *"
                density="compact"
                variant="outlined"
                hide-details
              />
              <VTextField
                v-else-if="form.schedule_mode === 'interval'"
                v-model="form.interval_expr"
                label="间隔/时段表达式"
                placeholder="2.3/9-23"
                density="compact"
                variant="outlined"
                hide-details
              />
              <VTextField
                v-else
                :model-value="status.random_times.join(', ') || '每天 09:00-23:00 自动生成 2 次'"
                label="今日随机时间（持久化防重启重跑）"
                readonly
                density="compact"
                variant="outlined"
                hide-details
              />
              <VTextField v-model.number="form.concurrency" label="并发队列数（1-10）" type="number" min="1" max="10" density="compact" variant="outlined" hide-details />
              <VTextField v-model="form.retry_keyword" label="重试关键词（正则）" placeholder="错误|失败|超时" density="compact" variant="outlined" hide-details />
            </div>
          </section>

          <section class="ym-form-group">
            <div class="ym-group-head">
              <span class="ym-group-title">签到站点（选择全部自动涵盖未来新增站点）</span>
              <VBtn size="x-small" :color="isAllSelected(form.sign_sites) ? 'primary' : 'default'" variant="outlined" @click="toggleAll('sign_sites')">
                {{ isAllSelected(form.sign_sites) ? '已全选（点击清空）' : '动态全选' }}
              </VBtn>
            </div>
            <div class="ym-chip-wall">
              <button
                v-for="s in status.sites"
                :key="`sign-${s.id}`"
                type="button"
                class="ym-site-chip"
                :class="{ 'is-selected': isSiteChecked(form.sign_sites, s.id) }"
                @click="toggleSite('sign_sites', s.id)"
              >
                <span>{{ s.name }}</span>
                <span class="ym-site-proto">{{ s.adapter_label }}</span>
              </button>
            </div>

            <div class="ym-group-head" style="margin-top: 8px">
              <span class="ym-group-title">模拟登录保号站点（专给无签到页但需保持登录态的站点）</span>
              <VBtn size="x-small" :color="isAllSelected(form.login_sites) ? 'primary' : 'default'" variant="outlined" @click="toggleAll('login_sites')">
                {{ isAllSelected(form.login_sites) ? '已全选（点击清空）' : '动态全选' }}
              </VBtn>
            </div>
            <div class="ym-chip-wall">
              <button
                v-for="s in status.sites"
                :key="`login-${s.id}`"
                type="button"
                class="ym-site-chip"
                :class="{ 'is-selected': isSiteChecked(form.login_sites, s.id) }"
                @click="toggleSite('login_sites', s.id)"
              >
                <span>{{ s.name }}</span>
                <span class="ym-site-proto">{{ s.domain || '登录保号' }}</span>
              </button>
            </div>
          </section>
        </template>
      </div>

      <div class="ym-tool-modal-foot">
        <span class="ym-wb-foot-hint">检测到跳转登录页或 401 时精确报告 Cookie 失效，不再误判成功</span>
        <VSpacer />
        <VBtn size="small" color="default" variant="text" :disabled="busy" @click="emit('update:modelValue', false)">关闭</VBtn>
        <VBtn size="small" color="primary" variant="flat" :loading="busyAction === 'signin_save'" :disabled="busy" @click="emit('save', { ...form })">
          保存策略
        </VBtn>
      </div>
    </VCard>
  </VDialog>
</template>

<style scoped lang="scss">
@use './toolbox-modal';

.ym-wb-tabs {
  display: flex;
  gap: 6px;
  padding: 10px 24px;
  border-bottom: 1px solid var(--ym-border);
  background: var(--ym-bg-subtle);
}

.ym-wb-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}

.ym-wb-kpi {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 10px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-bg-subtle);
}

.ym-wb-kpi-label {
  color: var(--ym-ink-muted);
  font-size: 0.725rem;
}

.ym-wb-kpi-val {
  color: var(--ym-ink);
  font-size: 1.15rem;
  font-weight: 700;

  &--success { color: var(--ym-success); }
  &--primary { color: var(--ym-primary); }
  &--danger { color: var(--ym-danger); }
  &--sm { font-size: 0.85rem; padding-top: 4px; }
}

.ym-filter-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.ym-filter-pills {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.ym-empty-note {
  padding: 18px 12px;
  text-align: center;
  color: var(--ym-ink-muted);
  font-size: 0.8125rem;
}

.ym-res-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
  max-block-size: 360px;
  overflow-y: auto;
}

.ym-res-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 10px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 12px;
  background: var(--ym-surface);
}

.ym-res-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.ym-res-title-wrap {
  display: flex;
  align-items: baseline;
  gap: 6px;
  min-inline-size: 0;
}

.ym-res-site {
  color: var(--ym-ink);
  font-size: 0.84rem;
  font-weight: 650;
}

.ym-res-adapter {
  color: var(--ym-ink-muted);
  font-size: 0.7rem;
}

.ym-res-msg {
  color: var(--ym-ink-secondary);
  font-size: 0.76rem;
  line-height: 1.45;
}

.ym-res-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.ym-res-time {
  color: var(--ym-ink-muted);
  font-size: 0.7rem;
}

.ym-chip-wall {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.ym-site-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 10px;
  border: 1px solid var(--ym-border-strong);
  border-radius: 10px;
  background: var(--ym-surface);
  color: var(--ym-ink-secondary);
  font-size: 0.78rem;
  font-weight: 560;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ym-primary);
  }

  &.is-selected {
    border-color: var(--ym-primary);
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
  }
}

.ym-site-proto {
  color: var(--ym-ink-muted);
  font-size: 0.68rem;
}

.ym-wb-foot-hint {
  color: var(--ym-ink-muted);
  font-size: 0.75rem;
}

@media (max-width: 720px) {
  .ym-wb-kpi-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .ym-res-grid { grid-template-columns: 1fr; }
}
</style>

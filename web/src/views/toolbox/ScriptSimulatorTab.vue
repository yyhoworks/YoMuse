<script setup lang="ts">
import type { SimulateScriptResponse } from './toolboxTypes'

const props = defineProps<{
  simulating: boolean
  disabled: boolean
  parsedEvents: string[]
  parsedWebhook: boolean
  hasRun: boolean
  lastOutput: SimulateScriptResponse | null
  lastError: string
}>()

const emit = defineEmits<{
  run: [payload: { mode: 'run' | 'event' | 'webhook'; event_name: string; payload: unknown; dry_run: boolean }]
}>()

const selectedTarget = ref('run')
const dryRun = ref(true)
const payloadText = ref('{}')
const parseError = ref('')

const targetOptions = [
  { title: '手动 / 定时入口：exports.run(ctx)', value: 'run' },
  { title: '事件：download.added（推种入队）', value: 'event:download.added' },
  { title: '事件：transfer.done（整理入库）', value: 'event:transfer.done' },
  { title: '事件：subscribe.completed（订阅完结）', value: 'event:subscribe.completed' },
  { title: '事件：emby.webhook（Emby 回调）', value: 'event:emby.webhook' },
  { title: 'Webhook：POST /hook', value: 'webhook' },
]

const samplePayloads: Record<string, string> = {
  run: '{}',
  'event:download.added': JSON.stringify(
    {
      event: 'download.added',
      hash: 'a9f31c0b882e41d0',
      title: 'Frieren.S01.2160p.BDRip.HEVC-DemoSub',
      name: 'Frieren.S01.2160p.BDRip.HEVC-DemoSub',
      site: 'DemoPT-A',
      category: '电视剧',
      is_hr: false,
    },
    null,
    2,
  ),
  'event:transfer.done': JSON.stringify(
    {
      event: 'transfer.done',
      tmdb_id: 209867,
      title: '葬送的芙莉莲',
      year: '2023',
      type: '电视剧',
      season: 1,
      episode: 28,
      dest_path: '/media/tv/Frieren/S01E28.mkv',
    },
    null,
    2,
  ),
  'event:subscribe.completed': JSON.stringify(
    {
      event: 'subscribe.completed',
      sub_id: 'sub-demo-1',
      name: '繁花',
      type: '电视剧',
      tmdb_id: 204610,
      season: 1,
      total_episode: 30,
    },
    null,
    2,
  ),
  'event:emby.webhook': JSON.stringify(
    {
      event: 'emby.webhook',
      emby_event: 'playback.scrobble',
      item_name: '三体 S01E01',
      item_path: '/media/tv/ThreeBody/S01E01.mkv',
    },
    null,
    2,
  ),
  webhook: JSON.stringify(
    {
      source: 'ios_shortcut',
      title: '沙丘2',
      type: 'movie',
    },
    null,
    2,
  ),
}

function pickDefaultTarget() {
  if (props.parsedEvents.length > 0) {
    selectedTarget.value = `event:${props.parsedEvents[0]}`
  } else if (props.parsedWebhook) {
    selectedTarget.value = 'webhook'
  } else {
    selectedTarget.value = 'run'
  }
  payloadText.value = samplePayloads[selectedTarget.value] ?? '{}'
}

watch(
  () => [props.parsedEvents.join(','), props.parsedWebhook, props.hasRun],
  () => {
    const validRun = selectedTarget.value === 'run' && props.hasRun
    const validEv = selectedTarget.value.startsWith('event:') && props.parsedEvents.includes(selectedTarget.value.slice(6))
    const validWH = selectedTarget.value === 'webhook' && props.parsedWebhook
    if (!validRun && !validEv && !validWH) {
      pickDefaultTarget()
    }
  },
  { immediate: true },
)

watch(selectedTarget, next => {
  parseError.value = ''
  payloadText.value = samplePayloads[next] ?? '{}'
})

function triggerSimulate() {
  parseError.value = ''
  let parsedPayload: unknown = {}
  if (selectedTarget.value !== 'run' && payloadText.value.trim()) {
    try {
      parsedPayload = JSON.parse(payloadText.value)
    } catch {
      parseError.value = '模拟 Payload 不是合法 JSON，请检查括号与引号格式'
      return
    }
  }
  if (selectedTarget.value.startsWith('event:')) {
    emit('run', { mode: 'event', event_name: selectedTarget.value.slice(6), payload: parsedPayload, dry_run: dryRun.value })
  } else if (selectedTarget.value === 'webhook') {
    emit('run', { mode: 'webhook', event_name: '', payload: parsedPayload, dry_run: dryRun.value })
  } else {
    emit('run', { mode: 'run', event_name: '', payload: {}, dry_run: dryRun.value })
  }
}
</script>

<template>
  <div class="ym-tab-stack">
    <section class="ym-form-group">
      <div class="ym-group-head">
        <span class="ym-group-title">事件 / Webhook 模拟试跑器</span>
        <VBtn
          size="small"
          color="primary"
          variant="flat"
          prepend-icon="mdi-play-outline"
          :loading="simulating"
          :disabled="disabled"
          @click="triggerSimulate"
        >
          运行模拟试跑
        </VBtn>
      </div>

      <div class="ym-field-grid ym-field-grid--2">
        <VSelect
          v-model="selectedTarget"
          :items="targetOptions"
          label="选择模拟触发入口"
          density="compact"
          variant="outlined"
          hide-details
        />
        <div class="ym-dry-box">
          <div class="ym-toggle-copy">
            <div class="ym-toggle-label">安全演练模式（Dry-Run）</div>
            <div class="ym-toggle-desc">开启后拦截写入操作并输出意图日志，不改动真实 qB 与订阅</div>
          </div>
          <VSwitch v-model="dryRun" color="primary" density="compact" hide-details />
        </div>
      </div>

      <div v-if="selectedTarget !== 'run'" class="ym-field-stack">
        <VTextarea
          v-model="payloadText"
          label="模拟输入 Payload (JSON)"
          rows="5"
          density="compact"
          variant="outlined"
          class="ym-mono-input"
          hide-details
        />
        <VAlert v-if="parseError" type="warning" variant="tonal" density="compact">
          {{ parseError }}
        </VAlert>
      </div>

      <VAlert v-if="lastError" type="error" variant="tonal" density="compact">
        {{ lastError }}
      </VAlert>

      <div v-if="lastOutput?.result" class="ym-sim-console">
        <div class="ym-sim-head tabular-nums">
          <span>{{ lastOutput.result.summary }}</span>
          <span>耗时 {{ lastOutput.result.duration_ms }} ms</span>
        </div>
        <div v-if="lastOutput.webhook" class="ym-sim-wh ym-mono">
          HTTP {{ lastOutput.webhook.status }} · {{ JSON.stringify(lastOutput.webhook.body) }}
        </div>
        <div v-if="lastOutput.result.items?.length" class="ym-sim-items">
          <div v-for="(it, idx) in lastOutput.result.items" :key="idx" class="ym-sim-row">
            <span class="ym-sim-badge">{{ it.badge || it.status }}</span>
            <span class="ym-sim-label">{{ it.label }}</span>
            <span v-if="it.detail" class="ym-sim-detail">{{ it.detail }}</span>
          </div>
        </div>
      </div>

      <div v-else class="ym-sim-placeholder">
        点击右上角「运行模拟试跑」，在隔离沙箱内验证代码语法、权限声明与返回回执。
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

.ym-dry-box {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 12px;
  border: 1px solid var(--ym-border);
  border-radius: 10px;
  background: var(--ym-surface);
}

.ym-mono-input :deep(textarea),
.ym-mono {
  font-family: var(--ym-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-size: 0.78125rem;
}

.ym-sim-console {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 14px;
  border: 1px solid var(--ym-border-strong);
  border-radius: 12px;
  background: var(--ym-bg);
}

.ym-sim-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  color: var(--ym-primary);
  font-size: 0.8rem;
  font-weight: 600;
}

.ym-sim-wh {
  padding: 6px 9px;
  border: 1px solid var(--ym-border);
  border-radius: 8px;
  background: var(--ym-surface);
  color: var(--ym-success);
  font-size: 0.75rem;
  overflow-x: auto;
}

.ym-sim-items {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.ym-sim-row {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 8px;
  font-size: 0.76rem;
}

.ym-sim-badge {
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--ym-surface-2);
  color: var(--ym-ink-secondary);
  font-size: 0.7rem;
}

.ym-sim-label {
  color: var(--ym-ink);
  font-weight: 600;
}

.ym-sim-detail {
  color: var(--ym-ink-muted);
}

.ym-sim-placeholder {
  padding: 16px;
  border: 1px dashed var(--ym-border);
  border-radius: 12px;
  color: var(--ym-ink-muted);
  font-size: 0.78rem;
  text-align: center;
}
</style>

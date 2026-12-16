import api from '@/api'
import { readonly, ref } from 'vue'

export interface ShellTelemetry {
  online: boolean
  ramMB: number
  channelsReady: number
  activeDownloads: number
  failedTransfers: number
}

const telemetryState = ref<ShellTelemetry>({
  online: true,
  ramMB: 0,
  channelsReady: 0,
  activeDownloads: 0,
  failedTransfers: 0,
})

let refCount = 0
let timer: ReturnType<typeof setInterval> | null = null
let inflight: Promise<void> | null = null

async function fetchTelemetry() {
  if (inflight) return inflight
  inflight = (async () => {
    try {
      const [memRes, statRes, dlRes, strmRes] = await Promise.allSettled([
        api.get<{ used?: number }>('dashboard/memory'),
        api.get<{ failed_transfer_count?: number }>('dashboard/statistic'),
        api.get<Array<{ state?: string }>>('download/'),
        api.get<{ accounts?: Array<{ enabled?: boolean }> }>('strm/overview'),
      ])

      const next: ShellTelemetry = {
        ...telemetryState.value,
        online: memRes.status === 'fulfilled' || statRes.status === 'fulfilled',
      }

      if (memRes.status === 'fulfilled' && typeof memRes.value?.used === 'number') {
        const rawUsed = memRes.value.used
        const mb = rawUsed > 1024 * 1024 ? rawUsed / (1024 * 1024) : rawUsed
        next.ramMB = Math.max(1, Math.round(mb))
      }
      if (statRes.status === 'fulfilled' && typeof statRes.value?.failed_transfer_count === 'number') {
        next.failedTransfers = Math.max(0, statRes.value.failed_transfer_count)
      }
      if (dlRes.status === 'fulfilled' && Array.isArray(dlRes.value)) {
        next.activeDownloads = dlRes.value.length
      }
      if (strmRes.status === 'fulfilled' && Array.isArray(strmRes.value?.accounts)) {
        const enabled = strmRes.value.accounts.filter(acc => acc.enabled !== false)
        next.channelsReady = enabled.length
      }

      telemetryState.value = next
    } catch {
      telemetryState.value = { ...telemetryState.value, online: false }
    } finally {
      inflight = null
    }
  })()
  return inflight
}

export function useShellTelemetry(enabled = true) {
  onMounted(() => {
    if (!enabled) return
    refCount += 1
    if (refCount === 1) {
      void fetchTelemetry()
      timer = setInterval(() => void fetchTelemetry(), 30_000)
    }
  })

  onBeforeUnmount(() => {
    if (!enabled) return
    refCount = Math.max(0, refCount - 1)
    if (refCount === 0 && timer) {
      clearInterval(timer)
      timer = null
    }
  })

  return {
    telemetry: readonly(telemetryState),
    refreshTelemetry: fetchTelemetry,
  }
}

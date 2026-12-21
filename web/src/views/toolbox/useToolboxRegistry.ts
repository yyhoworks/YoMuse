import api from '@/api'
import { getActivePinia } from 'pinia'
import { useGlobalSettingsStore } from '@/stores/global'
import { isStrmEnabled } from '@/utils/strmFeature'
import { useToast } from 'vue-toastification'
import {
  DEFAULT_TOOLBOX_REGISTRY,
  type ToolboxPresetId,
  type ToolboxRegistryItem,
  type ToolboxRegistryResponse,
  type ToolResultRecord,
} from './toolboxTypes'

function unwrapData<T>(res: unknown): T | null {
  if (!res || typeof res !== 'object') return null
  if ('data' in res && (res as { data?: unknown }).data !== undefined) {
    return (res as { data: T }).data
  }
  return res as T
}

export function useToolboxRegistry(deps: { busy: Ref<boolean>; resultMap: Record<string, ToolResultRecord> }) {
  const toast = useToast()

  const savingToolId = ref<string | null>(null)
  const managerDialogOpen = ref(false)
  const activePreset = ref<string>('full')
  const registryTools = ref<ToolboxRegistryItem[]>(DEFAULT_TOOLBOX_REGISTRY.map(item => ({ ...item })))
  const strmEnabledFallback = ref(true)

  const strmEnabled = computed(() => {
    if (getActivePinia()) return isStrmEnabled()
    return strmEnabledFallback.value
  })

  function syncGlobalStrmFlag(enabled: boolean) {
    strmEnabledFallback.value = enabled
    if (getActivePinia()) {
      const store = useGlobalSettingsStore()
      store.setData({ ...store.getData, ENABLE_STRM: enabled })
    }
  }

  function applyRegistrySnapshot(snap: ToolboxRegistryResponse | null) {
    if (!snap || typeof snap !== 'object') return
    if (typeof snap.preset === 'string' && snap.preset.trim()) {
      activePreset.value = snap.preset.trim()
    }
    if (typeof snap.strm_enabled === 'boolean') {
      syncGlobalStrmFlag(snap.strm_enabled)
    }
    if (Array.isArray(snap.tools) && snap.tools.length > 0) {
      registryTools.value = snap.tools
    }
  }

  function isToolEnabled(id: string): boolean {
    return registryTools.value.find(item => item.id === id)?.enabled ?? true
  }

  function isToolVisible(id: string): boolean {
    return registryTools.value.find(item => item.id === id)?.visible ?? true
  }

  const visibleToolCount = computed(() => registryTools.value.filter(item => item.visible).length)
  const disabledToolCount = computed(() => registryTools.value.filter(item => !item.enabled).length)
  const scriptTools = computed(() => registryTools.value.filter(item => item.origin === 'script'))
  const visibleScriptTools = computed(() => scriptTools.value.filter(item => item.visible))

  function formatScriptState(tool: ToolboxRegistryItem): string {
    if (tool.load_error) return `语法错误：${tool.load_error}`
    if (!tool.enabled) return '已在管理工具箱停用 · 定时调度暂停'
    if (tool.last_err) return `上次失败：${tool.last_err}`
    const resKey = `script:${tool.id}`
    if (tool.last_result?.short_summary) {
      return `${(tool.last_result.time || '').slice(0, 5)} · ${tool.last_result.short_summary}`
    }
    if (Object.prototype.hasOwnProperty.call(deps.resultMap, resKey)) {
      const rec = deps.resultMap[resKey]
      return `${rec.time.slice(0, 5)} · ${rec.shortSummary}`
    }
    if (tool.last_run) return `上次执行：${tool.last_run.slice(5, 16)}`
    if (tool.next_run) return `下次计划：${tool.next_run.slice(5, 16)}`
    return tool.has_schedule ? '等待 Cron 调度' : '就绪 · 支持随时手动执行'
  }

  async function handleUpdateToolPref(payload: { id: string; enabled?: boolean; visible?: boolean }) {
    savingToolId.value = payload.id
    try {
      const res = await api.post<ToolboxRegistryResponse>('toolbox/preferences', payload, { feedback: 'silent' })
      applyRegistrySnapshot(unwrapData<ToolboxRegistryResponse>(res))
      const tool = registryTools.value.find(item => item.id === payload.id)
      const name = tool?.name ?? payload.id
      if (typeof payload.enabled === 'boolean') {
        toast.success(payload.enabled ? `已启用「${name}」` : `已停用「${name}」，关联定时任务已暂停`)
      } else if (typeof payload.visible === 'boolean') {
        toast.info(payload.visible ? `已在工具箱显示「${name}」` : `已隐藏「${name}」卡片`)
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '更新工具箱偏好失败')
    } finally {
      savingToolId.value = null
    }
  }

  async function handleApplyPreset(preset: ToolboxPresetId) {
    deps.busy.value = true
    try {
      const res = await api.post<ToolboxRegistryResponse>('toolbox/preset', { preset }, { feedback: 'silent' })
      applyRegistrySnapshot(unwrapData<ToolboxRegistryResponse>(res))
      const labelMap: Record<ToolboxPresetId, string> = {
        full: '全功能（PT + 网盘）',
        local: '纯本地 PT 玩家',
        lite: '极简追剧模式',
      }
      toast.success(`已切换至「${labelMap[preset]}」预设`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '应用预设失败')
    } finally {
      deps.busy.value = false
    }
  }

  return {
    savingToolId,
    managerDialogOpen,
    activePreset,
    registryTools,
    scriptTools,
    visibleScriptTools,
    visibleToolCount,
    disabledToolCount,
    strmEnabled,
    isToolEnabled,
    isToolVisible,
    applyRegistrySnapshot,
    formatScriptState,
    handleUpdateToolPref,
    handleApplyPreset,
  }
}

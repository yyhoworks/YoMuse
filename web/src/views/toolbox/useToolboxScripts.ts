import api from '@/api'
import { useToast } from 'vue-toastification'
import type {
  ScriptDetailResponse,
  ScriptRunResultPayload,
  ScriptTemplateItem,
  SimulateScriptResponse,
  ToolboxRegistryItem,
  ToolboxRegistryResponse,
  ToolResultRecord,
} from './toolboxTypes'

export function scriptResultKey(id: string): string {
  return `script:${id}`
}

function unwrapData<T>(res: unknown): T | null {
  if (!res || typeof res !== 'object') return null
  if ('data' in res && (res as { data?: unknown }).data !== undefined) {
    return (res as { data: T }).data
  }
  return res as T
}

function toResultRecord(toolId: string, title: string, res: ScriptRunResultPayload, rerunLabel?: string): ToolResultRecord {
  return {
    toolId,
    title,
    summary: res.summary || '执行完成',
    shortSummary: res.short_summary || res.summary || '执行完成',
    time: res.time || new Date().toLocaleTimeString('zh-CN', { hour12: false }),
    level: res.level || 'success',
    rerunLabel,
    hintText: res.duration_ms !== undefined ? `沙箱耗时 ${res.duration_ms}ms` : undefined,
    items: (res.items ?? []).map((it, idx) => ({
      key: it.key || `item-${idx}`,
      label: it.label,
      status: it.status,
      badge: it.badge,
      detail: it.detail,
    })),
  }
}

export function useToolboxScripts(deps: {
  resultMap: Record<string, ToolResultRecord>
  activeResultToolId: Ref<string | null>
  runningToolId: Ref<string | null>
  applyRegistrySnapshot: (snap: ToolboxRegistryResponse | null) => void
  reloadAll: () => Promise<void>
}) {
  const toast = useToast()

  const templates = ref<ScriptTemplateItem[]>([])
  const scriptEditorOpen = ref(false)
  const scriptEditorMode = ref<'create' | 'edit'>('create')
  const scriptEditorInitialTab = ref<'code' | 'triggers' | 'sim'>('code')
  const scriptEditorId = ref('')
  const scriptEditorCode = ref('')
  const scriptEditorLoadError = ref('')
  const scriptWebhookToken = ref('')
  const scriptSaving = ref(false)
  const scriptTesting = ref(false)
  const scriptSimulating = ref(false)
  const scriptRotatingWebhook = ref(false)
  const scriptDeleting = ref(false)
  const scriptSimOutput = ref<SimulateScriptResponse | null>(null)
  const scriptSimError = ref('')

  const schemaDialogOpen = ref(false)
  const schemaTool = ref<ToolboxRegistryItem | null>(null)
  const schemaConfig = ref<Record<string, unknown>>({})
  const schemaSecretKeys = ref<string[]>([])
  const schemaSaving = ref(false)

  async function ensureTemplatesLoaded() {
    if (templates.value.length > 0) return
    try {
      const res = await api.get<{ templates?: ScriptTemplateItem[] }>('toolbox/templates', { feedback: 'silent' })
      const data = unwrapData<{ templates?: ScriptTemplateItem[] }>(res)
      if (Array.isArray(data?.templates)) {
        templates.value = data.templates
      }
    } catch {
      // Non-fatal: users can still author or upload custom scripts.
    }
  }

  async function openCreateScriptDialog() {
    await ensureTemplatesLoaded()
    scriptEditorMode.value = 'create'
    scriptEditorInitialTab.value = 'code'
    scriptEditorId.value = ''
    scriptEditorCode.value = ''
    scriptEditorLoadError.value = ''
    scriptWebhookToken.value = ''
    scriptSimOutput.value = null
    scriptSimError.value = ''
    scriptEditorOpen.value = true
  }

  async function openEditScriptDialog(id: string, tab: 'code' | 'triggers' | 'sim' = 'code') {
    try {
      const res = await api.get<ScriptDetailResponse>(`toolbox/scripts/${encodeURIComponent(id)}`, { feedback: 'silent' })
      const detail = unwrapData<ScriptDetailResponse>(res)
      if (!detail) {
        toast.error('未能读取脚本详情')
        return
      }
      scriptEditorMode.value = 'edit'
      scriptEditorInitialTab.value = tab
      scriptEditorId.value = detail.id
      scriptEditorCode.value = detail.code
      scriptEditorLoadError.value = detail.load_error ?? ''
      scriptWebhookToken.value = detail.webhook_token ?? ''
      scriptSimOutput.value = null
      scriptSimError.value = ''
      scriptEditorOpen.value = true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '读取脚本失败')
    }
  }

  async function openScriptConfigDialog(tool: ToolboxRegistryItem) {
    try {
      const res = await api.get<ScriptDetailResponse>(`toolbox/scripts/${encodeURIComponent(tool.id)}`, {
        feedback: 'silent',
      })
      const detail = unwrapData<ScriptDetailResponse>(res)
      schemaTool.value = detail?.descriptor ?? tool
      schemaConfig.value = detail?.config ?? {}
      schemaSecretKeys.value = detail?.configured_secret_keys ?? []
      schemaDialogOpen.value = true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '读取脚本配置失败')
    }
  }

  async function handleSaveScript(payload: { id: string; code: string }) {
    scriptSaving.value = true
    try {
      const res = await api.post<{ descriptor?: ToolboxRegistryItem; registry?: ToolboxRegistryResponse }>(
        'toolbox/scripts',
        { ...payload, overwrite: scriptEditorMode.value === 'edit' },
        { feedback: 'silent' },
      )
      const data = unwrapData<{ descriptor?: ToolboxRegistryItem; registry?: ToolboxRegistryResponse }>(res)
      if (data?.registry) {
        deps.applyRegistrySnapshot(data.registry)
      } else {
        await deps.reloadAll()
      }
      scriptEditorOpen.value = false
      toast.success(`脚本工具「${data?.descriptor?.name ?? (payload.id || '新脚本')}」已保存并热加载`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '保存脚本失败')
    } finally {
      scriptSaving.value = false
    }
  }

  async function handleDeleteScript(id: string) {
    scriptDeleting.value = true
    try {
      const res = await api.delete<ToolboxRegistryResponse>(`toolbox/scripts/${encodeURIComponent(id)}`, {
        feedback: 'silent',
      })
      deps.applyRegistrySnapshot(unwrapData<ToolboxRegistryResponse>(res))
      delete deps.resultMap[scriptResultKey(id)]
      scriptEditorOpen.value = false
      toast.success('脚本工具已删除')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '删除脚本失败')
    } finally {
      scriptDeleting.value = false
    }
  }

  async function handleTestScript(payload: { id: string; code: string }) {
    scriptTesting.value = true
    try {
      const res = await api.post<{ descriptor?: ToolboxRegistryItem; result?: ScriptRunResultPayload }>(
        'toolbox/scripts/test',
        payload,
        { feedback: 'silent' },
      )
      const data = unwrapData<{ descriptor?: ToolboxRegistryItem; result?: ScriptRunResultPayload }>(res)
      if (data?.result) {
        const key = '__script_dry_run__'
        const title = `${data.descriptor?.name ?? (payload.id || '脚本')} · 试跑回执`
        deps.resultMap[key] = toResultRecord(key, title, data.result)
        deps.activeResultToolId.value = key
        toast.info(data.result.summary)
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '脚本试跑失败')
    } finally {
      scriptTesting.value = false
    }
  }

  async function handleSimulateScript(payload: {
    id: string
    code: string
    mode: 'run' | 'event' | 'webhook'
    event_name: string
    payload: unknown
    dry_run: boolean
  }) {
    scriptSimulating.value = true
    scriptSimError.value = ''
    try {
      const res = await api.post<SimulateScriptResponse>('toolbox/scripts/simulate', payload, { feedback: 'silent' })
      const data = unwrapData<SimulateScriptResponse>(res)
      scriptSimOutput.value = data
      if (data?.result?.summary) {
        toast.info(data.result.summary)
      }
    } catch (err) {
      scriptSimError.value = err instanceof Error ? err.message : '脚本模拟试跑失败'
      toast.error(scriptSimError.value)
    } finally {
      scriptSimulating.value = false
    }
  }

  async function handleRotateWebhookToken(id: string) {
    scriptRotatingWebhook.value = true
    try {
      const res = await api.post<{ webhook_token?: string }>(
        `toolbox/scripts/${encodeURIComponent(id)}/webhook/rotate`,
        {},
        { feedback: 'silent' },
      )
      const data = unwrapData<{ webhook_token?: string }>(res)
      if (data?.webhook_token) {
        scriptWebhookToken.value = data.webhook_token
        toast.success('脚本 Webhook 密钥已重置')
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '重置 Webhook 密钥失败')
    } finally {
      scriptRotatingWebhook.value = false
    }
  }

  async function copyScriptWebhookUrl(url: string) {
    try {
      await navigator.clipboard.writeText(url)
      toast.success('脚本 Webhook 地址已复制')
    } catch {
      toast.info('请手动复制 Webhook 地址')
    }
  }

  async function handleSaveScriptConfig(payload: { id: string; config: Record<string, unknown> }) {
    schemaSaving.value = true
    try {
      const res = await api.post<ScriptDetailResponse>(
        `toolbox/scripts/${encodeURIComponent(payload.id)}/config`,
        { config: payload.config },
        { feedback: 'silent' },
      )
      const detail = unwrapData<ScriptDetailResponse>(res)
      if (detail) {
        schemaConfig.value = detail.config
        schemaSecretKeys.value = detail.configured_secret_keys
      }
      schemaDialogOpen.value = false
      toast.success('脚本配置已保存')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '保存配置失败')
    } finally {
      schemaSaving.value = false
    }
  }

  async function handleRunScript(tool: ToolboxRegistryItem) {
    const resKey = scriptResultKey(tool.id)
    deps.runningToolId.value = resKey
    try {
      const res = await api.post<ScriptRunResultPayload>(
        `toolbox/scripts/${encodeURIComponent(tool.id)}/run`,
        {},
        { feedback: 'silent' },
      )
      const runRes = unwrapData<ScriptRunResultPayload>(res)
      if (runRes) {
        deps.resultMap[resKey] = toResultRecord(resKey, `${tool.name} · 执行回执`, runRes, '再次执行')
        deps.activeResultToolId.value = resKey
        if (runRes.level === 'error') toast.error(runRes.summary)
        else if (runRes.level === 'warning') toast.warning(runRes.summary)
        else toast.success(runRes.summary)
      }
      await deps.reloadAll()
    } catch (err) {
      const msg = err instanceof Error ? err.message : '脚本执行失败'
      deps.resultMap[resKey] = {
        toolId: resKey,
        title: `${tool.name} · 执行失败`,
        summary: msg,
        shortSummary: '执行失败',
        time: new Date().toLocaleTimeString('zh-CN', { hour12: false }),
        level: 'error',
        rerunLabel: '重试',
        items: [],
      }
      deps.activeResultToolId.value = resKey
      toast.error(msg)
    } finally {
      deps.runningToolId.value = null
    }
  }

  return {
    templates,
    scriptEditorOpen,
    scriptEditorMode,
    scriptEditorInitialTab,
    scriptEditorId,
    scriptEditorCode,
    scriptEditorLoadError,
    scriptWebhookToken,
    scriptSaving,
    scriptTesting,
    scriptSimulating,
    scriptRotatingWebhook,
    scriptDeleting,
    scriptSimOutput,
    scriptSimError,
    schemaDialogOpen,
    schemaTool,
    schemaConfig,
    schemaSecretKeys,
    schemaSaving,
    openCreateScriptDialog,
    openEditScriptDialog,
    openScriptConfigDialog,
    handleSaveScript,
    handleDeleteScript,
    handleTestScript,
    handleSimulateScript,
    handleRotateWebhookToken,
    copyScriptWebhookUrl,
    handleSaveScriptConfig,
    handleRunScript,
  }
}

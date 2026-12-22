import api from '@/api'
import { useToast } from 'vue-toastification'
import type {
  ScriptInstallPreview,
  ScriptSourceFeed,
  ScriptSourceItem,
  ScriptUpdateCheckItem,
  ScriptViewPayload,
  ToolboxRegistryItem,
} from './toolboxTypes'

function unwrap<T>(res: unknown): T | null {
  if (!res || typeof res !== 'object') return null
  if ('data' in res && (res as { data?: unknown }).data !== undefined) {
    return (res as { data: T }).data
  }
  return res as T
}

export function useToolboxTampermonkey(deps: { reloadAll: () => Promise<void> }) {
  const toast = useToast()

  const installDialogOpen = ref(false)
  const installInitialTab = ref<'url' | 'sources' | 'updates'>('url')
  const installBusy = ref(false)
  const installPreview = ref<ScriptInstallPreview | null>(null)
  const sourceUrls = ref<string[]>([])
  const sourceFeeds = ref<ScriptSourceFeed[]>([])
  const sourceItems = ref<ScriptSourceItem[]>([])
  const updateItems = ref<ScriptUpdateCheckItem[]>([])

  const viewDialogOpen = ref(false)
  const viewTool = ref<ToolboxRegistryItem | null>(null)
  const viewPayload = ref<ScriptViewPayload | null>(null)
  const viewLoading = ref(false)
  const viewActionBusy = ref('')

  async function openInstallDialog(tab: 'url' | 'sources' | 'updates' = 'url', prefillUrl = '') {
    installInitialTab.value = tab
    installPreview.value = null
    installDialogOpen.value = true
    if (tab === 'sources') {
      await loadScriptSources(true)
    } else if (tab === 'updates') {
      await checkAllUpdates()
    } else if (prefillUrl) {
      await fetchScriptPreview(prefillUrl)
    }
  }

  async function fetchScriptPreview(url: string) {
    const clean = url.trim()
    if (!clean) return
    installBusy.value = true
    try {
      const res = await api.post<ScriptInstallPreview>('toolbox/scripts/fetch-preview', { url: clean }, { feedback: 'silent' })
      const data = unwrap<ScriptInstallPreview>(res)
      if (data) {
        installPreview.value = data
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '拉取脚本预检失败')
    } finally {
      installBusy.value = false
    }
  }

  async function confirmInstallScript(preview: ScriptInstallPreview) {
    installBusy.value = true
    try {
      await api.post(
        'toolbox/scripts',
        {
          id: preview.descriptor.id,
          code: preview.code,
          overwrite: preview.already_installed,
        },
        { feedback: 'silent' },
      )
      toast.success(
        preview.already_installed
          ? `已更新脚本「${preview.descriptor.name}」并热加载`
          : `已安装脚本「${preview.descriptor.name}」并热加载`,
      )
      installPreview.value = null
      installDialogOpen.value = false
      await deps.reloadAll()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '安装脚本失败')
    } finally {
      installBusy.value = false
    }
  }

  async function loadScriptSources(browse = true) {
    installBusy.value = true
    try {
      const res = await api.get<{
        urls?: string[]
        feeds?: ScriptSourceFeed[]
        items?: ScriptSourceItem[]
      }>(`toolbox/scripts/sources?browse=${browse ? '1' : '0'}`, { feedback: 'silent' })
      const data = unwrap<{ urls?: string[]; feeds?: ScriptSourceFeed[]; items?: ScriptSourceItem[] }>(res)
      if (data) {
        sourceUrls.value = Array.isArray(data.urls) ? data.urls : []
        sourceFeeds.value = Array.isArray(data.feeds) ? data.feeds : []
        sourceItems.value = Array.isArray(data.items) ? data.items : []
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '读取脚本源失败')
    } finally {
      installBusy.value = false
    }
  }

  async function saveScriptSources(urls: string[]) {
    installBusy.value = true
    try {
      const res = await api.post<{
        urls?: string[]
        feeds?: ScriptSourceFeed[]
        items?: ScriptSourceItem[]
      }>('toolbox/scripts/sources', { urls }, { feedback: 'silent' })
      const data = unwrap<{ urls?: string[]; feeds?: ScriptSourceFeed[]; items?: ScriptSourceItem[] }>(res)
      if (data) {
        sourceUrls.value = Array.isArray(data.urls) ? data.urls : []
        sourceFeeds.value = Array.isArray(data.feeds) ? data.feeds : []
        sourceItems.value = Array.isArray(data.items) ? data.items : []
      }
      toast.success('脚本源列表已保存并刷新')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '保存脚本源失败')
    } finally {
      installBusy.value = false
    }
  }

  async function checkAllUpdates() {
    installBusy.value = true
    try {
      const res = await api.post<{ items?: ScriptUpdateCheckItem[] }>('toolbox/scripts/check-updates', {}, { feedback: 'silent' })
      const data = unwrap<{ items?: ScriptUpdateCheckItem[] }>(res)
      updateItems.value = Array.isArray(data?.items) ? data.items : []
      const updatable = updateItems.value.filter(i => i.has_update).length
      if (updatable > 0) toast.info(`检测到 ${updatable} 个脚本有新版本，请审查后确认更新`)
      else toast.success('所有配置了更新地址的脚本均为最新版')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '检查更新失败')
    } finally {
      installBusy.value = false
    }
  }

  let viewReqSeq = 0

  async function openScriptView(tool: ToolboxRegistryItem) {
    viewReqSeq++
    viewTool.value = tool
    viewPayload.value = null
    viewActionBusy.value = ''
    viewDialogOpen.value = true
    await refreshScriptView()
  }

  async function refreshScriptView() {
    const targetId = viewTool.value?.id
    if (!targetId) return
    const seq = ++viewReqSeq
    viewLoading.value = true
    try {
      const res = await api.get<ScriptViewPayload>(
        `toolbox/scripts/${encodeURIComponent(targetId)}/view`,
        { feedback: 'silent' },
      )
      if (seq !== viewReqSeq || !viewDialogOpen.value || viewTool.value?.id !== targetId) return
      const data = unwrap<ScriptViewPayload>(res)
      if (data) {
        viewPayload.value = data
      }
    } catch (err) {
      if (seq === viewReqSeq && viewDialogOpen.value && viewTool.value?.id === targetId) {
        toast.error(err instanceof Error ? err.message : '加载脚本面板失败')
      }
    } finally {
      if (seq === viewReqSeq) {
        viewLoading.value = false
      }
    }
  }

  async function runScriptViewAction(actionId: string, payload?: unknown) {
    const targetId = viewTool.value?.id
    if (!targetId) return
    const seq = ++viewReqSeq
    viewActionBusy.value = actionId
    try {
      const res = await api.post<{ message?: string; view?: ScriptViewPayload; data?: { view?: ScriptViewPayload } }>(
        `toolbox/scripts/${encodeURIComponent(targetId)}/action`,
        { action_id: actionId, payload },
        { feedback: 'silent' },
      )
      const isStillActive = seq === viewReqSeq && viewDialogOpen.value && viewTool.value?.id === targetId
      if (isStillActive) {
        const data = unwrap<{ view?: ScriptViewPayload }>(res)
        if (data?.view) {
          viewPayload.value = data.view
        } else {
          await refreshScriptView()
        }
      }
      const msg =
        (res && typeof res === 'object' && 'message' in res && typeof res.message === 'string' && res.message) ||
        '操作已完成'
      toast.success(msg)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '执行面板动作失败')
    } finally {
      if (seq === viewReqSeq || viewTool.value?.id !== targetId) {
        viewActionBusy.value = ''
      }
    }
  }

  return {
    installDialogOpen,
    installInitialTab,
    installBusy,
    installPreview,
    sourceUrls,
    sourceFeeds,
    sourceItems,
    updateItems,
    viewDialogOpen,
    viewTool,
    viewPayload,
    viewLoading,
    viewActionBusy,
    openInstallDialog,
    fetchScriptPreview,
    confirmInstallScript,
    loadScriptSources,
    saveScriptSources,
    checkAllUpdates,
    openScriptView,
    refreshScriptView,
    runScriptViewAction,
  }
}

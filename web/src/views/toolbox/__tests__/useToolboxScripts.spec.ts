import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useToolboxScripts } from '../useToolboxScripts'
import type { ToolboxRegistryItem, ToolResultRecord } from '../toolboxTypes'

const mocks = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  delete: vi.fn(),
  toast: {
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
    warning: vi.fn(),
  },
}))

vi.mock('@/api', () => ({
  default: {
    get: mocks.get,
    post: mocks.post,
    delete: mocks.delete,
  },
}))

vi.mock('vue-toastification', () => ({
  useToast: () => mocks.toast,
}))

describe('useToolboxScripts', () => {
  beforeEach(() => {
    mocks.get.mockReset()
    mocks.post.mockReset()
    mocks.delete.mockReset()
    mocks.toast.success.mockReset()
    mocks.toast.error.mockReset()
    mocks.toast.info.mockReset()
    mocks.toast.warning.mockReset()
  })

  it('loads starter templates, dry-runs unsaved code, saves and executes script tools', async () => {
    const resultMap = reactive<Record<string, ToolResultRecord>>({})
    const activeResultToolId = ref<string | null>(null)
    const runningToolId = ref<string | null>(null)
    const applyRegistrySnapshot = vi.fn()
    const reloadAll = vi.fn(async () => {})

    const scripts = useToolboxScripts({
      resultMap,
      activeResultToolId,
      runningToolId,
      applyRegistrySnapshot,
      reloadAll,
    })

    mocks.get.mockResolvedValueOnce({
      templates: [
        { id: 'openlist_refresh', name: 'OpenList 刷新', category: '网盘', description: 'demo', code: 'exports.run=()=>({})' },
      ],
    })
    await scripts.openCreateScriptDialog()
    expect(scripts.scriptEditorOpen.value).toBe(true)
    expect(scripts.scriptEditorId.value).toBe('')
    expect(scripts.templates.value).toHaveLength(1)

    mocks.post.mockResolvedValueOnce({
      descriptor: { id: 'openlist_refresh', name: 'OpenList 刷新' },
      result: {
        summary: '试跑成功',
        short_summary: 'OK',
        level: 'success',
        time: '12:00:00',
        duration_ms: 42,
        items: [{ key: 'i1', label: '/movies', status: 'ok', badge: '200', detail: 'refreshed' }],
      },
    })
    await scripts.handleTestScript({ id: 'openlist_refresh', code: 'exports.run=()=>({})' })
    expect(activeResultToolId.value).toBe('__script_dry_run__')
    expect(resultMap.__script_dry_run__?.items).toHaveLength(1)

    mocks.post.mockResolvedValueOnce({
      descriptor: { id: 'openlist_refresh', name: 'OpenList 刷新' },
      registry: { preset: 'full', strm_enabled: true, tools: [] },
    })
    await scripts.handleSaveScript({ id: 'openlist_refresh', code: 'exports.run=()=>({})' })
    expect(scripts.scriptEditorOpen.value).toBe(false)
    expect(applyRegistrySnapshot).toHaveBeenCalled()

    const mockTool: ToolboxRegistryItem = {
      id: 'openlist_refresh',
      origin: 'script',
      name: 'OpenList 刷新',
      meta: '脚本',
      description: 'demo',
      icon: 'mdi-folder-refresh-outline',
      tone: 'sky',
      schedule_text: '按需执行',
      has_schedule: false,
      config_mode: 'schema',
      enabled: true,
      visible: true,
    }
    mocks.post.mockResolvedValueOnce({
      summary: '已刷新 2 个目录',
      short_summary: '成功 2',
      level: 'success',
      time: '12:01:00',
      duration_ms: 88,
      items: [],
    })
    await scripts.handleRunScript(mockTool)
    expect(activeResultToolId.value).toBe('script:openlist_refresh')
    expect(resultMap['script:openlist_refresh']?.summary).toBe('已刷新 2 个目录')
    expect(reloadAll).toHaveBeenCalled()

    mocks.delete.mockResolvedValueOnce({ preset: 'full', strm_enabled: true, tools: [] })
    await scripts.handleDeleteScript('openlist_refresh')
    expect(mocks.delete).toHaveBeenCalledWith('toolbox/scripts/openlist_refresh', { feedback: 'silent' })
    expect(resultMap['script:openlist_refresh']).toBeUndefined()
  })

  it('simulates event/webhook scripts in dry-run mode and rotates webhook tokens', async () => {
    const resultMap = reactive<Record<string, ToolResultRecord>>({})
    const activeResultToolId = ref<string | null>(null)
    const runningToolId = ref<string | null>(null)
    const scripts = useToolboxScripts({
      resultMap,
      activeResultToolId,
      runningToolId,
      applyRegistrySnapshot: vi.fn(),
      reloadAll: vi.fn(async () => {}),
    })

    mocks.post.mockResolvedValueOnce({
      descriptor: { id: 'wh_demo', name: 'Webhook 演示', webhook: true },
      result: { summary: '已创建订阅：沙丘2', short_summary: '沙丘2', level: 'success', time: '12:05:00', duration_ms: 14, items: [] },
      webhook: { status: 200, body: { ok: true } },
    })
    await scripts.handleSimulateScript({
      id: 'wh_demo',
      code: 'exports.onWebhook=()=>({})',
      mode: 'webhook',
      event_name: '',
      payload: { title: '沙丘2' },
      dry_run: true,
    })
    expect(scripts.scriptSimOutput.value?.webhook?.status).toBe(200)
    expect(scripts.scriptSimOutput.value?.result?.summary).toContain('沙丘2')

    mocks.post.mockResolvedValueOnce({ webhook_token: 'ym_sk_rotated123' })
    await scripts.handleRotateWebhookToken('wh_demo')
    expect(scripts.scriptWebhookToken.value).toBe('ym_sk_rotated123')
  })
})

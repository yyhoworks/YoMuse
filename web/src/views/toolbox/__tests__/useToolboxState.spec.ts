import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useToolboxState } from '../useToolboxState'

const mocks = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  toast: {
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
  },
}))

vi.mock('@/api', () => ({
  default: {
    get: mocks.get,
    post: mocks.post,
  },
}))

vi.mock('vue-toastification', () => ({
  useToast: () => mocks.toast,
}))

describe('useToolboxState', () => {
  beforeEach(() => {
    mocks.get.mockReset()
    mocks.post.mockReset()
    mocks.toast.success.mockReset()
    mocks.toast.error.mockReset()
    mocks.toast.info.mockReset()
  })

  it('loads scheduler jobs, settings, and formats job states', async () => {
    mocks.get.mockImplementation(async (url: string) => {
      if (url === 'system/scheduler') {
        return [{ id: 'site_signin', name: '自动签到', status: '等待', last_run: '2026-12-20 08:30:00' }]
      }
      if (url === 'system/env') {
        return { LINKED_DELETE_DELAY_SECONDS: 900, WEBHOOK_SECRET_CONFIGURED: true, TORRENT_TAG: 'YOMUSE' }
      }
      if (url === 'system/setting/ToolQBAutoClean') {
        return { value: { min_seeding_hours: 120, exclude_tags: ['KEEP'] } }
      }
      if (url === 'system/setting/ToolSubscribeGuard') {
        return { value: { sleep_days: 45 } }
      }
      if (url === 'system/setting/ToolSignInExcludedSites') {
        return { value: ['DemoPT-NoSign'] }
      }
      return {}
    })

    const tb = useToolboxState()
    await tb.loadAll()

    expect(tb.linkedDeleteConfig.value.delay_seconds).toBe(900)
    expect(tb.linkedDeleteConfig.value.secret_configured).toBe(true)
    expect(tb.cleanPolicy.value.min_seeding_hours).toBe(120)
    expect(tb.cleanPolicy.value.exclude_tags).toEqual(['KEEP'])
    expect(tb.formatJobState('site_signin')).toContain('上次执行')
    expect(tb.formatJobState('unknown_job')).toBe('等待调度')
  })

  it('records site sign-in result details and updates ignore list persistently', async () => {
    const tb = useToolboxState()
    mocks.post.mockResolvedValueOnce([
      { site: 'DemoPT-A', status: 'ok', ok: true, message: '签到成功' },
      { site: 'DemoPT-B', status: 'no_page', ok: false, skipped: true, message: 'HTTP 404' },
    ])
    mocks.get.mockResolvedValue([])

    await tb.runSiteSignInNow()

    expect(tb.activeResultToolId.value).toBe('site_signin')
    expect(tb.activeResultRecord.value?.items).toHaveLength(2)
    expect(tb.activeResultRecord.value?.items[1]?.ignorable).toBe(true)

    mocks.post.mockResolvedValueOnce({ ok: true })
    await tb.toggleSignInIgnore('DemoPT-B')
    expect(mocks.post).toHaveBeenCalledWith('system/setting/ToolSignInExcludedSites', ['DemoPT-B'])
    expect(tb.activeResultRecord.value?.items[1]?.ignored).toBe(true)
  })

  it('saves auto-clean policy and handles dry-run preview report', async () => {
    const tb = useToolboxState()
    const policy = { ...tb.cleanPolicy.value, min_seeding_hours: 168 }

    mocks.post.mockResolvedValueOnce({ ok: true })
    await tb.handleSaveCleanPolicy(policy)
    expect(mocks.post).toHaveBeenCalledWith('system/setting/ToolQBAutoClean', policy)
    expect(mocks.toast.success).toHaveBeenCalled()

    mocks.post.mockResolvedValueOnce({
      dry_run: true,
      scanned: 12,
      candidates: ['h1', 'h2'],
      deleted: 0,
      skipped_hr: 1,
    })
    mocks.get.mockResolvedValueOnce({
      version: '1.4.3',
      policy,
      warnings: [],
      last_run: { time: '2026-12-21 12:00:00', dry_run: true, scanned: 12, deleted: 0, hr_protected: 1, hr_released: 0, site_blocked: 0, site_tags_added: 0, hr_tags_added: 0, unused_tags_removed: 0, summary: '演练扫描 12' },
      watchlist: { total: 1, items: [] },
      clean_history: [],
      stats: { protected_total: 1, seeding_count: 1, site_blocked_count: 0, ready_count: 0, error_count: 0, recent_cleaned_count: 0, verify_site_count: 0, last_unused_tags_removed: 0 },
      sites: [],
      qb_connected: true,
    })
    await tb.handleRunClean(policy, true)
    expect(mocks.post).toHaveBeenLastCalledWith('download/butler/dry-run', expect.objectContaining({ dry_run: true }))
    expect(tb.cleanReport.value?.candidates).toHaveLength(2)
    expect(mocks.toast.info).toHaveBeenCalledWith(expect.stringContaining('命中候选 2 个'))

    mocks.post.mockResolvedValueOnce({ dry_run: true, scanned: 5, candidates: [], deleted: 0, skipped_hr: 1 })
    mocks.get.mockResolvedValueOnce({})
    await tb.handleButlerRefreshSiteCache()
    expect(mocks.post).toHaveBeenLastCalledWith('download/butler/refresh-site-cache', {})
    expect(mocks.toast.success).toHaveBeenCalledWith(expect.stringContaining('站方 H&R 缓存'))
  })
})

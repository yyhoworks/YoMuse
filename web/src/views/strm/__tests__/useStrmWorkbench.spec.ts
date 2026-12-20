import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useStrmWorkbench } from '../useStrmWorkbench'

const mocks = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  delete: vi.fn(),
}))

vi.mock('@/api', () => ({
  default: {
    get: mocks.get,
    post: mocks.post,
    delete: mocks.delete,
  },
}))

describe('useStrmWorkbench', () => {
  beforeEach(() => {
    mocks.get.mockReset()
    mocks.post.mockReset()
    mocks.delete.mockReset()
  })

  it('hydrates overview and computes filtered rules, pending deletes, and failed job counts', async () => {
    mocks.get.mockResolvedValueOnce({
      rules: [
        {
          id: 'r1',
          name: '电影库',
          account_id: 'a1',
          remote_dir: '100',
          remote_path: '/Movies',
          output_dir: '/strm/movies',
          sync_subtitles: true,
          linked_delete: false,
          enabled: true,
        },
        {
          id: 'r2',
          name: '剧集库',
          account_id: 'a2',
          remote_dir: '200',
          remote_path: '/TV',
          output_dir: '/strm/tv',
          sync_subtitles: false,
          linked_delete: true,
          enabled: true,
        },
      ],
      accounts: [
        { id: 'a1', name: '115 主盘', provider: '115', root: '0', allow_proxy: false, disabled: false },
        { id: 'a2', name: '夸克副盘', provider: 'quark', root: '0', allow_proxy: false, disabled: false },
      ],
      jobs: [
        { id: 'j1', rule_id: 'r1', status: 'failed' },
        { id: 'j2', rule_id: 'r2', status: 'completed' },
      ],
      linked_delete: [
        { id: 'ld1', status: 'pending' },
        { id: 'ld2', status: 'done' },
      ],
      total_strm: 420,
      cache: { hits: 90, misses: 10 },
    })

    const wb = useStrmWorkbench()
    await wb.fetchOverview()

    expect(wb.totalStrmCount.value).toBe(420)
    expect(wb.failedJobCount.value).toBe(1)
    expect(wb.pendingDeleteCount.value).toBe(1)
    expect(wb.filteredRules.value).toHaveLength(2)

    wb.selectedAccountFilter.value = 'a2'
    expect(wb.filteredRules.value.map(r => r.id)).toEqual(['r2'])
    expect(wb.accountName('a1')).toBe('115 主盘')
    expect(wb.accountName('missing')).toBe('未知网盘')
  })

  it('guards destructive account delete with linked rule count before sending DELETE', async () => {
    const wb = useStrmWorkbench()
    wb.accounts.value = [
      { id: 'a1', name: '115 主盘', provider: '115', root: '0', drive: '', allow_proxy: false, disabled: false },
    ]
    wb.rules.value = [
      {
        id: 'r1',
        name: '电影',
        account_id: 'a1',
        remote_dir: '0',
        remote_path: '/Movies',
        output_dir: '/strm/movies',
        sync_subtitles: true,
        sync_nfo: false,
        linked_delete: false,
        enabled: true,
      },
    ]

    wb.requestDeleteAccount('a1')
    expect(wb.deleteConfirmOpen.value).toBe(true)
    expect(wb.pendingDelete.value).toEqual({
      kind: 'account',
      id: 'a1',
      name: '115 主盘',
      linkedRuleCount: 1,
    })
    expect(mocks.delete).not.toHaveBeenCalled()

    mocks.delete.mockResolvedValueOnce({ ok: true })
    mocks.get.mockResolvedValueOnce({ rules: [], accounts: [], jobs: [], linked_delete: [] })
    await wb.confirmDeleteTarget()

    expect(mocks.delete).toHaveBeenCalledWith('strm/accounts/a1')
    expect(wb.deleteConfirmOpen.value).toBe(false)
    expect(wb.feedbackType.value).toBe('success')
  })

  it('validates quarktv credentials and HTTPS refresh endpoint before saving', async () => {
    const wb = useStrmWorkbench()
    wb.openAddAccount()

    await wb.saveAccount({
      id: '',
      name: '夸克TV',
      provider: 'quarktv',
      root: '0',
      drive: '',
      secretValue: 'refresh-tok',
      accessToken: '',
      refreshEndpoint: 'http://insecure.example.test/refresh',
      allow_proxy: false,
      disabled: false,
    })
    expect(wb.drawerError.value).toContain('https://')
    expect(mocks.post).not.toHaveBeenCalled()

    await wb.saveAccount({
      id: '',
      name: '夸克TV',
      provider: 'quarktv',
      root: '0',
      drive: '',
      secretValue: '',
      accessToken: '',
      refreshEndpoint: '',
      allow_proxy: false,
      disabled: false,
    })
    expect(wb.drawerError.value).toContain('Access Token')
    expect(mocks.post).not.toHaveBeenCalled()

    mocks.post.mockResolvedValueOnce({ ok: true })
    mocks.get.mockResolvedValueOnce({ rules: [], accounts: [], jobs: [], linked_delete: [] })
    await wb.saveAccount({
      id: '',
      name: '夸克TV',
      provider: 'quarktv',
      root: '0',
      drive: '',
      secretValue: 'refresh-tok',
      accessToken: 'acc-tok',
      refreshEndpoint: 'https://refresh.example.test/token',
      allow_proxy: false,
      disabled: false,
    })
    expect(mocks.post).toHaveBeenCalledWith(
      'strm/accounts',
      expect.objectContaining({
        provider: 'quarktv',
        secrets: {
          access_token: 'acc-tok',
          refresh_token: 'refresh-tok',
          refresh_endpoint: 'https://refresh.example.test/token',
        },
      }),
    )
    expect(wb.drawerOpen.value).toBe(false)
  })

  it('guards full scan confirmation and serializes quick rule toggles', async () => {
    const wb = useStrmWorkbench()
    const rule = {
      id: 'r1',
      name: '电影库',
      account_id: 'a1',
      remote_dir: '0',
      remote_path: '/Movies',
      output_dir: '/strm/movies',
      sync_subtitles: false,
      sync_nfo: false,
      linked_delete: false,
      enabled: true,
    }

    wb.requestFullScan(rule)
    expect(wb.fullConfirmOpen.value).toBe(true)
    expect(mocks.post).not.toHaveBeenCalled()

    mocks.post.mockResolvedValueOnce({ active: false, mode: 'full', created: 2, skipped: 0, failed: 0 })
    mocks.get.mockResolvedValueOnce({ rules: [rule], accounts: [], jobs: [], linked_delete: [] })
    wb.confirmFullScan()
    await vi.waitFor(() => expect(mocks.post).toHaveBeenCalledWith('strm/generate', { mode: 'full', rule_id: 'r1', dry_run: false }))

    mocks.post.mockResolvedValueOnce({ ok: true })
    await wb.quickToggleRule(rule, 'sync_subtitles')
    expect(rule.sync_subtitles).toBe(true)
  })
})

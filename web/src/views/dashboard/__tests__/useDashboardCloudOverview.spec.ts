import { effectScope } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  computeAggregateScope,
  computeCacheMetrics,
  computeCloudOptions,
  formatCloudName,
  getActiveCloudOverviewConsumerCount,
  resetDashboardCloudOverviewForTest,
  useDashboardCloudOverview,
  type StrmOverviewResp,
} from '../useDashboardCloudOverview'

const mocks = vi.hoisted(() => ({
  get: vi.fn(),
}))

vi.mock('@/api', () => ({
  default: {
    get: mocks.get,
  },
}))

describe('useDashboardCloudOverview helpers', () => {
  const sampleOverview: StrmOverviewResp = {
    total_strm: 4062,
    accounts: [
      { id: 'c115', name: '115 主力盘', provider: '115' },
      { id: 'c139', name: '移动备份盘', provider: '139' },
      { id: 'quark', provider: 'quark', disabled: true },
    ],
    quotas: {
      c115: { total: 60 * 1024 ** 4, used: 18 * 1024 ** 4 },
      c139: { total: 4 * 1024 ** 4, used: 3.6 * 1024 ** 4 },
    },
    rules: [
      { id: 'r1', account_id: 'c115', enabled: true },
      { id: 'r2', account_id: 'c115', enabled: true },
      { id: 'r3', account_id: 'c139', enabled: true },
    ],
    rule_counts: {
      r1: 2000,
      r2: 940,
      r3: 618,
    },
    cache: {
      entries: 312,
      hits: 968,
      misses: 32,
    },
    linked_delete_pending: 2,
  }

  it('derives drive options with fallback names, tones, and per-account rule STRM counts', () => {
    expect(formatCloudName({ id: 'x', provider: 'quark' })).toBe('夸克网盘')
    const drives = computeCloudOptions(sampleOverview)
    expect(drives).toHaveLength(3)
    expect(drives[0]).toMatchObject({
      id: 'c115',
      label: '115 主力盘',
      online: true,
      hasQuota: true,
      percent: 30,
      tone: 'primary',
      strmCount: 2940,
      ruleCount: 2,
    })
    expect(drives[1]).toMatchObject({
      id: 'c139',
      percent: 90,
      tone: 'warn',
      strmCount: 618,
      ruleCount: 1,
    })
    expect(drives[2]).toMatchObject({
      id: 'quark',
      label: '夸克网盘',
      online: false,
      hasQuota: false,
      strmCount: 0,
      ruleCount: 0,
    })
  })

  it('aggregates all drives and focuses a single selected drive cleanly', () => {
    const drives = computeCloudOptions(sampleOverview)
    const allScope = computeAggregateScope(sampleOverview, drives, 'all')
    expect(allScope.isAll).toBe(true)
    expect(allScope.scopeLabel).toBe('全部 3 盘')
    expect(allScope.strmCount).toBe(4062)
    expect(allScope.ruleCount).toBe(3)
    expect(allScope.percent).toBe(34)

    const singleScope = computeAggregateScope(sampleOverview, drives, 'c115')
    expect(singleScope.isAll).toBe(false)
    expect(singleScope.scopeLabel).toBe('115 主力盘')
    expect(singleScope.strmCount).toBe(2940)
    expect(singleScope.ruleCount).toBe(2)
    expect(singleScope.percent).toBe(30)
  })

  it('computes 302 cache hit rate and handles zero-traffic fallback', () => {
    expect(computeCacheMetrics(sampleOverview)).toEqual({
      entries: 312,
      hits: 968,
      misses: 32,
      hitRate: 96.8,
      hitRateText: '96.8%',
    })
    expect(computeCacheMetrics({})).toEqual({
      entries: 0,
      hits: 0,
      misses: 0,
      hitRate: null,
      hitRateText: '待命中',
    })
  })
})

describe('useDashboardCloudOverview shared polling lifecycle', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    resetDashboardCloudOverviewForTest()
    mocks.get.mockReset()
    mocks.get.mockResolvedValue({ total_strm: 120, accounts: [] })
  })

  afterEach(() => {
    resetDashboardCloudOverviewForTest()
    vi.useRealTimers()
  })

  it('keeps polling alive when one consumer disposes and stops only after the last consumer disposes', async () => {
    const scopeA = effectScope()
    const scopeB = effectScope()

    scopeA.run(() => useDashboardCloudOverview(() => true))
    scopeB.run(() => useDashboardCloudOverview(() => true))
    expect(getActiveCloudOverviewConsumerCount()).toBe(2)

    await vi.advanceTimersByTimeAsync(0)
    expect(mocks.get).toHaveBeenCalledTimes(1)

    // Unmounting one card must NOT kill shared polling for remaining cards.
    scopeA.stop()
    expect(getActiveCloudOverviewConsumerCount()).toBe(1)

    await vi.advanceTimersByTimeAsync(30000)
    expect(mocks.get).toHaveBeenCalledTimes(2)

    // Unmounting the last card stops the shared interval cleanly.
    scopeB.stop()
    expect(getActiveCloudOverviewConsumerCount()).toBe(0)

    await vi.advanceTimersByTimeAsync(60000)
    expect(mocks.get).toHaveBeenCalledTimes(2)
  })
})

import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useGlobalSettingsStore } from '@/stores/global'
import { rowGridStyle, useDashboardLayout } from '../useDashboardLayout'

const mocks = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
}))

vi.mock('@/api', () => ({
  default: {
    get: mocks.get,
    post: mocks.post,
  },
}))

describe('useDashboardLayout', () => {
  beforeEach(() => {
    localStorage.clear()
    mocks.get.mockReset()
    mocks.post.mockReset()
    mocks.post.mockResolvedValue({ ok: true })
  })

  it('computes symmetric grid columns for stage, quad, tri, and full rows', () => {
    expect(rowGridStyle('full', ['mediaStatistic'])).toEqual({ '--ym-row-cols': 'minmax(0, 1fr)' })
    expect(rowGridStyle('quad', ['kpiStrm', 'kpiDirect', 'kpiUrlCache', 'kpiCloudOps'])).toEqual({
      '--ym-row-cols': 'repeat(4, minmax(0, 1fr))',
    })
    expect(rowGridStyle('stage', ['mediaRecommend', 'subscribeProgress'])).toEqual({
      '--ym-row-cols': 'minmax(0, 8fr) minmax(0, 4fr)',
    })
    expect(rowGridStyle('stage', ['subscribeProgress', 'mediaRecommend'])).toEqual({
      '--ym-row-cols': 'minmax(0, 4fr) minmax(0, 8fr)',
    })
    expect(rowGridStyle('tri', ['storage', 'cloudStrm', 'speed'])).toEqual({
      '--ym-row-cols': 'repeat(3, minmax(0, 1fr))',
    })
  })

  it('defaults to 6 curated rows with library off and cloudKpi enabled below latest', () => {
    const layout = useDashboardLayout()
    const visibleIds = layout.visibleRows.value.map(r => r.meta.id)
    expect(visibleIds).toEqual(['assets', 'stage', 'latest', 'cloudKpi', 'auto', 'telemetry'])
    expect(layout.config.value.enabled.library).toBe(false)
    expect(layout.config.value.enabled.quickActions).toBe(false)
    expect(layout.config.value.enabled.kpiStrm).toBe(true)
    layout.disposeTimers()
  })

  it('requires two-step confirmation for resetDefault and supports row/card stepping', () => {
    const layout = useDashboardLayout()
    const initialFirstRow = layout.visibleRows.value[0]?.meta.id
    expect(initialFirstRow).toBeDefined()

    layout.applyPreset('ops')
    expect(layout.config.value.preset).toBe('ops')

    // First click arms confirmation without resetting.
    layout.resetDefault()
    expect(layout.confirmingReset.value).toBe(true)
    expect(layout.config.value.preset).toBe('ops')

    // Second click resets back to balanced default.
    layout.resetDefault()
    expect(layout.confirmingReset.value).toBe(false)
    expect(layout.config.value.preset).toBe('balanced')

    // Stepping row order swaps adjacent visible rows.
    const first = layout.visibleRows.value[0].meta.id
    const second = layout.visibleRows.value[1].meta.id
    layout.stepVisibleRow(first, 1)
    expect(layout.visibleRows.value[0].meta.id).toBe(second)
    expect(layout.visibleRows.value[1].meta.id).toBe(first)

    layout.disposeTimers()
  })

  it('hides cloudStrm and cloudKpi row when ENABLE_STRM is false', () => {
    setActivePinia(createPinia())
    const globalStore = useGlobalSettingsStore()
    globalStore.setData({ ENABLE_STRM: false })

    const layout = useDashboardLayout()
    expect(layout.strmEnabled.value).toBe(false)

    const assetsRow = layout.visibleRows.value.find(r => r.meta.id === 'assets')
    expect(assetsRow?.cards).toEqual(['storage', 'mediaStatistic'])
    expect(layout.visibleRows.value.some(r => r.meta.id === 'cloudKpi')).toBe(false)
    expect(layout.widgetGroups.value.some(g => g.group === '网盘与 302 KPI')).toBe(false)
    expect(layout.widgetGroups.value.flatMap(g => g.items).some(i => i.id === 'cloudStrm')).toBe(false)

    globalStore.setData({ ENABLE_STRM: true })
    expect(layout.visibleRows.value.some(r => r.meta.id === 'cloudKpi')).toBe(true)
    layout.disposeTimers()
  })
})

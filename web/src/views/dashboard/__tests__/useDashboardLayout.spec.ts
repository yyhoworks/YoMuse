import { beforeEach, describe, expect, it, vi } from 'vitest'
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

  it('computes symmetric grid columns for stage, tri, and full rows', () => {
    expect(rowGridStyle('full', ['mediaStatistic'])).toEqual({ '--ym-row-cols': 'minmax(0, 1fr)' })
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
})

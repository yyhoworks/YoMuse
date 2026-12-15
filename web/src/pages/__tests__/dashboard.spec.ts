import DashboardPage from '@/pages/dashboard.vue'
import { globalLoadingStateManager } from '@/utils/loadingStateManager'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  apiGet: vi.fn(),
  apiPost: vi.fn(),
  routerPush: vi.fn(),
  toastSuccess: vi.fn(),
  toastError: vi.fn(),
}))

vi.mock('@/api', () => ({
  default: {
    get: (...args: unknown[]) => mocks.apiGet(...args),
    post: (...args: unknown[]) => mocks.apiPost(...args),
  },
}))

vi.mock('vue-router', async importOriginal => ({
  ...(await importOriginal<typeof import('vue-router')>()),
  useRouter: () => ({ push: mocks.routerPush }),
}))

vi.mock('vue-toastification', () => ({
  useToast: () => ({ success: mocks.toastSuccess, error: mocks.toastError }),
}))

describe('YoMuse Section 06 Dashboard', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    globalLoadingStateManager.reset()
    mocks.apiGet.mockReset()
    mocks.apiPost.mockReset().mockResolvedValue({})
    mocks.routerPush.mockReset()

    mocks.apiGet.mockImplementation((url: string) => {
      if (url === 'dashboard/statistic') {
        return Promise.resolve({
          movie_count: 120,
          tv_count: 45,
          episode_count: 980,
          strm_count: 3400,
          active_subscribe_count: 12,
          failed_transfer_count: 0,
        })
      }
      if (url === 'strm/overview') {
        return Promise.resolve({
          total_strm: 3400,
          linked_delete_pending: 1,
          cache: { hits: 199, misses: 1, entries: 500 },
          accounts: [{ id: 'acc-115', name: '主力115', provider: '115', allow_proxy: false, disabled: false }],
          rules: [{ id: 'r1', enabled: true }],
          job: { active: false, mode: '待机', target: '全部规则', progress: 0, created: 0, failed: 0 },
        })
      }
      if (url === 'dashboard/recent_imports') {
        return Promise.resolve([
          { id: 1, title: 'Dune Part Two', year: '2024', type: '电影', mode: 'link', status: true },
        ])
      }
      if (url === 'recommend/tmdb_trending') {
        return Promise.resolve([
          { tmdb_id: 693134, title: '沙丘：第二部', year: '2024', type: '电影', vote_average: 8.4 },
        ])
      }
      if (url === 'dashboard/downloader') {
        return Promise.resolve({ download_speed: 102400, upload_speed: 2048, free_space: 1024 ** 4 })
      }
      if (url === 'download/') return Promise.resolve([])
      if (url === 'dashboard/schedule') return Promise.resolve([{ id: 'auto_transfer', name: '自动整理', status: 'idle' }])
      return Promise.resolve({})
    })
  })

  it('renders 4 Swiss KPI cards, poster wall, 4-step pipeline, and 302 channels, clearing launch gate', async () => {
    const wrapper = mount(DashboardPage, {
      global: {
        stubs: {
          RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
          VIcon: true,
        },
      },
    })

    await flushPromises()
    expect(globalLoadingStateManager.getLoadingStates()['dashboard-initial-content']).toBe(false)
    expect(wrapper.findAll('.ym-kpi-card')).toHaveLength(4)
    expect(wrapper.text()).toContain('165')
    expect(wrapper.text()).toContain('99.5%')
    expect(wrapper.text()).toContain('3,400')
    expect(wrapper.text()).toContain('沙丘：第二部')
    expect(wrapper.text()).toContain('主力115')

    await wrapper.get('.ym-mini-btn.is-primary').trigger('click')
    await flushPromises()
    expect(mocks.apiPost).toHaveBeenCalledWith('strm/generate', { mode: 'incremental' })
  })
})

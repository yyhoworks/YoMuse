import DefaultLayout from '@/layouts/default/components/DefaultLayout.vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { reactive } from 'vue'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  apiGet: vi.fn(),
  routePath: '/recommend',
  toggleColorScheme: vi.fn(),
  isDark: { value: true },
}))

vi.mock('@/api', () => ({
  default: { get: (...args: unknown[]) => mocks.apiGet(...args) },
}))

vi.mock('vue-i18n', async importOriginal => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (key: string) => key }),
}))

vi.mock('vue-router', async importOriginal => ({
  ...(await importOriginal<typeof import('vue-router')>()),
  useRoute: () => reactive({ path: mocks.routePath, fullPath: mocks.routePath, meta: {} }),
  useRouter: () => ({ push: vi.fn(), back: vi.fn(), replace: vi.fn() }),
}))

vi.mock('@/composables/useThemeCustomizer', async () => ({
  ...(await import('@/composables/useThemeCustomizer')),
  useThemeCustomizer: () => ({
    isDark: mocks.isDark,
    toggleColorScheme: mocks.toggleColorScheme,
  }),
}))

vi.mock('@/stores', async () => {
  const { reactive } = await import('vue')
  return {
    useUserStore: () => reactive({ superUser: true, permissions: { admin: true }, userID: 1 }),
    useGlobalSettingsStore: () => ({ get: () => false }),
  }
})

vi.mock('vuetify', async importOriginal => {
  const { ref } = await import('vue')
  return {
    ...(await importOriginal<typeof import('vuetify')>()),
    useDisplay: () => ({ mdAndDown: ref(false), smAndDown: ref(false) }),
  }
})

vi.mock('@/composables/usePWA', async () => {
  const { ref } = await import('vue')
  return { usePWA: () => ({ appMode: ref(false) }) }
})

describe('DefaultLayout Swiss Columns shell', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    mocks.routePath = '/recommend'
    mocks.toggleColorScheme.mockReset()
    mocks.apiGet.mockImplementation((url: string) => {
      if (url === 'dashboard/memory') return Promise.resolve({ used: 42 })
      if (url === 'dashboard/statistic') return Promise.resolve({ failed_transfer_count: 2 })
      if (url === 'download/') return Promise.resolve([{ state: 'downloading' }])
      if (url === 'strm/overview') return Promise.resolve({ accounts: [{ enabled: true }, { enabled: true }] })
      return Promise.resolve({})
    })
  })

  it('renders 9 nav items, live telemetry status card, and discovery sub-nav pills', async () => {
    const wrapper = mount(DefaultLayout, {
      slots: { default: '<div data-testid="page-body">body</div>' },
      global: {
        stubs: {
          VerticalNavLayout: {
            template:
              '<div><header><slot name="navbar" :toggleVerticalOverlayNavActive="() => {}" /></header><aside><slot name="vertical-nav-content" /><slot name="after-vertical-nav-items" /></aside><main><slot /></main></div>',
          },
          VerticalNavLink: {
            props: ['item'],
            template: '<span class="nav-item-stub" :data-badge="item.badge ?? \'\'">{{ item.title }}</span>',
          },
          VerticalNavSectionTitle: { props: ['item'], template: '<span class="nav-sec-stub">{{ item.heading }}</span>' },
          SearchBar: true,
          ShortcutBar: true,
          UserNofification: true,
          UserNotification: true,
          UserProfile: true,
          OfflinePage: true,
          SystemUpdatePrompt: true,
          Footer: true,
          HeaderTab: true,
          RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
          VIcon: true,
          IconBtn: true,
          VBtn: true,
          VBadge: { template: '<div><slot /></div>' },
        },
      },
    })

    await flushPromises()
    expect(wrapper.findAll('.nav-item-stub')).toHaveLength(9)
    expect(wrapper.findAll('.nav-item-stub').every(node => !node.attributes('data-badge'))).toBe(true)
    expect(wrapper.find('.ym-engine-card').text()).toContain('RAM 42MB')
    expect(wrapper.find('.ym-subnav-bar').text()).toContain('推荐榜单')
    expect(wrapper.find('.ym-subnav-bar').text()).toContain('条件探索')
    expect(wrapper.find('.ym-subnav-bar').text()).toContain('搜索结果')

    await wrapper.get('.ym-theme-toggle').trigger('click')
    expect(mocks.toggleColorScheme).toHaveBeenCalledOnce()
  })
})

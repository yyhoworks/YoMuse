import VerticalNavLayout from '@/@layouts/components/VerticalNavLayout.vue'
import { THEME_CUSTOMIZER_CHANGE_EVENT } from '@/composables/useThemeCustomizer'
import { mount } from '@vue/test-utils'
import { h, nextTick } from 'vue'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  appMode: false,
  mdAndDown: false,
  displayEnvironment: 'browser' as 'browser' | 'standalone' | 'window-controls-overlay',
  footerDockHeight: undefined as { value: number | null } | undefined,
  scrollY: 0,
  state: 'expanded' as 'expanded' | 'compact' | 'revealed',
}))

vi.mock('@/composables/useShellScrollState', async () => {
  const { computed } = await import('vue')
  return {
    useShellScrollState: () => ({
      direction: computed(() => 'idle'),
      state: computed(() => mocks.state),
      scrollY: computed(() => mocks.scrollY),
    }),
  }
})

vi.mock('@/composables/useFooterDockHeight', async () => {
  const { ref } = await import('vue')
  mocks.footerDockHeight ??= ref<number | null>(null)
  return {
    useFooterDockHeight: () => ({ footerDockHeight: mocks.footerDockHeight }),
  }
})

vi.mock('@/composables/usePWA', async () => {
  const { computed } = await import('vue')
  return {
    usePWA: () => ({
      appMode: computed(() => mocks.appMode),
      displayEnvironment: computed(() => mocks.displayEnvironment),
      isStandaloneMode: computed(() => mocks.displayEnvironment === 'standalone'),
      isWindowControlsOverlayMode: computed(() => mocks.displayEnvironment === 'window-controls-overlay'),
    }),
  }
})

vi.mock('vue-router', async importOriginal => ({
  ...(await importOriginal<typeof import('vue-router')>()),
  useRoute: () => ({ path: '/dashboard', meta: {} }),
}))

vi.mock('vuetify', async importOriginal => {
  const { computed } = await import('vue')
  return {
    ...(await importOriginal<typeof import('vuetify')>()),
    useDisplay: () => ({ mdAndDown: computed(() => mocks.mdAndDown) }),
  }
})

function mountLayout() {
  return mount(VerticalNavLayout, {
    slots: {
      default: () => h('div', { 'data-testid': 'content' }, 'Content'),
    },
    global: {
      stubs: {
        VerticalNav: {
          props: ['collapsed', 'isOverlayNavActive'],
          template: '<aside :data-collapsed="String(collapsed)" />',
        },
      },
    },
  })
}

describe('VerticalNavLayout Swiss Columns shell', () => {
  beforeEach(() => {
    localStorage.clear()
    mocks.appMode = false
    mocks.mdAndDown = false
    mocks.displayEnvironment = 'browser'
  })

  it('toggles collapsed sidebar state from THEME_CUSTOMIZER_CHANGE_EVENT', async () => {
    const wrapper = mountLayout()
    expect(wrapper.get('.layout-wrapper').classes()).not.toContain('layout-vertical-nav-collapsed')

    window.dispatchEvent(
      new CustomEvent(THEME_CUSTOMIZER_CHANGE_EVENT, { detail: { theme: 'dark', layout: 'collapsed' } }),
    )
    await nextTick()

    expect(wrapper.get('.layout-wrapper').classes()).toContain('layout-vertical-nav-collapsed')
    expect(wrapper.get('aside').attributes('data-collapsed')).toBe('true')
  })

  it('hides desktop sidebar in appMode and activates app shell class', () => {
    mocks.appMode = true
    const wrapper = mountLayout()
    expect(wrapper.find('aside').exists()).toBe(false)
    expect(wrapper.get('.layout-wrapper').classes()).toContain('layout-app-shell')
  })
})

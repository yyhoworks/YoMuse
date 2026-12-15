import VerticalNav from '@/@layouts/components/VerticalNav.vue'
import { shallowMount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

vi.mock('vue-router', async importOriginal => ({
  ...(await importOriginal<typeof import('vue-router')>()),
  useRoute: () => ({ path: '/dashboard' }),
}))

vi.mock('vuetify', async importOriginal => {
  const { ref } = await import('vue')
  return {
    ...(await importOriginal<typeof import('vuetify')>()),
    useDisplay: () => ({ mdAndDown: ref(false) }),
  }
})

function renderNavigation(collapsed = false) {
  return shallowMount(VerticalNav, {
    props: {
      isOverlayNavActive: false,
      toggleIsOverlayNavActive: vi.fn(),
      collapsed,
    },
    global: {
      stubs: {
        BrandLogo: {
          props: ['layout', 'iconSize', 'wordmarkHeight'],
          template: '<div data-testid="brand-logo" :data-layout="layout" />',
        },
        PerfectScrollbar: { template: '<ul><slot /></ul>' },
        RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
      },
    },
  })
}

describe('VerticalNav Swiss Columns brand rail', () => {
  it('renders horizontal BrandLogo in the 208px desktop sidebar', () => {
    const wrapper = renderNavigation(false)
    const logo = wrapper.get('[data-testid="brand-logo"]')
    expect(logo.attributes('data-layout')).toBe('horizontal')
    expect(wrapper.text()).not.toContain('MOVIEPILOT')
  })

  it('switches BrandLogo to icon-only when sidebar is collapsed', () => {
    const wrapper = renderNavigation(true)
    const logo = wrapper.get('[data-testid="brand-logo"]')
    expect(logo.attributes('data-layout')).toBe('icon-only')
  })
})

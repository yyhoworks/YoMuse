import {
  applyStoredThemeCustomizerAppearance,
  readThemeCustomizerSettings,
  restoreThemeCustomizerSettingsFromServer,
  THEME_CUSTOMIZER_CHANGE_EVENT,
  useThemeCustomizer,
} from '@/composables/useThemeCustomizer'
import vuetify from '@/plugins/vuetify'
import { mount } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const persistenceMocks = vi.hoisted(() => ({
  readRemoteUserConfig: vi.fn(),
  writeRemoteUserConfig: vi.fn(),
}))

vi.mock('@/utils/themeSettingsPersistence', () => ({
  readRemoteUserConfig: persistenceMocks.readRemoteUserConfig,
  writeRemoteUserConfig: persistenceMocks.writeRemoteUserConfig,
  THEME_CUSTOMIZER_REMOTE_KEY: 'ThemeCustomizerSettings',
}))

describe('useThemeCustomizer Swiss Columns preferences', () => {
  function mountThemeCustomizer() {
    let customizer: ReturnType<typeof useThemeCustomizer> | undefined
    const wrapper = mount(
      defineComponent({
        setup() {
          customizer = useThemeCustomizer()
          return () => h('div')
        },
      }),
      { global: { plugins: [vuetify] } },
    )
    if (!customizer) throw new Error('theme customizer setup failed')
    return { customizer, wrapper }
  }

  beforeEach(() => {
    localStorage.clear()
    persistenceMocks.readRemoteUserConfig.mockReset()
    persistenceMocks.writeRemoteUserConfig.mockReset().mockResolvedValue(true)
  })

  it('defaults to Darkroom Black (dark) with vertical 208px sidebar', () => {
    expect(readThemeCustomizerSettings()).toEqual({ theme: 'dark', layout: 'vertical' })
    applyStoredThemeCustomizerAppearance(vuetify.theme)
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(document.documentElement.dataset.ymLayout).toBe('vertical')
  })

  it('toggles between Darkroom Black and Swiss White and switches sidebar collapsed state', () => {
    const listener = vi.fn()
    window.addEventListener(THEME_CUSTOMIZER_CHANGE_EVENT, listener)
    try {
      const { customizer } = mountThemeCustomizer()
      expect(customizer.isDark.value).toBe(true)

      customizer.toggleColorScheme()
      expect(customizer.isDark.value).toBe(false)
      expect(document.documentElement.dataset.theme).toBe('light')

      customizer.setLayout('collapsed')
      expect(document.documentElement.dataset.ymLayout).toBe('collapsed')
      expect(listener).toHaveBeenCalledTimes(2)
    } finally {
      window.removeEventListener(THEME_CUSTOMIZER_CHANGE_EVENT, listener)
    }
  })

  it('restores remote settings from server while normalizing deprecated glass values', async () => {
    persistenceMocks.readRemoteUserConfig.mockResolvedValue({ theme: 'glass', layout: 'collapsed' })
    const restored = await restoreThemeCustomizerSettingsFromServer(vuetify.theme)
    expect(restored).toEqual({ theme: 'dark', layout: 'collapsed' })
    expect(readThemeCustomizerSettings()).toEqual({ theme: 'dark', layout: 'collapsed' })
  })
})

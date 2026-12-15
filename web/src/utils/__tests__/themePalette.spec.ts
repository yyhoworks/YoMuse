import {
  applyDocumentThemeChrome,
  applyYoMuseThemePalette,
  getThemeColorScheme,
  getYoMuseThemePalette,
  normalizeThemePreference,
  readThemePreference,
} from '@/utils/themePalette'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import vuetify from '@/plugins/vuetify'

beforeEach(() => {
  localStorage.clear()
  vi.restoreAllMocks()
})

describe('YoMuse Swiss Columns themePalette', () => {
  it.each([
    [null, 'dark'],
    ['glass', 'dark'],
    ['purple', 'dark'],
    ['transparent', 'dark'],
    ['default', 'light'],
    ['light', 'light'],
    ['dark', 'dark'],
    ['auto', 'auto'],
  ])('normalizes %s to %s with Darkroom Black default', (stored, expected) => {
    if (stored !== null) localStorage.setItem('yomuse-theme', stored)
    expect(normalizeThemePreference(stored)).toBe(expected)
    expect(readThemePreference()).toBe(expected)
  })

  it.each(['light', 'dark'] as const)('applies Swiss Columns palettes cleanly across light/dark/auto (%s system)', system => {
    vi.spyOn(window, 'matchMedia').mockImplementation(
      query => ({ matches: system === 'dark', media: query }) as MediaQueryList,
    )
    for (const preference of ['light', 'dark', 'auto'] as const) {
      localStorage.setItem('yomuse-theme', preference)
      applyYoMuseThemePalette(vuetify.theme, preference)
      const chrome = applyDocumentThemeChrome(preference, { persistLoaderColors: true })
      const expected = preference === 'auto' ? system : preference
      const palette = getYoMuseThemePalette(expected)

      expect(getThemeColorScheme(preference)).toBe(expected)
      expect(vuetify.theme.global.name.value).toBe(expected)
      expect(palette.colors.background).toBe(expected === 'dark' ? '#0B0D11' : '#F5F6F8')
      expect(palette.colors.surface).toBe(expected === 'dark' ? '#141821' : '#FFFFFF')
      expect(palette.colors.primary).toBe(expected === 'dark' ? '#38BDF8' : '#0284C7')
      expect(chrome.resolvedTheme).toBe(expected)
      expect(document.documentElement.dataset.theme).toBe(expected)
      expect(document.documentElement.dataset.colorScheme).toBe(expected)
      expect(document.documentElement.dataset.themePreference).toBe(preference)
      expect(localStorage.getItem('yomuse-initial-resolved-theme')).toBe(expected)
    }
  })
})

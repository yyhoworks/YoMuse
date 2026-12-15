import { readonly, ref } from 'vue'
import type { useTheme } from 'vuetify'
import { checkPrefersColorSchemeIsDark } from '@/@core/utils'

/** YoMuse Swiss Columns 主题偏好：默认暗房黑（dark），支持瑞士白（light）或跟随系统（auto）。 */
export type ThemePreference = 'auto' | 'dark' | 'light'
export type ThemeColorScheme = 'light' | 'dark'

interface ApplyDocumentThemeChromeOptions {
  background?: string
  persistLoaderColors?: boolean
  primary?: string
}

/** 将历史主题名映射为 YoMuse 暗房黑 / 瑞士白偏好，退休旧玻璃/紫主题名。 */
export function normalizeThemePreference(value: unknown): ThemePreference {
  if (value === 'light' || value === 'default') return 'light'
  if (value === 'auto') return 'auto'
  return 'dark'
}

/** 读取已保存的主题偏好；首次访问默认使用 YoMuse 暗房黑。 */
export function readThemePreference(): ThemePreference {
  if (typeof localStorage === 'undefined') return 'dark'
  const raw = localStorage.getItem('yomuse-theme') ?? localStorage.getItem('theme')
  return raw ? normalizeThemePreference(raw) : 'dark'
}

const appearancePreference = ref<ThemePreference>(readThemePreference())
export const themeAppearancePreference = readonly(appearancePreference)
/** Compatibility alias for NativeNavigationHost until native shell migrates. */
export const glassAppearancePreference = themeAppearancePreference

export function getThemeColorScheme(preference: unknown = readThemePreference()): ThemeColorScheme {
  const normalized = normalizeThemePreference(preference)
  return normalized === 'auto' ? (checkPrefersColorSchemeIsDark() ? 'dark' : 'light') : normalized
}

/** YoMuse Swiss Columns VI v1.0 Vuetify 调色板（Darkroom Black & Swiss White）。 */
export function getYoMuseThemePalette(colorScheme: ThemeColorScheme = getThemeColorScheme()) {
  const darkPalette = {
    dark: true,
    colors: {
      'primary': '#38BDF8',
      'secondary': '#94A3B8',
      'on-secondary': '#0B0D11',
      'success': '#34D399',
      'info': '#38BDF8',
      'on-info': '#07131A',
      'warning': '#F59E0B',
      'error': '#EF4444',
      'on-error': '#FFFFFF',
      'on-primary': '#07131A',
      'on-success': '#062016',
      'on-warning': '#1C1304',
      'background': '#0B0D11',
      'on-background': '#F5F5F7',
      'surface': '#141821',
      'on-surface': '#F5F5F7',
      'surface-variant': '#1B202C',
      'on-surface-variant': '#C4CCD9',
      'grey-50': '#101319',
      'grey-100': '#141821',
      'grey-200': '#1B202C',
      'grey-300': '#212836',
      'grey-400': '#64748B',
      'grey-500': '#8892A4',
      'grey-600': '#C4CCD9',
      'grey-700': '#E2E8F0',
      'grey-800': '#F1F5F9',
      'grey-900': '#F5F5F7',
      'perfect-scrollbar-thumb': 'rgba(255, 255, 255, 0.2)',
      'skin-bordered-background': '#0B0D11',
      'skin-bordered-surface': '#141821',
      'card-background': '#141821',
    },
    variables: {
      'code-color': '#38BDF8',
      'overlay-scrim-background': '#05070B',
      'overlay-scrim-opacity': 0.68,
      'hover-opacity': 0.06,
      'focus-opacity': 0.14,
      'selected-opacity': 0.14,
      'activated-opacity': 0.14,
      'pressed-opacity': 0.18,
      'dragged-opacity': 0.12,
      'border-color': '#FFFFFF',
      'border-opacity': 0.09,
      'table-header-background': '#101319',
      'custom-background': '#1B202C',
      'card-background': '#141821',
      'shadow-key-umbra-opacity': 'rgba(0, 0, 0, 0.36)',
      'shadow-key-penumbra-opacity': 'rgba(0, 0, 0, 0.24)',
      'shadow-key-ambient-opacity': 'rgba(0, 0, 0, 0.14)',
    },
  }
  if (colorScheme === 'dark') return darkPalette

  return {
    dark: false,
    colors: {
      ...darkPalette.colors,
      'primary': '#0284C7',
      'on-primary': '#FFFFFF',
      'secondary': '#64748B',
      'on-secondary': '#FFFFFF',
      'success': '#059669',
      'on-success': '#FFFFFF',
      'info': '#0284C7',
      'on-info': '#FFFFFF',
      'warning': '#D97706',
      'on-warning': '#FFFFFF',
      'error': '#DC2626',
      'on-error': '#FFFFFF',
      'background': '#F5F6F8',
      'on-background': '#111318',
      'surface': '#FFFFFF',
      'on-surface': '#111318',
      'surface-variant': '#F2F4F7',
      'on-surface-variant': '#374151',
      'grey-50': '#F5F6F8',
      'grey-100': '#ECEFF3',
      'grey-200': '#E2E8F0',
      'grey-300': '#CBD5E1',
      'grey-400': '#94A3B8',
      'grey-500': '#64748B',
      'grey-600': '#475569',
      'grey-700': '#374151',
      'grey-800': '#1E293B',
      'grey-900': '#111318',
      'perfect-scrollbar-thumb': 'rgba(15, 23, 42, 0.2)',
      'skin-bordered-background': '#F5F6F8',
      'skin-bordered-surface': '#FFFFFF',
      'card-background': '#FFFFFF',
    },
    variables: {
      ...darkPalette.variables,
      'code-color': '#0284C7',
      'overlay-scrim-background': '#0F172A',
      'overlay-scrim-opacity': 0.36,
      'border-color': '#0F172A',
      'border-opacity': 0.09,
      'table-header-background': '#F2F4F7',
      'custom-background': '#F2F4F7',
      'card-background': '#FFFFFF',
      'shadow-key-umbra-opacity': 'rgba(15, 23, 42, 0.08)',
      'shadow-key-penumbra-opacity': 'rgba(15, 23, 42, 0.05)',
      'shadow-key-ambient-opacity': 'rgba(15, 23, 42, 0.03)',
    },
  }
}

/** Compatibility alias for plugin-shell callers until retired. */
export const getGlassThemePalette = getYoMuseThemePalette

export function applyYoMuseThemePalette(
  themeApi: ReturnType<typeof useTheme>,
  preference: ThemePreference = readThemePreference(),
) {
  appearancePreference.value = preference
  const scheme = getThemeColorScheme(preference)
  themeApi.global.name.value = scheme
  const darkPalette = getYoMuseThemePalette('dark')
  const lightPalette = getYoMuseThemePalette('light')
  if (themeApi.themes.value.dark) Object.assign(themeApi.themes.value.dark, darkPalette)
  if (themeApi.themes.value.light) Object.assign(themeApi.themes.value.light, lightPalette)
}

export const applyGlassThemePalette = applyYoMuseThemePalette

function setMetaContent(selector: string, content: string) {
  document.querySelectorAll<HTMLMetaElement>(selector).forEach(meta => {
    meta.content = content
  })
}

function ensureThemeColorMeta(themeColor: string) {
  const metas = document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]')
  if (metas.length) {
    metas.forEach(meta => {
      meta.content = themeColor
    })
    return
  }
  const meta = document.createElement('meta')
  meta.name = 'theme-color'
  meta.content = themeColor
  document.head.appendChild(meta)
}

export function applyDocumentThemeChrome(
  themePreference: string | null | undefined,
  options: ApplyDocumentThemeChromeOptions = {},
) {
  const preference = normalizeThemePreference(themePreference)
  appearancePreference.value = preference
  const colorScheme = getThemeColorScheme(preference)
  const palette = getYoMuseThemePalette(colorScheme).colors
  const background = options.background || palette.background
  const primary = options.primary || palette.primary

  document.documentElement.setAttribute('data-theme', colorScheme)
  document.documentElement.setAttribute('data-color-scheme', colorScheme)
  document.documentElement.setAttribute('data-theme-preference', preference)
  document.documentElement.style.setProperty('--initial-loader-bg', background)
  document.documentElement.style.setProperty('--initial-loader-color', primary)
  document.documentElement.style.backgroundColor = background
  document.documentElement.style.colorScheme = colorScheme

  if (document.body) {
    document.body.setAttribute('data-theme', colorScheme)
    document.body.setAttribute('data-theme-preference', preference)
    document.body.style.backgroundColor = background
    document.body.style.colorScheme = colorScheme
  }

  setMetaContent('meta[name="color-scheme"]', colorScheme === 'dark' ? 'dark light' : 'light dark')
  ensureThemeColorMeta(background)

  if (options.persistLoaderColors) {
    localStorage.setItem('yomuse-initial-loader-bg', background)
    localStorage.setItem('yomuse-initial-loader-color', primary)
    localStorage.setItem('yomuse-initial-resolved-theme', colorScheme)
  }

  return {
    background,
    colorScheme,
    primary,
    resolvedTheme: colorScheme,
  }
}

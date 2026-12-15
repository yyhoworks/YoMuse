import { computed, ref } from 'vue'
import { useTheme } from 'vuetify'
import {
  applyDocumentThemeChrome,
  applyYoMuseThemePalette,
  getThemeColorScheme,
  normalizeThemePreference,
  readThemePreference,
  type ThemeColorScheme,
  type ThemePreference,
} from '@/utils/themePalette'
import {
  readRemoteUserConfig,
  THEME_CUSTOMIZER_REMOTE_KEY,
  writeRemoteUserConfig,
} from '@/utils/themeSettingsPersistence'

export type ThemeCustomizerTheme = ThemePreference
export type ThemeCustomizerLayout = 'collapsed' | 'vertical'

export interface ThemeCustomizerSettings {
  theme: ThemeCustomizerTheme
  layout: ThemeCustomizerLayout
}

export const THEME_CUSTOMIZER_STORAGE_KEY = 'yomuse-theme-settings'
export const THEME_CUSTOMIZER_CHANGE_EVENT = 'yomuse-theme-settings-change'

function normalizeLayout(value: unknown): ThemeCustomizerLayout {
  return value === 'collapsed' ? 'collapsed' : 'vertical'
}

export function readThemeCustomizerSettings(): ThemeCustomizerSettings {
  const fallback: ThemeCustomizerSettings = {
    theme: readThemePreference(),
    layout: 'vertical',
  }
  if (typeof localStorage === 'undefined') return fallback
  try {
    const raw = localStorage.getItem(THEME_CUSTOMIZER_STORAGE_KEY)
    if (!raw) return fallback
    const parsed = JSON.parse(raw) as Partial<ThemeCustomizerSettings>
    return {
      theme: parsed.theme ? normalizeThemePreference(parsed.theme) : fallback.theme,
      layout: normalizeLayout(parsed.layout),
    }
  } catch {
    return fallback
  }
}

const settingsState = ref<ThemeCustomizerSettings>(readThemeCustomizerSettings())

function persistSettings(next: ThemeCustomizerSettings) {
  settingsState.value = next
  if (typeof localStorage !== 'undefined') {
    localStorage.setItem('yomuse-theme', next.theme)
    localStorage.setItem('theme', next.theme)
    localStorage.setItem(THEME_CUSTOMIZER_STORAGE_KEY, JSON.stringify(next))
  }
  void writeRemoteUserConfig(THEME_CUSTOMIZER_REMOTE_KEY, next)
  if (typeof window !== 'undefined') {
    window.dispatchEvent(new CustomEvent(THEME_CUSTOMIZER_CHANGE_EVENT, { detail: next }))
  }
}

export function applyThemeCustomizerRootSettings(settings: ThemeCustomizerSettings) {
  applyDocumentThemeChrome(settings.theme, { persistLoaderColors: true })
  if (typeof document !== 'undefined') {
    document.documentElement.dataset.ymLayout = settings.layout
  }
}

export function applyStoredThemeCustomizerAppearance(themeApi?: ReturnType<typeof useTheme>) {
  const settings = readThemeCustomizerSettings()
  settingsState.value = settings
  applyThemeCustomizerRootSettings(settings)
  if (themeApi) {
    applyYoMuseThemePalette(themeApi, settings.theme)
  }
}

export async function restoreThemeCustomizerSettingsFromServer(
  themeApi?: ReturnType<typeof useTheme>,
): Promise<ThemeCustomizerSettings | null> {
  const remote = await readRemoteUserConfig<Partial<ThemeCustomizerSettings>>(THEME_CUSTOMIZER_REMOTE_KEY)
  if (!remote) return null
  const restored: ThemeCustomizerSettings = {
    theme: remote.theme ? normalizeThemePreference(remote.theme) : 'dark',
    layout: normalizeLayout(remote.layout),
  }
  persistSettings(restored)
  applyThemeCustomizerRootSettings(restored)
  if (themeApi) {
    applyYoMuseThemePalette(themeApi, restored.theme)
  }
  return restored
}

export function useThemeCustomizer() {
  const themeApi = useTheme()

  const colorScheme = computed<ThemeColorScheme>(() => getThemeColorScheme(settingsState.value.theme))

  function updateSettings(patch: Partial<ThemeCustomizerSettings>) {
    const next: ThemeCustomizerSettings = {
      theme: patch.theme ? normalizeThemePreference(patch.theme) : settingsState.value.theme,
      layout: patch.layout ? normalizeLayout(patch.layout) : settingsState.value.layout,
    }
    persistSettings(next)
    applyThemeCustomizerRootSettings(next)
    applyYoMuseThemePalette(themeApi, next.theme)
  }

  function setTheme(theme: ThemeCustomizerTheme) {
    updateSettings({ theme })
  }

  function toggleColorScheme() {
    const nextScheme: ThemeColorScheme = colorScheme.value === 'dark' ? 'light' : 'dark'
    setTheme(nextScheme)
  }

  function setLayout(layout: ThemeCustomizerLayout) {
    updateSettings({ layout })
  }

  function resetSettings() {
    updateSettings({ theme: 'dark', layout: 'vertical' })
  }

  return {
    settings: settingsState,
    colorScheme,
    isDark: computed(() => colorScheme.value === 'dark'),
    setTheme,
    toggleColorScheme,
    setLayout,
    updateSettings,
    resetSettings,
  }
}

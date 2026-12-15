<script lang="ts" setup>
import { useTheme } from 'vuetify'
import { useToast } from 'vue-toastification'
import { BROWSER_PUSH_REVOKE_WARNING_EVENT } from '@/utils/browserPush'
import { ensureRenderComplete, removeEl } from './@core/utils/dom'
import api from '@/api'
import { useAuthStore, useGlobalSettingsStore, useUserStore } from '@/stores'
import { getBrowserLocale, setI18nLanguage } from './plugins/i18n'
import { SupportedLocale } from '@/types/i18n'
import { checkAndEmitUnreadMessages } from '@/utils/badge'
import { globalLoadingStateManager } from '@/utils/loadingStateManager'
import PWAInstallPrompt from '@/components/pwa/PWAInstallPrompt.vue'
import GithubTokenPrompt from '@/components/github/GithubTokenPrompt.vue'
import SharedDialogHost from '@/components/dialog/SharedDialogHost.vue'
import NativeNavigationHost from '@/components/native/NativeNavigationHost.vue'
import {
  applyStoredThemeCustomizerAppearance,
  restoreThemeCustomizerSettingsFromServer,
} from '@/composables/useThemeCustomizer'
import { completeLaunchLoading } from '@/composables/useLaunchLoading'
import { usePWA } from '@/composables/usePWA'
import { nativeChromeActive } from '@/native/layout'
import { applyDocumentThemeChrome, readThemePreference } from '@/utils/themePalette'
import { configureApexChartsTheme } from '@/utils/apexCharts'
import { useGlobalOfflineStatus } from '@/composables/useOfflineStatus'
import { useServerConnectionProbe } from '@/composables/useServerConnectionProbe'
import { useWebPushNotifications, WEB_PUSH_PERMISSION_REQUEST_KEY } from '@/composables/useWebPushNotifications'
import { useSystemRestartStatus } from '@/composables/useSystemRestart'
import { loadMediaSources } from '@/composables/useMediaSources'
import { loadModuleCatalog } from '@/composables/useModuleCatalog'
import { loadStorageCatalog } from '@/composables/useStorageOptions'

const nativeTransportAvailable = typeof window !== 'undefined' && window.MoviePilotNative?.transportVersion === 1
const LAUNCH_MIN_VISIBLE_MS = 240
const LAUNCH_MAX_WAIT_MS = 1000
const LAUNCH_EXIT_DURATION_MS = 160

function getLaunchNow() {
  return globalThis.performance?.now?.() ?? Date.now()
}

const launchStartedAt = Number.parseFloat(document.documentElement.dataset.launchStartedAt || '') || getLaunchNow()

function getRemainingLaunchBudget() {
  return Math.max(0, LAUNCH_MAX_WAIT_MS - (getLaunchNow() - launchStartedAt))
}

async function waitForLaunchTask(task: Promise<unknown>, timeoutMs: number, label: string) {
  const settledTask = task.catch(error => console.warn(`[Launch] ${label} failed`, error))
  if (timeoutMs <= 0) return
  let timer: number | undefined
  try {
    await Promise.race([
      settledTask,
      new Promise<void>(resolve => {
        timer = window.setTimeout(resolve, timeoutMs)
      }),
    ])
  } finally {
    if (timer !== undefined) window.clearTimeout(timer)
  }
}

async function waitForMinimumLaunchVisibility() {
  const remaining = LAUNCH_MIN_VISIBLE_MS - (getLaunchNow() - launchStartedAt)
  if (remaining > 0) {
    await new Promise<void>(resolve => window.setTimeout(resolve, remaining))
  }
}

const vuetifyTheme = useTheme()
const { global: globalTheme } = vuetifyTheme
applyStoredThemeCustomizerAppearance(vuetifyTheme)

function syncRootLaunchPalette() {
  const { background, primary } = globalTheme.current.value.colors
  applyDocumentThemeChrome(readThemePreference(), {
    background,
    persistLoaderColors: true,
    primary,
  })
}

const localeValue = getBrowserLocale()
setI18nLanguage(localeValue as SupportedLocale)

const authStore = useAuthStore()
const userStore = useUserStore()
const isLogin = computed(() => authStore.token)
const { requestPermissionAndSync } = useWebPushNotifications(() =>
  authStore.token && userStore.userID > 0 ? { account: String(userStore.userID), token: authStore.token } : null,
)
provide(WEB_PUSH_PERMISSION_REQUEST_KEY, requestPermissionAndSync)

const browserPushToast = useToast()
const { t: translateBrowserPush } = useI18n()
function showBrowserPushRevocationWarning() {
  browserPushToast.warning(translateBrowserPush('notification.webpush.revocationUnconfirmed'))
}
window.addEventListener(BROWSER_PUSH_REVOKE_WARNING_EVENT, showBrowserPushRevocationWarning)

const router = useRouter()
const { initializePWA } = usePWA()
const offlineStatus = useGlobalOfflineStatus()
const { isRestarting: isSystemRestarting } = useSystemRestartStatus()
const serverConnectionProbe = useServerConnectionProbe({
  isLoggedIn: isLogin,
  isRestarting: isSystemRestarting,
  offlineStatus,
  request: (path, config) => api.get(path, config),
})
const globalSettingsStore = useGlobalSettingsStore()

const initialRouteReadyPromise = router.isReady().catch(error => {
  console.warn('[Launch] Initial route readiness failed', error)
})

let prefersColorSchemeMediaQuery: MediaQueryList | null = null
let authenticatedStateTimer: number | null = null

watch(
  () => offlineStatus.connectionCheckRequestId.value,
  () => {
    if (isLogin.value) void serverConnectionProbe.probeServerConnection(true)
  },
)

watch(
  () => offlineStatus.connectionStatus.value,
  status => {
    if (status === 'online') serverConnectionProbe.resetAfterServerOnline()
  },
)

watch(
  () => offlineStatus.browserOnline.value,
  browserIsOnline => {
    if (!isLogin.value) return
    offlineStatus.requestConnectionCheck(browserIsOnline ? undefined : 'browser-offline')
  },
)

function updateHtmlThemeAttribute(themeName: string) {
  document.documentElement.setAttribute('data-theme', themeName)
  document.body?.setAttribute('data-theme', themeName)
  syncRootLaunchPalette()
}

function syncThemePreferenceFromStorage() {
  applyStoredThemeCustomizerAppearance(vuetifyTheme)
  updateHtmlThemeAttribute(globalTheme.name.value)
  configureApexChartsTheme()
}

watch(nativeChromeActive, syncThemePreferenceFromStorage, { flush: 'sync' })

function handleSystemThemeChange() {
  if (readThemePreference() === 'auto') syncThemePreferenceFromStorage()
}

function handleVisibilityThemeSync() {
  if (document.visibilityState === 'visible') {
    syncThemePreferenceFromStorage()
    if (isLogin.value && !offlineStatus.isOnline.value) offlineStatus.requestConnectionCheck()
  }
}

function handlePageShowThemeSync() {
  if (document.visibilityState === 'visible' && isLogin.value && !offlineStatus.isOnline.value) {
    offlineStatus.requestConnectionCheck()
  }
  syncThemePreferenceFromStorage()
}

async function initializeAuthenticatedState() {
  if (!isLogin.value) return
  try {
    globalLoadingStateManager.setLoadingState('global-settings', true)
    await globalSettingsStore.initialize()
    await globalSettingsStore.loadUserSettings()
    await restoreThemeCustomizerSettingsFromServer(vuetifyTheme).catch(error => {
      console.warn('[Theme] 从服务端恢复外观设置失败', error)
    })
    await Promise.all([loadMediaSources(), loadModuleCatalog(), loadStorageCatalog()])
  } finally {
    globalLoadingStateManager.setLoadingState('global-settings', false)
  }
}

async function waitForInitialContentReady() {
  const contentReady = (async () => {
    await initialRouteReadyPromise
    await initializeAuthenticatedState().catch(error => {
      console.warn('[Launch] Authenticated state initialization failed', error)
    })
    await globalLoadingStateManager.waitForAllComplete(getRemainingLaunchBudget())
    await nextTick()
    await new Promise<void>(resolve => window.requestAnimationFrame(() => resolve()))
  })()
  await waitForLaunchTask(contentReady, getRemainingLaunchBudget(), 'Initial content')
}

function scheduleAuthenticatedStateInitialization() {
  if (authenticatedStateTimer) window.clearTimeout(authenticatedStateTimer)
  authenticatedStateTimer = window.setTimeout(() => {
    authenticatedStateTimer = null
    void initializeAuthenticatedState()
  }, 150)
}

async function animateAndRemoveLoader() {
  const loadingBg = document.querySelector('#loading-bg') as HTMLElement | null
  if (loadingBg) {
    loadingBg.classList.add('loading-complete')
    await new Promise<void>(resolve => {
      window.setTimeout(() => {
        removeEl('#loading-bg')
        document.documentElement.removeAttribute('data-launch-loading')
        document.documentElement.style.removeProperty('overflow')
        document.body?.style.removeProperty('overflow')
        completeLaunchLoading()
        resolve()
      }, LAUNCH_EXIT_DURATION_MS)
    })
  } else {
    completeLaunchLoading()
  }
}

async function removeLoadingWithStateCheck() {
  try {
    await waitForLaunchTask(initializePWA(), getRemainingLaunchBudget(), 'PWA detection')
    await waitForInitialContentReady()
    await waitForMinimumLaunchVisibility()
    await animateAndRemoveLoader()
    if (isLogin.value) checkAndEmitUnreadMessages()
  } catch (error) {
    console.warn('[Launch] State checks failed; revealing shell', error)
    globalLoadingStateManager.reset()
    await animateAndRemoveLoader()
  }
}

onMounted(async () => {
  const url = new URL(window.location.href)
  if (url.searchParams.has('_t')) {
    url.searchParams.delete('_t')
    window.history.replaceState(null, '', url.pathname + url.search + url.hash)
  }

  configureApexChartsTheme()
  applyStoredThemeCustomizerAppearance(vuetifyTheme)
  updateHtmlThemeAttribute(globalTheme.name.value)

  watch(
    () => [globalTheme.name.value, globalTheme.current.value.dark] as const,
    ([newTheme]) => {
      updateHtmlThemeAttribute(newTheme)
      configureApexChartsTheme()
    },
  )

  prefersColorSchemeMediaQuery = window.matchMedia?.('(prefers-color-scheme: dark)') ?? null
  prefersColorSchemeMediaQuery?.addEventListener('change', handleSystemThemeChange)
  document.addEventListener('visibilitychange', handleVisibilityThemeSync)
  window.addEventListener('pageshow', handlePageShowThemeSync)
  window.addEventListener('focus', handlePageShowThemeSync)

  ensureRenderComplete(() => {
    nextTick(() => void removeLoadingWithStateCheck())
  })
  if (isLogin.value) serverConnectionProbe.startHeartbeat()

  watch(isLogin, loggedIn => {
    if (loggedIn) {
      serverConnectionProbe.startHeartbeat()
      scheduleAuthenticatedStateInitialization()
    } else {
      if (authenticatedStateTimer) {
        window.clearTimeout(authenticatedStateTimer)
        authenticatedStateTimer = null
      }
      serverConnectionProbe.stopHeartbeat()
      offlineStatus.markServerOnline()
    }
  })
})

onUnmounted(() => {
  window.removeEventListener(BROWSER_PUSH_REVOKE_WARNING_EVENT, showBrowserPushRevocationWarning)
  if (authenticatedStateTimer) {
    window.clearTimeout(authenticatedStateTimer)
    authenticatedStateTimer = null
  }
  serverConnectionProbe.stopHeartbeat()
  prefersColorSchemeMediaQuery?.removeEventListener('change', handleSystemThemeChange)
  prefersColorSchemeMediaQuery = null
  document.removeEventListener('visibilitychange', handleVisibilityThemeSync)
  window.removeEventListener('pageshow', handlePageShowThemeSync)
  window.removeEventListener('focus', handlePageShowThemeSync)
})
</script>

<template>
  <div class="app-wrapper">
    <VApp>
      <RouterView />
      <NativeNavigationHost v-if="nativeTransportAvailable" />
      <SharedDialogHost />
      <PWAInstallPrompt v-if="!nativeTransportAvailable" />
      <GithubTokenPrompt />
    </VApp>
  </div>
</template>

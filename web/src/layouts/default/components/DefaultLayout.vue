<script lang="ts" setup>
import VerticalNavSectionTitle from '@/@layouts/components/VerticalNavSectionTitle.vue'
import VerticalNavLayout from '@layouts/components/VerticalNavLayout.vue'
import VerticalNavLink from '@layouts/components/VerticalNavLink.vue'
import EngineStatusCard from './EngineStatusCard.vue'
import Footer from './Footer.vue'
import UserNofification from './UserNotification.vue'
import SearchBar from './SearchBar.vue'
import ShortcutBar from './ShortcutBar.vue'
import UserProfile from './UserProfile.vue'
import HeaderTab from './HeaderTab.vue'
import OfflinePage from './OfflinePage.vue'
import SystemUpdatePrompt from '@/components/system/SystemUpdatePrompt.vue'
import { useGlobalSettingsStore, useUserStore } from '@/stores'
import { getNavMenus } from '@/router/i18n-menu'
import { isStrmEnabled } from '@/utils/strmFeature'
import { getMediaSourceCatalog } from '@/utils/mediaId'
import { getModuleCatalog } from '@/composables/useModuleCatalog'
import type { NavMenu } from '@/@layouts/types'
import { useDisplay } from 'vuetify'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { buildUserPermissionContext, filterMenusByPermission, hasPermission } from '@/utils/permission'
import { usePWA } from '@/composables/usePWA'
import { useCompactFabStackTouch } from '@/composables/useCompactFabStackTouch'
import { normalizeAppRoutePath, useAppBackNavigation } from '@/composables/useAppBackNavigation'
import { buildFooterMenus } from '@/utils/footerNavigation'
import { appUnreadMessageCount } from '@/utils/badge'
import { NAVBAR_ACTION_TRAY_KEY } from './navbarActionTray'
import {
  readThemeCustomizerSettings,
  THEME_CUSTOMIZER_CHANGE_EVENT,
  useThemeCustomizer,
  type ThemeCustomizerSettings,
} from '@/composables/useThemeCustomizer'
import { useShellTelemetry } from '@/composables/useShellTelemetry'
import { useShellHeaderTabs } from './useShellHeaderTabs'
import { resolveHubSubLinks, resolvePageHeaderMeta } from './shellMeta'
import { nativeChromeActive } from '@/native/layout'

const display = useDisplay()
const { appMode } = usePWA()
useCompactFabStackTouch()
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const { isDark, toggleColorScheme } = useThemeCustomizer()
const themeLayout = ref(readThemeCustomizerSettings().layout)

const userStore = useUserStore()
const globalSettingsStore = useGlobalSettingsStore()
const strmEnabled = computed(() => isStrmEnabled(globalSettingsStore.getData))
const mediaSourceCatalog = getMediaSourceCatalog()
const moduleCatalog = getModuleCatalog()
const userPermissions = computed(() => buildUserPermissionContext(userStore.superUser, userStore.permissions))
const canAdmin = computed(() => hasPermission(userPermissions.value, 'admin'))
const { telemetry, refreshTelemetry } = useShellTelemetry(true)
const {
  dynamicHeaderTab,
  visibleDynamicHeaderTabItems,
  showDynamicHeaderTab,
  visibleDynamicHeaderButtons,
  navbarExtraHeight,
  mainContentPaddingTop,
  handleTabChange,
  resolveMaybeRefValue,
  handleHeaderButtonClick,
} = useShellHeaderTabs(userPermissions)

const currentPageMeta = computed(() =>
  resolvePageHeaderMeta(route.path, route.meta?.title, { enableStrm: strmEnabled.value }),
)
const hubSubLinks = computed(() => resolveHubSubLinks(route.path))
const isDesktopFloatingLayout = computed(() => !display.mdAndDown.value && !appMode.value)
const showSidebarSearch = computed(() => isDesktopFloatingLayout.value && themeLayout.value !== 'collapsed')
const showTopHubSubLinks = computed(() => isDesktopFloatingLayout.value && hubSubLinks.value.length > 0)
const effectiveNavbarExtraHeight = computed(() => (isDesktopFloatingLayout.value ? '0rem' : navbarExtraHeight.value))
const effectiveMainContentPaddingTop = computed(() => (isDesktopFloatingLayout.value ? '0rem' : mainContentPaddingTop.value))
const isDashboardRoute = computed(() => route.path === '/dashboard' || route.path === '/')
const dashboardStatusLabel = computed(() => {
  if (!telemetry.value.online) return '连接检查中'
  const parts: string[] = []
  if (strmEnabled.value && telemetry.value.channelsReady > 0) parts.push(`${telemetry.value.channelsReady} 网盘就绪`)
  else parts.push('运行正常')
  if (telemetry.value.activeDownloads > 0) parts.push(`${telemetry.value.activeDownloads} 下载中`)
  return parts.join(' · ')
})

const appRootPaths = computed(() => {
  const authorizedMenus = filterMenusByPermission(
    getNavMenus(t, { enableStrm: strmEnabled.value }),
    userPermissions.value,
  )
  const paths = buildFooterMenus(authorizedMenus)
    .map(menu => normalizeAppRoutePath(menu.to))
    .filter(Boolean)
  if (!paths.includes('/apps')) paths.push('/apps')
  return paths
})

const { canGoBack: showAppBackButton, goBack } = useAppBackNavigation({
  route,
  router,
  rootPaths: appRootPaths,
  enabled: computed(() => appMode.value && !nativeChromeActive.value),
})

const rawMenus = computed(() =>
  filterMenusByPermission(getNavMenus(t, { enableStrm: strmEnabled.value }), userPermissions.value),
)

const startMenus = computed(() => rawMenus.value.filter(item => item.header === t('menu.start')))
const discoveryMenus = computed(() => rawMenus.value.filter(item => item.header === t('menu.discovery')))
const organizeMenus = computed(() => rawMenus.value.filter(item => item.header === t('menu.organize')))
const systemMenus = computed(() => rawMenus.value.filter(item => item.header === t('menu.system')))
const getMenuIdentity = (item: NavMenu) => `${item.title}-${JSON.stringify(item.to ?? null)}`

const isSmallNavbar = computed(() => Boolean(display.smAndDown?.value))
const navbarActionsRef = ref<HTMLElement | null>(null)
const collapsibleActionListRef = ref<HTMLElement | null>(null)
const isNavbarActionsExpanded = ref(false)
const hasNotificationUnread = ref(false)
const communityMedalState = ref({ visible: false, unseen: false })

const collapsibleActionCount = computed(
  () => (canAdmin.value ? 2 : 0) + 1 + (communityMedalState.value.visible ? 1 : 0),
)
const isCompactNavbarActions = computed(
  () => !nativeChromeActive.value && isSmallNavbar.value && collapsibleActionCount.value > 1,
)
const hasCollapsedNavbarAlert = computed(
  () => hasNotificationUnread.value || appUnreadMessageCount.value > 0 || communityMedalState.value.unseen,
)
const navbarActionsToggleLabel = computed(() => (isNavbarActionsExpanded.value ? t('common.collapse') : t('nav.more')))

function collapseNavbarActions() {
  isNavbarActionsExpanded.value = false
}

function handleNavbarActionsOutsidePointerDown(event: Event) {
  if (!isNavbarActionsExpanded.value) return
  const target = event.target instanceof Element ? event.target : null
  if (!target || navbarActionsRef.value?.contains(target) || target.closest('.v-overlay__content')) return
  collapseNavbarActions()
}

function handleNavbarActionsKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && isNavbarActionsExpanded.value) collapseNavbarActions()
}

provide(NAVBAR_ACTION_TRAY_KEY, {
  itemsContainer: computed(() => collapsibleActionListRef.value),
  setCommunityMedalState: state => {
    communityMedalState.value = state
  },
  collapseTray: collapseNavbarActions,
})

watch(isCompactNavbarActions, compact => {
  if (!compact) collapseNavbarActions()
})
watch(() => route.fullPath ?? route.path, collapseNavbarActions)

function handleThemeCustomizerChange(event: Event) {
  themeLayout.value = (event as CustomEvent<ThemeCustomizerSettings>).detail.layout
}

onMounted(() => {
  window.addEventListener(THEME_CUSTOMIZER_CHANGE_EVENT, handleThemeCustomizerChange)
  document.addEventListener('pointerdown', handleNavbarActionsOutsidePointerDown, true)
  document.addEventListener('keydown', handleNavbarActionsKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener(THEME_CUSTOMIZER_CHANGE_EVENT, handleThemeCustomizerChange)
  document.removeEventListener('pointerdown', handleNavbarActionsOutsidePointerDown, true)
  document.removeEventListener('keydown', handleNavbarActionsKeydown)
})

watch(strmEnabled, () => {
  void refreshTelemetry(true)
})
watch([userPermissions, mediaSourceCatalog, moduleCatalog], () => undefined, { deep: true })
</script>

<template>
  <SystemUpdatePrompt :enabled="canAdmin" :avoid-agent-assistant="false" />
  <OfflinePage />

  <VerticalNavLayout :style="{ '--navbar-tab-height': effectiveNavbarExtraHeight }">
    <template #navbar="{ toggleVerticalOverlayNavActive }">
      <div class="ym-topbar-row">
        <div class="ym-topbar-left">
          <IconBtn
            v-if="!appMode && display.mdAndDown.value"
            class="ms-n2 me-1"
            aria-label="展开导航"
            @click="toggleVerticalOverlayNavActive(true)"
          >
            <VIcon icon="mdi-menu" />
          </IconBtn>
          <IconBtn
            v-if="showAppBackButton"
            class="app-back-btn ms-n2 me-1"
            :title="t('common.back')"
            :aria-label="t('common.back')"
            @click="goBack"
          >
            <VIcon icon="mdi-arrow-left" size="22" />
          </IconBtn>
          <div class="ym-page-heading">
            <h1 class="ym-page-title">{{ currentPageMeta.title }}</h1>
            <nav v-if="showTopHubSubLinks" class="ym-top-segment" aria-label="子视图切换">
              <RouterLink
                v-for="link in hubSubLinks"
                :key="link.to"
                :to="link.to"
                class="ym-top-segment-item"
                :class="{ 'is-active': route.path === link.to }"
              >
                <VIcon :icon="link.icon" size="15" />
                <span>{{ link.title }}</span>
              </RouterLink>
            </nav>
            <span
              v-else-if="isDashboardRoute && !isSmallNavbar"
              class="ym-top-status-pill"
              :class="{ 'is-offline': !telemetry.online }"
            >
              <span class="ym-top-status-dot" />
              <span>{{ dashboardStatusLabel }}</span>
            </span>
            <span v-else-if="!isSmallNavbar && display.lgAndUp.value && currentPageMeta.subtitle" class="ym-page-caption">
              {{ currentPageMeta.subtitle }}
            </span>
          </div>
        </div>

        <div
          ref="navbarActionsRef"
          class="theme-navbar-actions d-flex align-center"
          :class="{
            'theme-navbar-actions--compact': isCompactNavbarActions,
            'theme-navbar-actions--expanded': isCompactNavbarActions && isNavbarActionsExpanded,
          }"
        >
          <SearchBar v-if="!showSidebarSearch" />

          <div id="ym-topbar-page-actions" class="ym-topbar-page-actions" />
          <span v-if="!isSmallNavbar" class="ym-topbar-divider" aria-hidden="true" />

          <button
            v-if="!nativeChromeActive"
            type="button"
            class="ym-theme-toggle"
            :title="isDark ? '切换至瑞士白' : '切换至暗房黑'"
            :aria-label="isDark ? '切换至瑞士白' : '切换至暗房黑'"
            @click="toggleColorScheme"
          >
            <VIcon :icon="isDark ? 'mdi-weather-night' : 'mdi-weather-sunny'" size="17" />
          </button>

          <div
            class="theme-navbar-actions__tray"
            :class="{
              'theme-navbar-actions__tray--collapsible': isCompactNavbarActions,
              'theme-navbar-actions__tray--expanded': isCompactNavbarActions && isNavbarActionsExpanded,
            }"
          >
            <div class="theme-navbar-actions__reveal">
              <div
                ref="collapsibleActionListRef"
                class="theme-navbar-actions__items"
                :aria-hidden="isCompactNavbarActions && !isNavbarActionsExpanded ? 'true' : undefined"
                :inert="isCompactNavbarActions && !isNavbarActionsExpanded"
              >
                <ShortcutBar v-if="canAdmin" />
                <UserNofification @update:unread="hasNotificationUnread = $event" />
              </div>
            </div>
            <VBadge
              v-if="isCompactNavbarActions && !isNavbarActionsExpanded && hasCollapsedNavbarAlert"
              dot
              color="error"
              :offset-x="5"
              :offset-y="5"
              class="theme-navbar-actions__toggle-badge"
            >
              <IconBtn
                class="theme-navbar-actions__toggle"
                :title="navbarActionsToggleLabel"
                :aria-label="navbarActionsToggleLabel"
                :aria-expanded="isNavbarActionsExpanded"
                @click="isNavbarActionsExpanded = !isNavbarActionsExpanded"
              >
                <VIcon icon="mdi-dots-horizontal" />
              </IconBtn>
            </VBadge>
            <IconBtn
              v-else-if="isCompactNavbarActions"
              class="theme-navbar-actions__toggle"
              :title="navbarActionsToggleLabel"
              :aria-label="navbarActionsToggleLabel"
              :aria-expanded="isNavbarActionsExpanded"
              @click="isNavbarActionsExpanded = !isNavbarActionsExpanded"
            >
              <VIcon :icon="isNavbarActionsExpanded ? 'mdi-chevron-right' : 'mdi-dots-horizontal'" />
            </IconBtn>
          </div>

          <RouterLink v-if="!appMode && !nativeChromeActive && !isSmallNavbar" to="/discover" class="ym-topbar-cta">
            <VIcon icon="mdi-plus" size="16" />
            <span>新建订阅</span>
          </RouterLink>
          <UserProfile />
        </div>
      </div>
    </template>

    <template v-if="showSidebarSearch" #before-vertical-nav-items>
      <div class="ym-sidebar-search">
        <SearchBar />
      </div>
    </template>

    <template #vertical-nav-content>
      <VerticalNavLink v-for="item in startMenus" :key="`start-${getMenuIdentity(item)}`" :item="item" />
      <VerticalNavSectionTitle v-if="discoveryMenus.length > 0" :item="{ heading: '影视与订阅' }" />
      <VerticalNavLink v-for="item in discoveryMenus" :key="`discovery-${getMenuIdentity(item)}`" :item="item" />
      <VerticalNavSectionTitle
        v-if="organizeMenus.length > 0"
        :item="{ heading: strmEnabled ? '整理与网盘' : '下载与整理' }"
      />
      <VerticalNavLink v-for="item in organizeMenus" :key="`organize-${getMenuIdentity(item)}`" :item="item" />
      <VerticalNavSectionTitle v-if="systemMenus.length > 0" :item="{ heading: t('menu.system') }" />
      <VerticalNavLink v-for="item in systemMenus" :key="`system-${getMenuIdentity(item)}`" :item="item" />
    </template>

    <template #after-vertical-nav-items>
      <EngineStatusCard
        v-if="!appMode"
        :telemetry="telemetry"
        :collapsed="themeLayout === 'collapsed'"
        :strm-enabled="strmEnabled"
      />
    </template>

    <template #dynamic-header-tab>
      <div v-if="showDynamicHeaderTab && !isDesktopFloatingLayout">
        <HeaderTab
          :items="visibleDynamicHeaderTabItems"
          :model-value="dynamicHeaderTab!.modelValue"
          @update:model-value="handleTabChange"
        >
          <template #append>
            <VBtn
              v-for="button in visibleDynamicHeaderButtons"
              :key="button.icon"
              :icon="button.icon"
              :variant="button.variant || 'text'"
              :color="resolveMaybeRefValue(button.color, 'gray')"
              :size="button.size || 'default'"
              :class="button.class || 'settings-icon-button'"
              :loading="resolveMaybeRefValue(button.loading, false)"
              :disabled="resolveMaybeRefValue(button.disabled, false)"
              :data-menu-activator="button.dataAttr"
              @click="handleHeaderButtonClick(button)"
            />
          </template>
        </HeaderTab>
      </div>
    </template>

    <div class="main-content-wrapper" :style="{ paddingTop: effectiveMainContentPaddingTop }">
      <div v-if="!showTopHubSubLinks && hubSubLinks.length > 0" class="ym-subnav-bar">
        <RouterLink
          v-for="link in hubSubLinks"
          :key="link.to"
          :to="link.to"
          class="ym-subnav-pill"
          :class="{ 'is-active': route.path === link.to }"
        >
          <VIcon :icon="link.icon" size="15" />
          <span>{{ link.title }}</span>
        </RouterLink>
      </div>
      <div v-if="showDynamicHeaderTab && isDesktopFloatingLayout" class="ym-inline-header-tabs">
        <HeaderTab
          :items="visibleDynamicHeaderTabItems"
          :model-value="dynamicHeaderTab!.modelValue"
          @update:model-value="handleTabChange"
        >
          <template #append>
            <VBtn
              v-for="button in visibleDynamicHeaderButtons"
              :key="button.icon"
              :icon="button.icon"
              :variant="button.variant || 'text'"
              :color="resolveMaybeRefValue(button.color, 'gray')"
              :size="button.size || 'default'"
              :class="button.class || 'settings-icon-button'"
              :loading="resolveMaybeRefValue(button.loading, false)"
              :disabled="resolveMaybeRefValue(button.disabled, false)"
              :data-menu-activator="button.dataAttr"
              @click="handleHeaderButtonClick(button)"
            />
          </template>
        </HeaderTab>
      </div>
      <slot />
    </div>

    <template #footer>
      <Footer :show-nav="true" />
    </template>
  </VerticalNavLayout>
</template>

<style lang="scss" scoped src="./_default-layout-shell.scss"></style>

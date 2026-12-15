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
import { useUserStore } from '@/stores'
import { getNavMenus } from '@/router/i18n-menu'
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
const mediaSourceCatalog = getMediaSourceCatalog()
const moduleCatalog = getModuleCatalog()
const userPermissions = computed(() => buildUserPermissionContext(userStore.superUser, userStore.permissions))
const canAdmin = computed(() => hasPermission(userPermissions.value, 'admin'))
const { telemetry } = useShellTelemetry(true)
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

const currentPageMeta = computed(() => resolvePageHeaderMeta(route.path, route.meta?.title))
const hubSubLinks = computed(() => resolveHubSubLinks(route.path))

const appRootPaths = computed(() => {
  const authorizedMenus = filterMenusByPermission(getNavMenus(t), userPermissions.value)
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

const rawMenus = computed(() => filterMenusByPermission(getNavMenus(t), userPermissions.value))

function decorateMenus(items: NavMenu[]): NavMenu[] {
  return items.map(item => {
    if (item.to === '/downloading' && telemetry.value.activeDownloads > 0) {
      return { ...item, badge: telemetry.value.activeDownloads, badgeTone: 'primary' }
    }
    if (item.to === '/history' && telemetry.value.failedTransfers > 0) {
      return { ...item, badge: telemetry.value.failedTransfers, badgeTone: 'danger' }
    }
    return item
  })
}

const startMenus = computed(() => decorateMenus(rawMenus.value.filter(item => item.header === t('menu.start'))))
const discoveryMenus = computed(() => decorateMenus(rawMenus.value.filter(item => item.header === t('menu.discovery'))))
const organizeMenus = computed(() => decorateMenus(rawMenus.value.filter(item => item.header === t('menu.organize'))))
const systemMenus = computed(() => decorateMenus(rawMenus.value.filter(item => item.header === t('menu.system'))))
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

watch([userPermissions, mediaSourceCatalog, moduleCatalog], () => undefined, { deep: true })
</script>

<template>
  <SystemUpdatePrompt :enabled="canAdmin" :avoid-agent-assistant="false" />
  <OfflinePage />

  <VerticalNavLayout :style="{ '--navbar-tab-height': navbarExtraHeight }">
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
            <p v-if="!isSmallNavbar" class="ym-page-subtitle">{{ currentPageMeta.subtitle }}</p>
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
          <SearchBar />

          <button
            v-if="!nativeChromeActive"
            type="button"
            class="ym-theme-toggle"
            :title="isDark ? '切换至瑞士白' : '切换至暗房黑'"
            @click="toggleColorScheme"
          >
            <VIcon :icon="isDark ? 'mdi-weather-night' : 'mdi-weather-sunny'" size="16" />
            <span v-if="!isSmallNavbar">{{ isDark ? '暗房黑' : '瑞士白' }}</span>
          </button>

          <RouterLink v-if="!appMode && !nativeChromeActive && !isSmallNavbar" to="/discover" class="ym-topbar-cta">
            <VIcon icon="mdi-plus" size="16" />
            <span>新建订阅</span>
          </RouterLink>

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
          <UserProfile />
        </div>
      </div>
    </template>

    <template #vertical-nav-content>
      <VerticalNavLink v-for="item in startMenus" :key="`start-${getMenuIdentity(item)}`" :item="item" />
      <VerticalNavSectionTitle v-if="discoveryMenus.length > 0" :item="{ heading: '影视与订阅' }" />
      <VerticalNavLink v-for="item in discoveryMenus" :key="`discovery-${getMenuIdentity(item)}`" :item="item" />
      <VerticalNavSectionTitle v-if="organizeMenus.length > 0" :item="{ heading: '整理与网盘' }" />
      <VerticalNavLink v-for="item in organizeMenus" :key="`organize-${getMenuIdentity(item)}`" :item="item" />
      <VerticalNavSectionTitle v-if="systemMenus.length > 0" :item="{ heading: t('menu.system') }" />
      <VerticalNavLink v-for="item in systemMenus" :key="`system-${getMenuIdentity(item)}`" :item="item" />
    </template>

    <template #after-vertical-nav-items>
      <EngineStatusCard v-if="!appMode" :telemetry="telemetry" :collapsed="themeLayout === 'collapsed'" />
    </template>

    <template #dynamic-header-tab>
      <div v-if="showDynamicHeaderTab">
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

    <div class="main-content-wrapper" :style="{ paddingTop: mainContentPaddingTop }">
      <div v-if="hubSubLinks.length > 0" class="ym-subnav-bar">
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
      <slot />
    </div>

    <template #footer>
      <Footer :show-nav="true" />
    </template>
  </VerticalNavLayout>
</template>

<style lang="scss" scoped>
.main-content-wrapper {
  block-size: 100%;
  inline-size: 100%;
}

.ym-topbar-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  block-size: 4rem;
}

.ym-topbar-left {
  display: flex;
  align-items: center;
  min-inline-size: 0;
}

.ym-page-heading {
  min-inline-size: 0;
}

.ym-page-title {
  margin: 0;
  color: var(--ym-ink);
  font-size: 17px;
  font-weight: 720;
  letter-spacing: -0.02em;
  line-height: 1.2;
  white-space: nowrap;
}

.ym-page-subtitle {
  margin: 2px 0 0;
  overflow: hidden;
  color: var(--ym-ink-muted);
  font-size: 11.5px;
  line-height: 1.25;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.theme-navbar-actions {
  flex: 0 0 auto;
  gap: 8px;

  :deep(.search-desktop-activator) {
    flex: 0 1 clamp(14.5rem, 21vw, 19rem);
    inline-size: auto;
    min-inline-size: 13.5rem;
  }

  :deep(.search-desktop-activator .search-input-wrapper) {
    block-size: 36px;
    border: 1px solid var(--ym-border);
    border-radius: var(--ym-radius-ctrl, 10px);
    background: var(--ym-surface-2);
    padding-inline: 11px 8px;
  }

  :deep(.search-shortcut-badge) {
    border: 1px solid var(--ym-border-strong);
    border-radius: 6px;
    background: var(--ym-bg);
    color: var(--ym-ink-muted);
    font-family: var(--font-mono);
    font-size: 10.5px;
    padding: 2px 6px;
  }
}

.ym-theme-toggle {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  block-size: 36px;
  padding-inline: 11px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-ctrl, 10px);
  background: var(--ym-surface-2);
  color: var(--ym-ink-secondary);
  cursor: pointer;
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;

  &:hover {
    border-color: var(--ym-border-strong);
    color: var(--ym-ink);
  }
}

.ym-topbar-cta {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  block-size: 36px;
  padding-inline: 13px;
  border-radius: var(--ym-radius-ctrl, 10px);
  background: var(--ym-primary);
  color: var(--ym-primary-ink);
  font-size: 12.5px;
  font-weight: 700;
  text-decoration: none;
  white-space: nowrap;

  &:hover {
    opacity: 0.9;
  }
}

.ym-subnav-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  padding-block-end: 12px;
  margin-block-end: 14px;
  border-block-end: 1px solid var(--ym-border);
}

.ym-subnav-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 12px;
  border: 1px solid var(--ym-border);
  border-radius: var(--ym-radius-pill, 999px);
  background: var(--ym-surface);
  color: var(--ym-ink-secondary);
  font-size: 12.5px;
  font-weight: 550;
  text-decoration: none;

  &:hover {
    border-color: var(--ym-border-strong);
    color: var(--ym-ink);
  }

  &.is-active {
    border-color: var(--ym-primary);
    background: var(--ym-primary-soft);
    color: var(--ym-primary);
    font-weight: 650;
  }
}

.theme-navbar-actions__tray,
.theme-navbar-actions__reveal,
.theme-navbar-actions__items {
  display: contents;
}

.theme-navbar-actions--compact {
  flex: 0 0 auto;
  min-inline-size: 0;
}

.theme-navbar-actions__tray--collapsible {
  display: inline-flex;
  align-items: center;
  border: 1px solid transparent;
  border-radius: 9999px;

  .theme-navbar-actions__reveal {
    display: grid;
    grid-template-columns: 0fr;
    opacity: 0;
    pointer-events: none;
    transition: grid-template-columns 200ms var(--ym-ease), opacity 160ms var(--ym-ease);
  }

  .theme-navbar-actions__items {
    display: inline-flex;
    overflow: hidden;
    align-items: center;
    gap: 2px;
    min-inline-size: 0;
  }
}

.theme-navbar-actions__tray--collapsible.theme-navbar-actions__tray--expanded {
  border-color: var(--ym-border);
  background: var(--ym-surface-2);
  padding-inline: 4px 2px;

  .theme-navbar-actions__reveal {
    grid-template-columns: 1fr;
    opacity: 1;
    pointer-events: auto;
  }
}
</style>

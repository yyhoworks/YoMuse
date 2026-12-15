import { computed, isRef, nextTick, onUnmounted, provide, watch, type ComputedRef } from 'vue'
import { useRoute } from 'vue-router'
import { filterItemsByPermission, hasItemPermission, type UserPermissionContext } from '@/utils/permission'
import { nativeHeaderRegistration } from '@/native/registry'
import { nativeChromeActive } from '@/native/layout'
import type {
  DynamicHeaderTabConfig as DynamicHeaderTab,
  DynamicHeaderTabButton,
} from '@/composables/useDynamicHeaderTab'

type DynamicHeaderTabWindow = Window & { __VUE_INJECT_DYNAMIC_HEADER_TAB__?: (tab: DynamicHeaderTab) => void }

export function useShellHeaderTabs(userPermissions: ComputedRef<UserPermissionContext>) {
  const route = useRoute()
  const dynamicHeaderTab = nativeHeaderRegistration

  const registerDynamicHeaderTab = (tab: DynamicHeaderTab) => {
    if (tab.routePath && tab.routePath !== route.path) return
    tab.routePath = route.path
    dynamicHeaderTab.value = { ...tab }
  }

  const unregisterDynamicHeaderTab = (routePath?: string, ownerId?: string) => {
    if (routePath && dynamicHeaderTab.value?.routePath !== routePath) return
    if (ownerId && dynamicHeaderTab.value?.ownerId !== ownerId) return
    dynamicHeaderTab.value = null
  }

  const visibleDynamicHeaderTabItems = computed(() => {
    if (!dynamicHeaderTab.value || dynamicHeaderTab.value.routePath !== route.path) return []
    return filterItemsByPermission(dynamicHeaderTab.value.items, userPermissions.value)
  })

  const hasDynamicHeaderTab = computed(() => visibleDynamicHeaderTabItems.value.length > 0)
  const showDynamicHeaderTab = computed(() => hasDynamicHeaderTab.value && !nativeChromeActive.value)
  const visibleDynamicHeaderButtons = computed(() => {
    if (!hasDynamicHeaderTab.value) return []
    const buttons = (dynamicHeaderTab.value?.appendButtons ?? []).filter(
      button => resolveMaybeRefValue(button.show, true) !== false,
    )
    return filterItemsByPermission(buttons, userPermissions.value)
  })

  const navbarExtraHeight = computed(() => (showDynamicHeaderTab.value ? '2.75rem' : '0rem'))
  const mainContentPaddingTop = computed(() => (showDynamicHeaderTab.value ? '3rem' : '0rem'))

  const handleTabChange = (newValue: string) => {
    if (!dynamicHeaderTab.value) return
    if (!visibleDynamicHeaderTabItems.value.some(item => item.tab === newValue)) return
    dynamicHeaderTab.value.modelValue = newValue
    dynamicHeaderTab.value.onUpdateModelValue?.(newValue)
  }

  if (typeof window !== 'undefined') {
    ;(window as DynamicHeaderTabWindow).__VUE_INJECT_DYNAMIC_HEADER_TAB__ = registerDynamicHeaderTab
    window.__VUE_UNINJECT_DYNAMIC_HEADER_TAB__ = unregisterDynamicHeaderTab
  }

  provide('registerDynamicHeaderTab', registerDynamicHeaderTab)
  provide('unregisterDynamicHeaderTab', unregisterDynamicHeaderTab)

  watch(
    () => route.path,
    () => {
      nextTick(() => {
        if (dynamicHeaderTab.value && dynamicHeaderTab.value.routePath !== route.path) {
          dynamicHeaderTab.value = null
        }
      })
    },
  )

  onUnmounted(() => {
    if (
      typeof window !== 'undefined' &&
      (window as DynamicHeaderTabWindow).__VUE_INJECT_DYNAMIC_HEADER_TAB__ === registerDynamicHeaderTab
    ) {
      dynamicHeaderTab.value = null
      delete (window as DynamicHeaderTabWindow).__VUE_INJECT_DYNAMIC_HEADER_TAB__
      if (window.__VUE_UNINJECT_DYNAMIC_HEADER_TAB__ === unregisterDynamicHeaderTab) {
        delete window.__VUE_UNINJECT_DYNAMIC_HEADER_TAB__
      }
    }
  })

  function resolveMaybeRefValue<T>(value: T | ComputedRef<T> | undefined, fallback: T): T {
    return isRef(value) ? value.value : (value ?? fallback)
  }

  function handleHeaderButtonClick(button: DynamicHeaderTabButton) {
    if (
      !hasItemPermission(button, userPermissions.value) ||
      resolveMaybeRefValue(button.loading, false) ||
      resolveMaybeRefValue(button.disabled, false)
    )
      return
    button.action?.()
  }

  return {
    dynamicHeaderTab,
    visibleDynamicHeaderTabItems,
    showDynamicHeaderTab,
    visibleDynamicHeaderButtons,
    navbarExtraHeight,
    mainContentPaddingTop,
    handleTabChange,
    resolveMaybeRefValue,
    handleHeaderButtonClick,
  }
}

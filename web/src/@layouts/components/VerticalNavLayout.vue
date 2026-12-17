<script lang="ts">
import { useDisplay } from 'vuetify'
import VerticalNav from '@layouts/components/VerticalNav.vue'
import {
  readThemeCustomizerSettings,
  THEME_CUSTOMIZER_CHANGE_EVENT,
  type ThemeCustomizerSettings,
} from '@/composables/useThemeCustomizer'
import { usePWA } from '@/composables/usePWA'
import { useShellScrollState } from '@/composables/useShellScrollState'
import { useFooterDockHeight } from '@/composables/useFooterDockHeight'
import { nativeChromeActive } from '@/native/layout'

export default defineComponent({
  setup(_props, { slots }) {
    const isOverlayNavActive = ref(false)
    const isLayoutOverlayVisible = ref(false)
    const toggleIsOverlayNavActive = useToggle(isOverlayNavActive)

    const route = useRoute()
    const { mdAndDown } = useDisplay()
    const { appMode, displayEnvironment, isStandaloneMode, isWindowControlsOverlayMode } = usePWA()
    const { footerDockHeight } = useFooterDockHeight()
    const themeLayout = ref(readThemeCustomizerSettings().layout)
    const canUseDesktopLayout = computed(() => !mdAndDown.value && !appMode.value)
    const isOverlayShell = computed(() => mdAndDown.value && !appMode.value)
    const isCollapsedLayout = computed(() => canUseDesktopLayout.value && themeLayout.value === 'collapsed')

    syncRef(isOverlayNavActive, isLayoutOverlayVisible)

    watch(isOverlayShell, active => {
      if (!active) isOverlayNavActive.value = false
    })

    const isDialogOpen = ref(false)
    let dialogObserver: MutationObserver | null = null
    const shellScroll = useShellScrollState({ scrollLocked: isDialogOpen })

    const handleThemeCustomizerChange = (event: Event) => {
      const settings = (event as CustomEvent<ThemeCustomizerSettings>).detail
      themeLayout.value = settings.layout
    }

    const checkDialogState = () => {
      isDialogOpen.value = document.documentElement.classList.contains('v-overlay-scroll-blocked')
    }

    onMounted(() => {
      window.addEventListener(THEME_CUSTOMIZER_CHANGE_EVENT, handleThemeCustomizerChange)
      checkDialogState()
      dialogObserver = new MutationObserver(checkDialogState)
      dialogObserver.observe(document.documentElement, {
        attributes: true,
        attributeFilter: ['class'],
      })
    })

    onBeforeUnmount(() => {
      window.removeEventListener(THEME_CUSTOMIZER_CHANGE_EVENT, handleThemeCustomizerChange)
      dialogObserver?.disconnect()
      dialogObserver = null
    })

    return () => {
      const verticalNav = appMode.value
        ? null
        : h(
            VerticalNav,
            {
              isOverlayNavActive: isOverlayNavActive.value,
              toggleIsOverlayNavActive,
              collapsed: isCollapsedLayout.value,
            },
            {
              'nav-header': () => slots['vertical-nav-header']?.(),
              'before-nav-items': () => slots['before-vertical-nav-items']?.(),
              'default': () => slots['vertical-nav-content']?.(),
              'after-nav-items': () => slots['after-vertical-nav-items']?.(),
            },
          )

      const navbar = h(
        'header',
        {
          class: ['layout-navbar'],
          'data-shell-navbar-state': shellScroll.state.value,
          inert: nativeChromeActive.value || (appMode.value && shellScroll.state.value === 'compact') ? '' : undefined,
          'aria-hidden': nativeChromeActive.value ? 'true' : undefined,
        },
        [
          h(
            'div',
            { class: 'navbar-content-container' },
            [
              slots.navbar?.({
                toggleVerticalOverlayNavActive: toggleIsOverlayNavActive,
              }),
              slots['dynamic-header-tab']?.()
                ? h('div', { class: 'layout-dynamic-header-tab' }, slots['dynamic-header-tab']?.())
                : null,
            ].filter(Boolean),
          ),
        ],
      )

      const main = h(
        'main',
        { class: 'layout-page-content' },
        h('section', { class: 'page-content-container' }, slots.default?.()),
      )

      const shouldShowFooter = !route.meta.hideFooter
      const isNavbarAwayFromTop = canUseDesktopLayout.value
        ? shellScroll.scrollY.value >= 12
        : shellScroll.state.value !== 'expanded'
      const isNavbarCompact = appMode.value && shellScroll.state.value === 'compact'
      const isNavbarRevealed = appMode.value && shellScroll.state.value === 'revealed'

      const footer = h('footer', { class: 'layout-footer' }, [
        h(
          'div',
          {
            class: [
              'footer-content-container',
              (!shouldShowFooter || appMode.value) && 'footer-content-container-noheight',
            ],
          },
          slots.footer?.(),
        ),
      ])

      const layoutOverlay = isOverlayShell.value
        ? h('div', {
            class: ['layout-overlay', 'touch-none', { visible: isLayoutOverlayVisible.value }],
            onClick: () => {
              isLayoutOverlayVisible.value = !isLayoutOverlayVisible.value
            },
          })
        : null

      return h(
        'div',
        {
          class: [
            'layout-wrapper layout-nav-type-vertical layout-navbar-static layout-footer-static layout-content-width-fluid',
            'layout-navbar-fixed',
            isOverlayShell.value && 'layout-overlay-nav',
            appMode.value && 'layout-app-shell',
            isStandaloneMode.value && 'layout-standalone-pwa-shell',
            isWindowControlsOverlayMode.value && 'layout-window-controls-overlay-shell',
            isOverlayShell.value && 'layout-mobile-drawer-shell',
            isCollapsedLayout.value && 'layout-vertical-nav-collapsed',
            isNavbarAwayFromTop && 'layout-navbar-away-from-top',
            isNavbarCompact && 'layout-navbar-compact',
            isNavbarRevealed && 'layout-navbar-revealed',
            route.meta.layoutWrapperClasses,
            isNavbarAwayFromTop && 'window-scrolled',
          ],
          'data-shell-mode': appMode.value ? 'app' : mdAndDown.value ? 'drawer' : 'desktop',
          'data-shell-display-environment': displayEnvironment.value,
          'data-shell-navbar-attachment': appMode.value ? 'contextual' : 'connected',
          'data-shell-scroll-direction': shellScroll.direction.value,
          style: {
            '--layout-footer-dock-height': `${footerDockHeight.value ?? 0}px`,
          },
        },
        [verticalNav, h('div', { class: 'layout-content-wrapper' }, [navbar, main, footer]), layoutOverlay],
      )
    }
  },
})
</script>

<style lang="scss">
@use '@configured-variables' as variables;
@use '@layouts/styles/placeholders';
@use '@layouts/styles/mixins';

.layout-page-content {
  position: relative;
  z-index: 1;
  margin-block-start: 0;
}

.layout-wrapper.layout-nav-type-vertical {
  --layout-navbar-safe-area-top: env(safe-area-inset-top, 0px);
  --layout-navbar-safe-area-inline: 0px;
  --layout-navbar-block-size: calc(
    var(--layout-navbar-safe-area-top) + #{variables.$layout-vertical-nav-navbar-height} + var(--navbar-tab-height, 0px)
  );
  min-block-size: 100%;
  background: var(--ym-bg);

  .layout-content-wrapper {
    display: flex;
    flex-direction: column;
    flex-grow: 1;
    min-inline-size: 0;
    min-block-size: calc(var(--vh, 1vh) * 100);
    background: transparent;
  }

  .layout-navbar {
    position: sticky;
    z-index: variables.$layout-vertical-nav-layout-navbar-z-index;
    backface-visibility: hidden;
    min-block-size: var(--layout-navbar-block-size);
    inline-size: 100%;
    inset-block-start: 0;
    background: transparent;
    border-block-end: 1px solid transparent;
    transition:
      background-color 0.18s var(--ym-ease, cubic-bezier(0.22, 1, 0.36, 1)),
      border-color 0.18s var(--ym-ease, cubic-bezier(0.22, 1, 0.36, 1)),
      transform 0.18s var(--ym-ease, cubic-bezier(0.22, 1, 0.36, 1));

    .navbar-content-container {
      min-block-size: var(--layout-navbar-block-size);
      padding-block-start: var(--layout-navbar-safe-area-top);
      padding-inline: 0;
    }
  }

  &.window-scrolled .layout-navbar {
    background: var(--ym-glass);
    backdrop-filter: blur(18px);
    -webkit-backdrop-filter: blur(18px);
    border-block-end-color: var(--ym-border);
  }

  &:not(.layout-overlay-nav):not(.layout-app-shell) {
    display: grid;
    grid-template-columns: variables.$layout-vertical-nav-width minmax(0, 1fr);
    column-gap: 28px;
    align-items: start;
    inline-size: 100%;
    max-inline-size: 1920px;
    margin-inline: auto;
    padding: 20px 32px 0;

    .layout-content-wrapper {
      min-block-size: calc(100dvh - 20px);
    }

    .layout-navbar {
      inset-block-start: 20px;
      border: 1px solid var(--ym-border);
      border-radius: 16px;
      background: var(--ym-sidebar-glass);
      backdrop-filter: blur(18px);
      -webkit-backdrop-filter: blur(18px);
      box-shadow: var(--ym-shadow-sm);
      margin-block-end: 0.25rem;
      transition:
        border-color 0.18s var(--ym-ease, cubic-bezier(0.22, 1, 0.36, 1)),
        box-shadow 0.18s var(--ym-ease, cubic-bezier(0.22, 1, 0.36, 1)),
        background-color 0.18s var(--ym-ease, cubic-bezier(0.22, 1, 0.36, 1));

      .navbar-content-container {
        padding-inline: 1.125rem;
      }
    }

    &.window-scrolled .layout-navbar {
      border-color: var(--ym-border-strong);
      background: var(--ym-sidebar-glass);
      box-shadow: var(--ym-shadow);
    }
  }

  &.layout-app-shell.layout-navbar-compact:not(.layout-standalone-pwa-shell):not(.layout-window-controls-overlay-shell)
    .layout-navbar {
    transform: translate3d(0, -100%, 0);
  }

  &.layout-standalone-pwa-shell {
    --layout-navbar-safe-area-inline: max(env(safe-area-inset-left, 0px), env(safe-area-inset-right, 0px));
  }

  &.layout-standalone-pwa-shell .layout-navbar {
    padding-inline: var(--layout-navbar-safe-area-inline);
  }

  &.layout-window-controls-overlay-shell {
    --layout-navbar-safe-area-top: env(titlebar-area-height, 0px);

    .layout-vertical-nav {
      padding-block-start: var(--layout-navbar-safe-area-top);
    }
  }

  .layout-footer {
    @include mixins.boxed-content;
  }

  .layout-overlay {
    position: fixed;
    z-index: variables.$layout-overlay-z-index;
    background-color: rgb(0 0 0 / 60%);
    cursor: pointer;
    inset: 0;
    opacity: 0;
    pointer-events: none;
    transition: opacity 0.2s ease-in-out;

    &.visible {
      opacity: 1;
      pointer-events: auto;
    }
  }

  &.layout-app-shell,
  &.layout-overlay-nav {
    background: var(--ym-bg);

    .layout-navbar {
      position: fixed;
      inset-inline: 0;
      inline-size: 100%;
      background: var(--ym-glass);
      backdrop-filter: blur(16px);
      -webkit-backdrop-filter: blur(16px);
      border-block-end-color: var(--ym-border);

      .navbar-content-container {
        padding-inline: 1rem;
      }
    }

    .layout-page-content {
      padding-block-start: calc(var(--layout-navbar-safe-area-top, env(safe-area-inset-top, 0px)) + 5rem);
    }
  }

  &.layout-vertical-nav-collapsed:not(.layout-overlay-nav):not(.layout-app-shell) {
    grid-template-columns: variables.$layout-vertical-nav-collapsed-width minmax(0, 1fr);

    .layout-vertical-nav:not(.overlay-nav) {
      .nav-header {
        justify-content: center;
        padding-inline: 0;
      }

      .nav-before-slot,
      .nav-item-title,
      .nav-section-title,
      .ym-nav-pill-count {
        display: none;
      }

      .nav-link a.ym-nav-item {
        justify-content: center;
        padding-inline: 0;
        margin-inline: 10px;
      }
    }
  }
}

.layout-wrapper.layout-nav-type-vertical.layout-overlay-nav {
  .layout-navbar {
    inline-size: 100%;
    padding-inline: var(--layout-navbar-safe-area-inline);
  }
}

@media (max-width: 768px) {
  .layout-wrapper.layout-nav-type-vertical .layout-navbar .navbar-content-container {
    padding-inline: 0.75rem;
  }
}
</style>

import { createRouter, createWebHashHistory, type RouteLocationNormalized } from 'vue-router'
import { configureNProgress } from '@/api/nprogress'
import { useAuthStore, useUserStore } from '@/stores'
import { setNavigatingState as setRequestNavigatingState } from '@/utils/requestOptimizer'
import {
  buildUserPermissionContext,
  hasItemPermission,
  PERMISSION_FEATURE,
  type PermissionProtectedItem,
  type UserPermissionKey,
} from '@/utils/permission'

configureNProgress()

const router = createRouter({
  history: createWebHashHistory(import.meta.env.BASE_URL),
  scrollBehavior(to, _from, savedPosition) {
    if (to.meta.keepAlive && savedPosition) return savedPosition
    return { top: 0 }
  },
  routes: [
    {
      path: '/',
      redirect: () => {
        const authStore = useAuthStore()
        return authStore.token ? '/dashboard' : '/login'
      },
    },
    {
      path: '/',
      component: () => import('../layouts/default.vue'),
      children: [
        {
          path: '/dashboard',
          component: () => import('../pages/dashboard.vue'),
          meta: { keepAlive: true, requiresAuth: true, permission: 'admin' },
        },
        {
          path: '/recommend',
          component: () => import('../pages/discover/recommend.vue'),
          meta: {
            keepAlive: true,
            requiresAuth: true,
            permission: 'discovery',
            feature: PERMISSION_FEATURE.DISCOVERY_RECOMMEND,
          },
        },
        {
          path: '/discover',
          component: () => import('../pages/discover/index.vue'),
          meta: {
            keepAlive: true,
            requiresAuth: true,
            permission: 'discovery',
            feature: PERMISSION_FEATURE.DISCOVERY_EXPLORE,
          },
        },
        {
          path: '/resource',
          component: () => import('../pages/resource.vue'),
          meta: {
            keepAlive: true,
            requiresAuth: true,
            permission: 'search',
            feature: PERMISSION_FEATURE.SEARCH_RESOURCE,
          },
        },
        {
          path: '/subscribe/movie',
          component: () => import('../pages/subscribe/index.vue'),
          meta: {
            keepAlive: true,
            keepAliveKey: 'subscribe-movie',
            requiresAuth: true,
            permission: 'subscribe',
            feature: PERMISSION_FEATURE.SUBSCRIBE_MOVIE,
            subType: '电影',
          },
        },
        {
          path: '/subscribe/tv',
          component: () => import('../pages/subscribe/index.vue'),
          meta: {
            keepAlive: true,
            keepAliveKey: 'subscribe-tv',
            requiresAuth: true,
            permission: 'subscribe',
            feature: PERMISSION_FEATURE.SUBSCRIBE_TV,
            subType: '电视剧',
          },
        },
        {
          path: '/calendar',
          component: () => import('../pages/subscribe/calendar.vue'),
          meta: {
            keepAlive: true,
            requiresAuth: true,
            permission: 'subscribe',
            feature: PERMISSION_FEATURE.SUBSCRIBE_CALENDAR,
          },
        },
        {
          path: '/downloading',
          component: () => import('../pages/reorganize/downloading.vue'),
          meta: {
            keepAlive: true,
            requiresAuth: true,
            permission: 'manage',
            feature: PERMISSION_FEATURE.MANAGE_DOWNLOADING,
          },
        },
        {
          path: '/history',
          component: () => import('../pages/reorganize/history.vue'),
          meta: {
            keepAlive: true,
            requiresAuth: true,
            permission: 'manage',
            feature: PERMISSION_FEATURE.MANAGE_HISTORY,
            hideFooter: true,
          },
        },
        {
          path: '/filemanager',
          component: () => import('../pages/reorganize/filemanager.vue'),
          meta: {
            keepAlive: true,
            requiresAuth: true,
            permission: 'manage',
            feature: PERMISSION_FEATURE.MANAGE_FILEMANAGER,
            hideFooter: true,
          },
        },
        {
          path: '/strm',
          component: () => import('../pages/strm.vue'),
          meta: {
            keepAlive: true,
            requiresAuth: true,
            permission: 'manage',
          },
        },
        {
          path: '/toolbox',
          component: () => import('../pages/toolbox.vue'),
          meta: {
            keepAlive: true,
            requiresAuth: true,
            permission: 'admin',
          },
        },
        {
          path: '/site',
          component: () => import('../pages/site.vue'),
          meta: {
            keepAlive: true,
            requiresAuth: true,
            permission: 'manage',
            feature: PERMISSION_FEATURE.MANAGE_SITE,
          },
        },
        {
          path: '/profile',
          component: () => import('../pages/user/profile.vue'),
          meta: { keepAlive: true, requiresAuth: true },
        },
        {
          path: '/setting',
          component: () => import('../pages/setting.vue'),
          meta: { keepAlive: true, requiresAuth: true, permission: 'admin' },
        },
        {
          path: '/browse/:paths+',
          component: () => import('../pages/discover/browse.vue'),
          props: true,
          meta: {
            keepAlive: true,
            keepAliveByFullPath: true,
            requiresAuth: true,
            permission: 'discovery',
            feature: PERMISSION_FEATURE.DISCOVERY_EXPLORE,
          },
        },
        {
          path: '/credits/:paths+',
          component: () => import('../pages/discover/credits.vue'),
          props: true,
          meta: { requiresAuth: true },
        },
        {
          path: '/person',
          component: () => import('../pages/discover/person.vue'),
          props: true,
          meta: { requiresAuth: true },
        },
        {
          path: '/media',
          component: () => import('../pages/discover/media.vue'),
          meta: {
            requiresAuth: true,
            permission: 'discovery',
            feature: PERMISSION_FEATURE.DISCOVERY_EXPLORE,
          },
        },
      ],
    },
    {
      path: '/',
      component: () => import('../layouts/blank.vue'),
      children: [
        { path: 'login', component: () => import('../pages/login.vue') },
        { path: 'service-status', component: () => import('../pages/service-status.vue') },
        { path: '/:pathMatch(.*)*', component: () => import('../pages/[...all].vue') },
      ],
    },
  ],
})

function getRoutePermission(to: RouteLocationNormalized): PermissionProtectedItem {
  if (to.meta.permission) {
    return {
      permission: to.meta.permission as UserPermissionKey,
      feature: to.meta.feature as string | undefined,
    }
  }
  return {}
}

router.beforeEach(async (to, _from, next) => {
  setRequestNavigatingState(true)
  const authStore = useAuthStore()
  if (to.path !== '/login' && to.path !== '/service-status') {
    authStore.originalPath = to.fullPath
  }
  const isAuthenticated = authStore.token !== null
  if (to.meta.requiresAuth && !isAuthenticated) {
    setRequestNavigatingState(false)
    next('/login')
    return
  }
  if (to.meta.requiresAuth) {
    const routePermission = getRoutePermission(to)
    if (routePermission.permission || routePermission.feature) {
      const userStore = useUserStore()
      const allowed = hasItemPermission(
        routePermission,
        buildUserPermissionContext(userStore.superUser, userStore.permissions),
      )
      if (!allowed) {
        setRequestNavigatingState(false)
        next('/dashboard')
        return
      }
    }
  }
  next()
})

router.afterEach(() => {
  setTimeout(() => {
    setRequestNavigatingState(false)
  }, 100)
})

export default router

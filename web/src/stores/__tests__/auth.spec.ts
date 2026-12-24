import { useAuthStore } from '@/stores/auth'
import { useUserStore } from '@/stores/user'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

describe('auth store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  afterEach(() => {
    delete window.MoviePilotNative
    vi.unstubAllGlobals()
  })

  it('starts with the unauthenticated state and matching getters', () => {
    const authStore = useAuthStore()

    expect(authStore.$state).toEqual({ token: null, remember: false, originalPath: null })
    expect(authStore.getToken).toBeNull()
    expect(authStore.getRemember).toBe(false)
    expect(authStore.getOriginalPath).toBeNull()
  })

  it('logs in and updates independent authentication fields', () => {
    const authStore = useAuthStore()

    authStore.setOriginalPath('/recommend')
    authStore.login({ token: 'test-token', remember: true, originalPath: '/ignored' })

    expect(authStore.token).toBe('test-token')
    expect(authStore.remember).toBe(true)
    expect(authStore.originalPath).toBe('/recommend')

    authStore.setRemember(false)
    authStore.clearToken()
    expect(authStore.getRemember).toBe(false)
    expect(authStore.getToken).toBeNull()
  })

  it.each(['logout', 'resetSession'] as const)('%s 清理全部账号会话状态', action => {
    const authStore = useAuthStore()
    const userStore = useUserStore()

    authStore.login({ token: 'test-token', remember: true })
    authStore.setOriginalPath('/strm')
    userStore.loginUser({
      avatar: '/avatar.png',
      level: 3,
      permissions: { admin: true, discovery: true },
      superUser: true,
      userID: 42,
      userName: 'previous-user',
    })

    authStore[action]()

    expect(authStore.token).toBeNull()
    expect(authStore.originalPath).toBeNull()
    expect(authStore.remember).toBe(true)
    expect(userStore.$state).toEqual({
      avatar: '',
      level: 1,
      permissions: expect.objectContaining({ admin: false }),
      superUser: false,
      userID: -1,
      userName: '',
    })
  })

  it('resetSession 不触发登出请求，主动 logout 调用 /api/v1/login/logout 并吊销当前 Token', () => {
    const fetch = vi.fn().mockResolvedValue({ ok: true })
    vi.stubGlobal('fetch', fetch)
    const authStore = useAuthStore()
    authStore.login({ token: 'before-restart', remember: true })

    authStore.resetSession()
    expect(authStore.token).toBeNull()
    expect(fetch).not.toHaveBeenCalled()

    authStore.login({ token: 'after-restart', remember: true })
    authStore.logout()

    expect(fetch).toHaveBeenCalledTimes(1)
    expect(fetch).toHaveBeenCalledWith(
      '/api/v1/login/logout',
      expect.objectContaining({
        method: 'POST',
        credentials: 'same-origin',
        headers: { Authorization: 'Bearer after-restart' },
      }),
    )
    expect(authStore.token).toBeNull()
  })

  it('原生组件退出通知在清空主登录之前同步发出，消息没有认证载荷', () => {
    const authStore = useAuthStore()
    authStore.setToken('web-main-token')
    window.MoviePilotNative = { transportVersion: 1, widgetsVersion: 1, postMessage: vi.fn() }
    const listener = vi.fn((event: Event) => {
      expect(authStore.token).toBe('web-main-token')
      expect(event).not.toBeInstanceOf(CustomEvent)
    })
    window.addEventListener('moviepilot:widget-logout', listener)
    try {
      authStore.logout()
      expect(listener).toHaveBeenCalledOnce()
      expect(authStore.token).toBeNull()
    } finally {
      window.removeEventListener('moviepilot:widget-logout', listener)
      delete window.MoviePilotNative
    }
  })
})

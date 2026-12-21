import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it } from 'vitest'
import { getNavMenus } from '@/router/i18n-menu'
import { useGlobalSettingsStore } from '@/stores/global'
import { isStrmEnabled } from '../strmFeature'

describe('strmFeature & menu gating', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('defaults to enabled and reacts to globalSettingsStore ENABLE_STRM', () => {
    const store = useGlobalSettingsStore()
    expect(isStrmEnabled()).toBe(true)

    store.setData({ ENABLE_STRM: false })
    expect(isStrmEnabled()).toBe(false)

    store.setData({ ENABLE_STRM: '0' })
    expect(isStrmEnabled()).toBe(false)

    store.setData({ ENABLE_STRM: true })
    expect(isStrmEnabled()).toBe(true)
  })

  it('omits /strm route from nav menus when enableStrm is false', () => {
    const t = (key: string) => key
    const full = getNavMenus(t as never, { enableStrm: true })
    const localOnly = getNavMenus(t as never, { enableStrm: false })

    expect(full.some(item => item.to === '/strm')).toBe(true)
    expect(localOnly.some(item => item.to === '/strm')).toBe(false)
    expect(localOnly.length).toBe(full.length - 1)
  })
})

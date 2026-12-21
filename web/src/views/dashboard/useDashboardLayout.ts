import api from '@/api'
import { isStrmEnabled, STRM_DASHBOARD_WIDGET_IDS } from '@/utils/strmFeature'
import {
  createDefaultDashboardConfig,
  DASHBOARD_CONFIG_REMOTE_KEY,
  DASHBOARD_CONFIG_STORAGE_KEY,
  DASHBOARD_PRESETS,
  DASHBOARD_ROWS,
  DASHBOARD_WIDGETS,
  normalizeDashboardConfig,
  type AdaptiveDashboardConfig,
  type DashboardPresetId,
  type DashboardRowId,
  type DashboardWidgetId,
} from './dashboardGridConfig'

export function loadLocalDashboardConfig(): AdaptiveDashboardConfig {
  try {
    const raw = localStorage.getItem(DASHBOARD_CONFIG_STORAGE_KEY)
    if (!raw) return createDefaultDashboardConfig('balanced')
    return normalizeDashboardConfig(JSON.parse(raw))
  } catch {
    return createDefaultDashboardConfig('balanced')
  }
}

export function rowGridStyle(kind: string, cards: DashboardWidgetId[]): Record<string, string> {
  if (kind === 'full' || cards.length <= 1) return { '--ym-row-cols': 'minmax(0, 1fr)' }
  if (kind === 'quad') return { '--ym-row-cols': `repeat(${Math.min(4, cards.length)}, minmax(0, 1fr))` }
  if (kind === 'stage' && cards.length === 2) {
    const firstWide = cards[0] === 'mediaRecommend'
    return {
      '--ym-row-cols': firstWide ? 'minmax(0, 8fr) minmax(0, 4fr)' : 'minmax(0, 4fr) minmax(0, 8fr)',
    }
  }
  return { '--ym-row-cols': `repeat(${Math.min(3, cards.length)}, minmax(0, 1fr))` }
}

export function useDashboardLayout() {
  const strmEnabled = computed(() => isStrmEnabled())
  const config = ref<AdaptiveDashboardConfig>(loadLocalDashboardConfig())
  const isSorting = ref(false)
  const configDialogOpen = ref(false)
  const confirmingReset = ref(false)

  const dragRowId = ref<DashboardRowId | null>(null)
  const dragOverRowId = ref<DashboardRowId | null>(null)
  const dragCard = ref<{ rowId: DashboardRowId; cardId: DashboardWidgetId } | null>(null)
  const dragOverCard = ref<DashboardWidgetId | null>(null)

  let remoteSaveTimer: ReturnType<typeof setTimeout> | null = null
  let resetConfirmTimer: ReturnType<typeof setTimeout> | null = null

  const visibleRows = computed(() =>
    config.value.rowOrder
      .map(rowId => {
        const meta = DASHBOARD_ROWS[rowId]
        const cards = (config.value.rowCardOrder[rowId] ?? meta.defaultCards).filter(
          cid => config.value.enabled[cid] && (strmEnabled.value || !STRM_DASHBOARD_WIDGET_IDS.has(cid)),
        )
        return { meta, cards }
      })
      .filter(entry => entry.cards.length > 0),
  )

  const widgetGroups = computed(() => {
    const order: string[] = []
    const map = new Map<string, typeof DASHBOARD_WIDGETS>()
    for (const item of DASHBOARD_WIDGETS) {
      if (!strmEnabled.value && STRM_DASHBOARD_WIDGET_IDS.has(item.id)) continue
      if (!map.has(item.group)) {
        order.push(item.group)
        map.set(item.group, [])
      }
      map.get(item.group)!.push(item)
    }
    return order.map(group => ({ group, items: map.get(group)! }))
  })

  function persistConfig(next: AdaptiveDashboardConfig) {
    try {
      localStorage.setItem(DASHBOARD_CONFIG_STORAGE_KEY, JSON.stringify(next))
    } catch {
      // Ignore localStorage quota errors.
    }
    if (remoteSaveTimer) clearTimeout(remoteSaveTimer)
    remoteSaveTimer = setTimeout(() => {
      void api.post(`user/config/${DASHBOARD_CONFIG_REMOTE_KEY}`, next, { feedback: 'silent' }).catch(() => {})
    }, 450)
  }

  async function hydrateRemoteConfig() {
    try {
      const res = await api.get<{ value?: unknown }>(`user/config/${DASHBOARD_CONFIG_REMOTE_KEY}`, {
        feedback: 'silent',
      })
      if (res && res.value && typeof res.value === 'object') {
        config.value = normalizeDashboardConfig(res.value)
        try {
          localStorage.setItem(DASHBOARD_CONFIG_STORAGE_KEY, JSON.stringify(config.value))
        } catch {
          // Ignore storage errors.
        }
      }
    } catch {
      // Keep local snapshot if backend has no saved config yet.
    }
  }

  function toggleWidget(id: DashboardWidgetId) {
    config.value = {
      ...config.value,
      enabled: { ...config.value.enabled, [id]: !config.value.enabled[id] },
    }
    persistConfig(config.value)
  }

  function applyPreset(presetId: DashboardPresetId) {
    const preset = DASHBOARD_PRESETS.find(p => p.id === presetId) ?? DASHBOARD_PRESETS[0]
    config.value = {
      ...config.value,
      preset: preset.id,
      rowOrder: [...preset.rowOrder],
    }
    persistConfig(config.value)
  }

  function resetDefault() {
    if (!confirmingReset.value) {
      confirmingReset.value = true
      if (resetConfirmTimer) clearTimeout(resetConfirmTimer)
      resetConfirmTimer = setTimeout(() => {
        confirmingReset.value = false
      }, 3500)
      return
    }
    confirmingReset.value = false
    if (resetConfirmTimer) {
      clearTimeout(resetConfirmTimer)
      resetConfirmTimer = null
    }
    config.value = createDefaultDashboardConfig('balanced')
    persistConfig(config.value)
  }

  function moveRowOrder(fromId: DashboardRowId, toId: DashboardRowId) {
    if (fromId === toId) return
    const arr = [...config.value.rowOrder]
    const fromIdx = arr.indexOf(fromId)
    const toIdx = arr.indexOf(toId)
    if (fromIdx < 0 || toIdx < 0) return
    const [moved] = arr.splice(fromIdx, 1)
    arr.splice(toIdx, 0, moved)
    config.value = { ...config.value, rowOrder: arr }
    persistConfig(config.value)
  }

  function stepVisibleRow(rowId: DashboardRowId, delta: -1 | 1) {
    const visibleIds = visibleRows.value.map(r => r.meta.id)
    const pos = visibleIds.indexOf(rowId)
    const targetPos = pos + delta
    if (pos < 0 || targetPos < 0 || targetPos >= visibleIds.length) return
    moveRowOrder(rowId, visibleIds[targetPos])
  }

  function swapRowCards(rowId: DashboardRowId, fromCard: DashboardWidgetId, toCard: DashboardWidgetId) {
    if (fromCard === toCard) return
    const list = [...(config.value.rowCardOrder[rowId] ?? DASHBOARD_ROWS[rowId].defaultCards)]
    const i1 = list.indexOf(fromCard)
    const i2 = list.indexOf(toCard)
    if (i1 < 0 || i2 < 0) return
    ;[list[i1], list[i2]] = [list[i2], list[i1]]
    config.value = {
      ...config.value,
      rowCardOrder: { ...config.value.rowCardOrder, [rowId]: list },
    }
    persistConfig(config.value)
  }

  function stepRowCard(rowId: DashboardRowId, cardId: DashboardWidgetId, delta: -1 | 1) {
    const row = visibleRows.value.find(r => r.meta.id === rowId)
    if (!row) return
    const pos = row.cards.indexOf(cardId)
    const targetPos = pos + delta
    if (pos < 0 || targetPos < 0 || targetPos >= row.cards.length) return
    swapRowCards(rowId, cardId, row.cards[targetPos])
  }

  function onRowDragStart(rowId: DashboardRowId, e: DragEvent) {
    if (dragCard.value) return
    dragRowId.value = rowId
    if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move'
  }

  function onRowDrop(targetRowId: DashboardRowId) {
    if (dragRowId.value && dragRowId.value !== targetRowId) {
      moveRowOrder(dragRowId.value, targetRowId)
    }
    dragRowId.value = null
    dragOverRowId.value = null
  }

  function onCardDragStart(rowId: DashboardRowId, cardId: DashboardWidgetId, e: DragEvent) {
    e.stopPropagation()
    dragCard.value = { rowId, cardId }
    if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move'
  }

  function onCardDrop(rowId: DashboardRowId, targetCardId: DashboardWidgetId, e: DragEvent) {
    if (!dragCard.value || dragCard.value.rowId !== rowId || dragCard.value.cardId === targetCardId) return
    e.preventDefault()
    e.stopPropagation()
    swapRowCards(rowId, dragCard.value.cardId, targetCardId)
    dragCard.value = null
    dragOverCard.value = null
  }

  function clearDragState() {
    dragRowId.value = null
    dragOverRowId.value = null
    dragCard.value = null
    dragOverCard.value = null
  }

  function disposeTimers() {
    if (remoteSaveTimer) clearTimeout(remoteSaveTimer)
    if (resetConfirmTimer) clearTimeout(resetConfirmTimer)
  }

  return {
    strmEnabled,
    config,
    isSorting,
    configDialogOpen,
    confirmingReset,
    dragRowId,
    dragOverRowId,
    dragCard,
    dragOverCard,
    visibleRows,
    widgetGroups,
    hydrateRemoteConfig,
    toggleWidget,
    applyPreset,
    resetDefault,
    stepVisibleRow,
    stepRowCard,
    onRowDragStart,
    onRowDrop,
    onCardDragStart,
    onCardDrop,
    clearDragState,
    disposeTimers,
  }
}

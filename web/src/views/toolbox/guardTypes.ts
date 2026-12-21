export interface SubscribeGuardConfig {
  enabled: boolean
  idle_days: number
  stall_hours: number
  pause_before_air: boolean
  resume_before_air_days: number
  pause_air_gap: boolean
  air_gap_days: number
  download_pending: boolean
  completion_guard: boolean
  observe_days: number
  auto_correct_completed: boolean
  recheck_hours: number
  auto_delete_stalled: boolean
  delete_stalled_files: boolean
  min_progress_delta: number
  debounce_missing_cycles: number
  blacklist_days: number
  tracker_error_keywords: string[]
  exclude_tags: string[]
  auto_create_wash: boolean
  auto_wash_scope: 'all' | 'tv' | 'movie'
  promote_full_season: boolean
  movie_wash_max_days: number
  season_wash_max_days: number
  episode_wash_max_days: number
}

export interface GuardActionItem {
  sub_id?: string
  label: string
  action: string
  status: 'ok' | 'skip' | 'error'
  badge: string
  detail: string
  planned?: boolean
}

export interface GuardRunSummary {
  time: string
  dry_run: boolean
  summary: string
  checked: number
  paused: number
  resumed: number
  pending: number
  re_searched: number
  deleted: number
  blacklisted: number
  promoted: number
  wash_created: number
  wash_closed: number
  resurrected: number
  items: GuardActionItem[]
}

export interface GuardWatchItem {
  id: string
  sub_id?: string
  kind: 'paused' | 'pending' | 'wash' | 'blacklist'
  category: string
  title: string
  subtitle: string
  badge: string
  badge_tone: 'warning' | 'primary' | 'success' | 'danger'
  reason: string
  action_key: 'resume' | 'release_pending' | 'complete_now' | 'end_wash' | 'remove_blacklist'
  action_text: string
}

export interface GuardBlacklistedTorrent {
  key: string
  hash?: string
  title: string
  sub_id?: string
  site?: string
  reason: string
  created_at: number
  expires_at: number
}

export interface GuardStatusStats {
  active_total: number
  active_tv: number
  active_movie: number
  paused_total: number
  paused_pre_air: number
  paused_air_gap: number
  paused_idle: number
  pending_total: number
  pending_observe: number
  pending_download: number
  wash_active: number
  blacklist_total: number
  snapshots_total: number
}

export interface GuardStatusResponse {
  version: string
  config: SubscribeGuardConfig
  stats: GuardStatusStats
  watchlist: GuardWatchItem[]
  blacklist: GuardBlacklistedTorrent[]
  last_run: GuardRunSummary
}

export const DEFAULT_SUBSCRIBE_GUARD_CONFIG: SubscribeGuardConfig = {
  enabled: true,
  idle_days: 45,
  stall_hours: 12,
  pause_before_air: true,
  resume_before_air_days: 1,
  pause_air_gap: true,
  air_gap_days: 14,
  download_pending: true,
  completion_guard: true,
  observe_days: 3,
  auto_correct_completed: true,
  recheck_hours: 24,
  auto_delete_stalled: false,
  delete_stalled_files: false,
  min_progress_delta: 2,
  debounce_missing_cycles: 1,
  blacklist_days: 7,
  tracker_error_keywords: ['unregistered', 'not exist', 'torrent deleted', 'banned'],
  exclude_tags: ['H&R', 'HR', '保种', 'keep'],
  auto_create_wash: false,
  auto_wash_scope: 'all',
  promote_full_season: true,
  movie_wash_max_days: 14,
  season_wash_max_days: 30,
  episode_wash_max_days: 21,
}

export const DEFAULT_SUBSCRIBE_GUARD_STATUS: GuardStatusResponse = {
  version: '2.0',
  config: { ...DEFAULT_SUBSCRIBE_GUARD_CONFIG },
  stats: {
    active_total: 0,
    active_tv: 0,
    active_movie: 0,
    paused_total: 0,
    paused_pre_air: 0,
    paused_air_gap: 0,
    paused_idle: 0,
    pending_total: 0,
    pending_observe: 0,
    pending_download: 0,
    wash_active: 0,
    blacklist_total: 0,
    snapshots_total: 0,
  },
  watchlist: [],
  blacklist: [],
  last_run: {
    time: '',
    dry_run: false,
    summary: '',
    checked: 0,
    paused: 0,
    resumed: 0,
    pending: 0,
    re_searched: 0,
    deleted: 0,
    blacklisted: 0,
    promoted: 0,
    wash_created: 0,
    wash_closed: 0,
    resurrected: 0,
    items: [],
  },
}

export type ToolboxDialogKind =
  | null
  | 'qb_clean'
  | 'tracker_replace'
  | 'linked_delete'
  | 'subscribe_guard'

export interface AutoCleanPolicy {
  enabled: boolean
  mponly: boolean
  skip_paused: boolean
  require_transferred: boolean
  exclude_tags: string[]
  exclude_domains: string[]
  max_delete_per_run: number
  after_complete_minutes: number
  min_seeding_hours: number
  min_ratio: number
  hr_enabled: boolean
  hr_auto_tag: boolean
  hr_tag: string
  hr_tags: string[]
  default_hr_hours: number
  hr_buffer_hours: number
  default_hr_ratio: number
  hr_mode: 'any' | 'all'
  hr_unknown_site_policy: 'default_rule' | 'never_delete'
  hr_site_rules: string
  site_tag_enabled: boolean
  site_tag_prefix: string
  base_tag: string
  add_media_tag: boolean
  set_category: boolean
  clean_unused_tags: boolean
  hr_detail_verify_enabled: boolean
  hr_detail_verify_domains: string[]
  hr_site_verify_before_clean: boolean
  delete_files: boolean
  dry_run: boolean
}

export interface CleanItemSummary {
  hash: string
  name: string
  site?: string
  is_hr?: boolean
  reason: string
}

export interface AutoCleanReport {
  scanned: number
  skipped_hr: number
  skipped_untransferred?: number
  site_blocked?: number
  site_tags_added?: number
  hr_tags_added?: number
  unused_tags_removed?: number
  unused_tags?: string[]
  warnings?: string[]
  candidates?: string[]
  normal_candidates?: CleanItemSummary[]
  hr_released?: CleanItemSummary[]
  hr_protected?: CleanItemSummary[]
  deleted: number
  dry_run: boolean
  summary?: string
}

export interface SiteDirectoryEntry {
  id: string
  name: string
  domain: string
  url: string
  kind: string
  is_nexusphp: boolean
  hr_hours: number
  min_ratio: number
  has_cookie: boolean
  is_active: boolean
}

export interface ButlerWatchItem {
  hash: string
  name: string
  site: string
  source: string
  rule: string
  progress_text: string
  seeding_seconds?: number
  required_seconds?: number
  remaining_seconds?: number
  progress_pct: number
  ratio_text: string
  status_key: 'seeding' | 'site_block' | 'ready' | 'error' | 'downloading' | 'exempt' | 'disabled'
  status_label: string
  status_color: string
  reason: string
}

export interface ButlerCleanHistoryEntry {
  time: string
  hash?: string
  name: string
  site: string
  is_hr: boolean
  reason: string
}

export interface ButlerLastRun {
  time: string
  dry_run: boolean
  scanned: number
  deleted: number
  hr_protected: number
  hr_released: number
  site_blocked: number
  site_tags_added: number
  hr_tags_added: number
  unused_tags_removed: number
  summary: string
}

export interface ButlerStats {
  protected_total: number
  seeding_count: number
  site_blocked_count: number
  ready_count: number
  error_count: number
  recent_cleaned_count: number
  verify_site_count: number
  last_unused_tags_removed: number
}

export interface ButlerStatusResponse {
  version: string
  policy: AutoCleanPolicy
  warnings: string[]
  last_run: ButlerLastRun
  watchlist: {
    total: number
    items: ButlerWatchItem[]
  }
  clean_history: ButlerCleanHistoryEntry[]
  stats: ButlerStats
  sites: SiteDirectoryEntry[]
  qb_connected: boolean
}

export interface HRRuleRow {
  _id: string
  pattern: string
  duration: number
  unit: 'h' | 'd' | 'm'
  ratio: number
  mode: 'time' | 'or' | 'and'
}

export interface SubscribeGuardConfig {
  enabled: boolean
  idle_days: number
  stall_hours: number
}

export interface LinkedDeleteConfig {
  delay_seconds: number
  webhook_secret: string
  secret_configured: boolean
}

export interface SchedulerJobInfo {
  id: string
  name: string
  provider: string
  status: string
  next_run?: string
  last_run?: string
  last_err?: string
}

export interface SiteSignInItem {
  site: string
  status?: 'ok' | 'no_page' | 'ignored' | 'skipped' | 'failed'
  ok: boolean
  skipped?: boolean
  ignored?: boolean
  message: string
}

export interface ToolResultItem {
  key: string
  label: string
  status: 'ok' | 'skip' | 'error'
  badge: string
  detail: string
  ignorable?: boolean
  ignored?: boolean
}

export interface ToolResultRecord {
  toolId: string
  title: string
  summary: string
  shortSummary: string
  time: string
  level: 'success' | 'info' | 'warning' | 'error'
  items: ToolResultItem[]
  rerunLabel?: string
  hintText?: string
}

export const DEFAULT_AUTO_CLEAN_POLICY: AutoCleanPolicy = {
  enabled: false,
  mponly: true,
  skip_paused: true,
  require_transferred: true,
  exclude_tags: ['keep', '保种', '保留'],
  exclude_domains: [],
  max_delete_per_run: 50,
  after_complete_minutes: 30,
  min_seeding_hours: 0,
  min_ratio: 0,
  hr_enabled: true,
  hr_auto_tag: true,
  hr_tag: 'HR',
  hr_tags: ['H&R', 'HR'],
  default_hr_hours: 168,
  hr_buffer_hours: 6,
  default_hr_ratio: 0,
  hr_mode: 'any',
  hr_unknown_site_policy: 'default_rule',
  hr_site_rules: '',
  site_tag_enabled: false,
  site_tag_prefix: '',
  base_tag: 'YOMUSE',
  add_media_tag: true,
  set_category: true,
  clean_unused_tags: false,
  hr_detail_verify_enabled: false,
  hr_detail_verify_domains: [],
  hr_site_verify_before_clean: false,
  delete_files: false,
  dry_run: true,
}

export const DEFAULT_SUBSCRIBE_GUARD_CONFIG: SubscribeGuardConfig = {
  enabled: true,
  idle_days: 45,
  stall_hours: 12,
}

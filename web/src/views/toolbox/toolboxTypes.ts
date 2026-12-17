export type ToolboxDialogKind =
  | null
  | 'qb_clean'
  | 'download_tag'
  | 'tracker_replace'
  | 'linked_delete'
  | 'subscribe_guard'

export interface AutoCleanPolicy {
  enabled: boolean
  mponly: boolean
  skip_paused: boolean
  require_transferred: boolean
  exclude_tags: string[]
  max_delete_per_run: number
  after_complete_minutes: number
  min_seeding_hours: number
  min_ratio: number
  hr_tag: string
  default_hr_hours: number
  default_hr_ratio: number
  hr_mode: 'any' | 'all'
  delete_files: boolean
  dry_run: boolean
}

export interface CleanItemSummary {
  hash: string
  name: string
  reason: string
}

export interface AutoCleanReport {
  scanned: number
  skipped_hr: number
  skipped_untransferred?: number
  candidates?: string[]
  normal_candidates?: CleanItemSummary[]
  hr_released?: CleanItemSummary[]
  hr_protected?: CleanItemSummary[]
  deleted: number
  dry_run: boolean
}

export interface DownloadSiteTagConfig {
  enabled: boolean
  base_tag: string
  add_site_tag: boolean
  add_media_tag: boolean
  add_hr_tag: boolean
  hr_tag: string
  set_category: boolean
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
  exclude_tags: ['keep', '保种'],
  max_delete_per_run: 10,
  after_complete_minutes: 30,
  min_seeding_hours: 0,
  min_ratio: 0,
  hr_tag: 'HR',
  default_hr_hours: 72,
  default_hr_ratio: 1.0,
  hr_mode: 'any',
  delete_files: false,
  dry_run: true,
}

export const DEFAULT_DOWNLOAD_TAG_CONFIG: DownloadSiteTagConfig = {
  enabled: true,
  base_tag: 'YoMuse',
  add_site_tag: true,
  add_media_tag: true,
  add_hr_tag: true,
  hr_tag: 'HR',
  set_category: true,
}

export const DEFAULT_SUBSCRIBE_GUARD_CONFIG: SubscribeGuardConfig = {
  enabled: true,
  idle_days: 45,
  stall_hours: 12,
}

export interface StrmRule {
  id: string
  account_id: string
  name: string
  remote_dir: string
  remote_path: string
  output_dir: string
  sync_subtitles: boolean
  sync_nfo: boolean
  linked_delete: boolean
  enabled: boolean
  last_run_at?: number
}

export interface CloudAccount {
  id: string
  provider: string
  name: string
  root: string
  drive: string
  allow_proxy: boolean
  disabled: boolean
}

export interface CloudEntry {
  id: string
  name: string
  dir: boolean
  size: number
  modified?: string
  pickcode?: string
}

export interface LinkedDeleteItem {
  id: string
  name: string
  dest_path: string
  status: string
  error_msg?: string
}

export interface StrmJobStatus {
  id?: string
  rule_id?: string
  active: boolean
  mode: string
  target: string
  progress: number
  scanned_dirs?: number
  scanned_files?: number
  created: number
  updated?: number
  skipped: number
  failed: number
}

export interface StrmJobRecord {
  id: string
  rule_id: string
  account_id: string
  mode: string
  dry_run: boolean
  status: string
  scanned_dirs: number
  scanned_files: number
  created: number
  updated: number
  skipped: number
  subtitles: number
  errors: number
  message: string
  started_at: number
  finished_at: number
}

export interface StrmLogEntry {
  seq: number
  time: number
  level: 'info' | 'success' | 'warn' | 'error'
  job_id?: string
  rule_id?: string
  rule_name?: string
  message: string
}

export interface StrmActivityEvent {
  id: number
  source_key?: string
  kind: 'generation' | 'playback' | 'direct' | 'maintenance' | string
  event?: string
  outcome: string
  time: number
  account_id?: string
  account_name?: string
  rule_id?: string
  rule_name?: string
  job_id?: string
  media_id?: string
  name?: string
  path?: string
  http_status?: number
  millis?: number
  cache_hit?: boolean
  client_ip?: string
  user_agent?: string
  message?: string
  request_count?: number
  cache_hits?: number
  resolve_count?: number
}

export interface StrmActivityCounts {
  total: number
  generation: number
  playback: number
  maintenance: number
  issues: number
}

export interface StrmLogsResponse {
  logs?: StrmLogEntry[]
  jobs?: StrmJobRecord[]
  activities?: StrmActivityEvent[]
  activity_total?: number
  has_more?: boolean
  activity_counts?: StrmActivityCounts
  running_job_id?: string
}

export interface StrmOverviewResponse {
  base_url?: string
  rules?: StrmRule[]
  rule_counts?: Record<string, number>
  accounts?: CloudAccount[]
  linked_delete?: LinkedDeleteItem[]
  linked_delete_pending?: number
  total_strm?: number
  strm_total?: number
  cache?: { hits?: number; misses?: number }
  jobs?: StrmJobRecord[]
  job?: StrmJobStatus
  activity_counts?: StrmActivityCounts
}

export interface StrmGenerateResponse {
  active?: boolean
  mode?: string
  target?: string
  progress?: number
  created?: number
  skipped?: number
  failed?: number
  result?: {
    scanned_dirs?: number
    scanned_files?: number
    created?: number
    updated?: number
    skipped?: number
    subtitles?: number
    errors?: number
  }
}

export interface StrmRepairResponse {
  checked?: number
  missing?: number
  drifted?: number
  repaired?: number
}

export interface StrmMigrateResponse {
  scanned?: number
  matched?: number
  updated?: number
}

export interface AccountDiagResult {
  accountId: string
  accountName: string
  ok: boolean
  latencyMs: number
  entries: number
  error?: string
  raw: string
}

export interface MigrateMetricTile {
  label: string
  value: string | number
  tone?: 'primary' | 'success' | 'warning'
}

export interface MigrateResultSummary {
  title: string
  dryRun: boolean
  metrics: MigrateMetricTile[]
  warnings: string[]
  pendingSecrets?: string[]
  extraLines?: string[]
}

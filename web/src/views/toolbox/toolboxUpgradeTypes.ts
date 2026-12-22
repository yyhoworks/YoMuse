export interface DownloaderClientInfo {
  name: string
  type: 'qbittorrent' | 'transmission'
  host: string
  default: boolean
}

export interface TrackerReplaceRequestPayload {
  downloader: string
  orig_url?: string
  new_url?: string
  rules_text?: string
  dry_run: boolean
}

export interface TrackerReplaceItem {
  downloader: string
  downloader_type: 'qbittorrent' | 'transmission'
  hash: string
  name: string
  orig_url: string
  new_url: string
  status: 'preview' | 'updated' | 'failed'
  error?: string
}

export interface TrackerReplaceReport {
  scanned: number
  matched: number
  updated: number
  failed: number
  dry_run: boolean
  downloaders: string[]
  errors?: string[]
  items: TrackerReplaceItem[]
}

export interface LinkedPathMapping {
  emby_path: string
  local_path: string
}

export interface LocalLinkedDeleteConfig {
  enabled: boolean
  del_source: boolean
  link_downloader: boolean
  respect_hr: boolean
  anti_reorg: boolean
  notify: boolean
  delay_seconds: number
  path_mappings: LinkedPathMapping[]
  exclude_paths: string[]
}

export interface CloudLinkedDeleteConfig {
  enabled: boolean
  delay_seconds: number
  notify: boolean
}

export interface LinkedDeleteDualConfig {
  local: LocalLinkedDeleteConfig
  cloud: CloudLinkedDeleteConfig
}

export interface LinkedDeleteQueueItem {
  id: string
  media_id: string
  account_id: string
  remote_id: string
  name: string
  dest_path: string
  source: string
  status: 'pending' | 'processing' | 'trashed' | 'protected' | 'undone' | 'failed'
  error_msg?: string
  created_at: number
  execute_after: number
}

export interface LinkedDeleteRuleBrief {
  id: string
  name: string
  output_dir: string
  linked_delete: boolean
  enabled: boolean
}

export interface LinkedDeleteWorkbenchResponse {
  config: LinkedDeleteDualConfig
  strm_enabled: boolean
  webhook_secret_configured: boolean
  strm_rules: LinkedDeleteRuleBrief[]
  queue: LinkedDeleteQueueItem[]
  history: LinkedDeleteQueueItem[]
  downloaders: DownloaderClientInfo[]
  stats: {
    local_cleaned: number
    cloud_pending: number
    protected_count: number
    cloud_rules_enabled: number
    cloud_rules_total: number
  }
}

export interface AutoSignInConfig {
  enabled: boolean
  notify: boolean
  daily_cache: boolean
  use_proxy: boolean
  schedule_mode: 'random' | 'cron' | 'interval'
  cron: string
  interval_expr: string
  concurrency: number
  retry_keyword: string
  sign_sites: string[]
  login_sites: string[]
  site_adapters: Record<string, string>
}

export interface SignInSiteOption {
  id: string
  name: string
  domain: string
  is_active: boolean
  has_cred: boolean
  ignored: boolean
  adapter: string
  adapter_label: string
}

export interface SignInHistoryRecord {
  date: string
  time: string
  site_id: string
  site_name: string
  domain: string
  mode: 'signin' | 'login'
  adapter: string
  status: 'ok' | 'login_ok' | 'no_page' | 'cookie_expired' | 'failed' | 'skipped' | 'ignored'
  ok: boolean
  message: string
}

export interface SiteSignInStatusResponse {
  config: AutoSignInConfig
  sites: SignInSiteOption[]
  history: SignInHistoryRecord[]
  random_times: string[]
  next_run: string
  today_stats: {
    signed: number
    login_ok: number
    failed: number
    cookie_expired: number
    skipped: number
  }
}

export interface RemoteIdentifiersConfig {
  enabled: boolean
  cron: string
  filter_blank: boolean
  use_proxy: boolean
  retry_count: number
  file_urls: string
}

export interface RemoteIdentifierSourceResult {
  url: string
  name?: string
  count: number
  ok: boolean
  error?: string
  duration_ms: number
}

export interface RemoteIdentifiersStatus {
  last_sync_at: string
  last_error?: string
  source_count: number
  remote_count: number
  local_count: number
  cache_key: string
  sources: RemoteIdentifierSourceResult[]
}

export interface RemoteIdentifiersPreview {
  marker: string
  local_words: string[]
  remote_words: string[]
  cache_key: string
}

export interface RemoteIdentifiersResponse {
  config: RemoteIdentifiersConfig
  status: RemoteIdentifiersStatus
  preview: RemoteIdentifiersPreview
  recommended_urls: string[]
}

export const DEFAULT_LINKED_DELETE_WORKBENCH: LinkedDeleteWorkbenchResponse = {
  config: {
    local: {
      enabled: true,
      del_source: false,
      link_downloader: true,
      respect_hr: true,
      anti_reorg: true,
      notify: true,
      delay_seconds: 0,
      path_mappings: [],
      exclude_paths: [],
    },
    cloud: {
      enabled: true,
      delay_seconds: 600,
      notify: true,
    },
  },
  strm_enabled: true,
  webhook_secret_configured: false,
  strm_rules: [],
  queue: [],
  history: [],
  downloaders: [],
  stats: {
    local_cleaned: 0,
    cloud_pending: 0,
    protected_count: 0,
    cloud_rules_enabled: 0,
    cloud_rules_total: 0,
  },
}

export const DEFAULT_SITE_SIGNIN_STATUS: SiteSignInStatusResponse = {
  config: {
    enabled: true,
    notify: true,
    daily_cache: true,
    use_proxy: true,
    schedule_mode: 'random',
    cron: '30 8,20 * * *',
    interval_expr: '2.3/9-23',
    concurrency: 5,
    retry_keyword: '错误|失败|超时',
    sign_sites: ['all'],
    login_sites: [],
    site_adapters: {},
  },
  sites: [],
  history: [],
  random_times: [],
  next_run: '',
  today_stats: {
    signed: 0,
    login_ok: 0,
    failed: 0,
    cookie_expired: 0,
    skipped: 0,
  },
}

export const DEFAULT_REMOTE_IDENTIFIERS: RemoteIdentifiersResponse = {
  config: {
    enabled: true,
    cron: '30 4 * * *',
    filter_blank: true,
    use_proxy: true,
    retry_count: 3,
    file_urls: '',
  },
  status: {
    last_sync_at: '',
    source_count: 0,
    remote_count: 0,
    local_count: 0,
    cache_key: '',
    sources: [],
  },
  preview: {
    marker: '#========以下识别词由 RemoteIdentifiers 同步========#',
    local_words: [],
    remote_words: [],
    cache_key: '',
  },
  recommended_urls: [],
}

export interface ScriptDiffLine {
  kind: 'ctx' | 'add' | 'del'
  text: string
}

export interface ScriptInstallPreview {
  source_url: string
  resolved_url: string
  descriptor: {
    id: string
    name: string
    description: string
    version?: string
    author?: string
    category?: string
    update_url?: string
    events?: string[]
    webhook?: boolean
    permissions?: string[]
    has_view?: boolean
    has_run?: boolean
  }
  code: string
  sha256: string
  already_installed: boolean
  installed_version?: string
  installed_sha256?: string
  has_changes: boolean
  added_permissions: string[]
  removed_permissions: string[]
  escalated: boolean
  diff_lines?: ScriptDiffLine[]
}

export interface ScriptUpdateCheckItem {
  id: string
  name: string
  update_url: string
  installed_version: string
  remote_version: string
  has_update: boolean
  escalated: boolean
  added_permissions: string[]
  error?: string
}

export interface ScriptSourceFeed {
  url: string
  name: string
  count: number
  ok: boolean
  error?: string
}

export interface ScriptSourceItem {
  id: string
  name: string
  version: string
  author: string
  category: string
  description: string
  permissions: string[]
  url: string
  source_name?: string
  installed: boolean
  installed_version?: string
  has_update: boolean
}

export interface ScriptViewKPI {
  label: string
  value: string
  tone?: 'default' | 'primary' | 'success' | 'warning' | 'danger'
}

export interface ScriptViewRow {
  id: string
  cells: string[]
  badge?: { text: string; tone?: 'default' | 'primary' | 'success' | 'warning' | 'danger' }
}

export interface ScriptViewPayload {
  title?: string
  subtitle?: string
  notice?: string
  kpis: ScriptViewKPI[]
  table?: {
    searchable: boolean
    columns: string[]
    rows: ScriptViewRow[]
  }
  actions: Array<{
    id: string
    label: string
    tone?: 'default' | 'primary' | 'success' | 'warning' | 'danger'
    confirm?: string
  }>
  updated_at: string
}

export * from './guardTypes'
export * from './toolboxUpgradeTypes'

export type ToolboxDialogKind =
  | null
  | 'qb_clean'
  | 'tracker_replace'
  | 'linked_delete'
  | 'site_signin'
  | 'remote_identifiers'

export type ToolboxPresetId = 'full' | 'local' | 'lite'

export interface ToolboxFieldSchema {
  key: string
  label: string
  type: 'text' | 'password' | 'number' | 'switch' | 'select' | 'textarea'
  default?: unknown
  placeholder?: string
  hint?: string
  options?: string[]
}

export interface ScriptRunItemPayload {
  key: string
  label: string
  status: 'ok' | 'skip' | 'error'
  badge: string
  detail: string
}

export interface ScriptRunResultPayload {
  summary: string
  short_summary: string
  level: 'success' | 'info' | 'warning' | 'error'
  time: string
  duration_ms: number
  items: ScriptRunItemPayload[]
}

export interface ToolboxRegistryItem {
  id: string
  origin: 'builtin' | 'script'
  name: string
  meta: string
  description: string
  icon: string
  tone: string
  version?: string
  author?: string
  category?: string
  homepage?: string
  update_url?: string
  min_yomuse_version?: string
  job_id?: string
  schedule_cron?: string
  schedule_text: string
  has_schedule: boolean
  has_run?: boolean
  has_view?: boolean
  has_action?: boolean
  events?: string[]
  webhook?: boolean
  permissions?: string[]
  config_mode: 'custom' | 'schema' | 'none'
  requires_strm?: boolean
  schema?: ToolboxFieldSchema[]
  enabled: boolean
  visible: boolean
  running?: boolean
  load_error?: string
  job_status?: string
  next_run?: string
  last_run?: string
  last_err?: string
  last_result?: ScriptRunResultPayload
}

export interface ToolboxRegistryResponse {
  preset: string
  strm_enabled: boolean
  tools_dir?: string
  tools: ToolboxRegistryItem[]
}

export interface ScriptTemplateItem {
  id: string
  name: string
  category: string
  description: string
  code: string
  builtin?: boolean
  trigger?: string
  high_risk?: boolean
}

export interface ScriptDetailResponse {
  id: string
  code: string
  descriptor: ToolboxRegistryItem
  load_error?: string
  config: Record<string, unknown>
  configured_secret_keys: string[]
  webhook_token?: string
}

export interface ScriptWebhookResponsePayload {
  status: number
  headers?: Record<string, string>
  body: unknown
}

export interface SimulateScriptResponse {
  descriptor?: ToolboxRegistryItem
  result?: ScriptRunResultPayload
  webhook?: ScriptWebhookResponsePayload | null
}

export const DEFAULT_TOOLBOX_REGISTRY: ToolboxRegistryItem[] = [
  {
    id: 'qb_clean',
    origin: 'builtin',
    name: 'QB 任务管家',
    meta: 'qBittorrent · H&R 核验与安全清理',
    description: '三路 H&R 精准保护、单种详情页与站方状态页双重核验、非 H&R 自动快清、站点补标与孤儿空标签回收。',
    icon: 'mdi-broom',
    tone: 'sky',
    job_id: 'qb_auto_clean',
    schedule_text: '每 10 分钟巡检',
    has_schedule: true,
    config_mode: 'custom',
    enabled: true,
    visible: true,
  },
  {
    id: 'tracker_replace',
    origin: 'builtin',
    name: '批量替换 Tracker',
    meta: 'QB + TR 种子维护 · 替代 TrackerEditor',
    description: '支持 qBittorrent 与 Transmission 双下载器全量 Tracker 扫描（含暂停/离线/多 Tracker 种子），支持多行规则与模拟预览。',
    icon: 'mdi-swap-horizontal-circle-outline',
    tone: 'amber',
    schedule_text: '按需执行',
    has_schedule: false,
    config_mode: 'custom',
    enabled: true,
    visible: true,
  },
  {
    id: 'linked_delete',
    origin: 'builtin',
    name: 'Emby 联动删除',
    meta: '本地 + 网盘双轨 · 对齐 LinkedMediaDel',
    description: '共用 Emby Webhook 自动分流：本地轨支持路径映射、删源文件与 QB/TR 局部停种/全删（避让 H&R）；网盘轨支持延迟回收站与一键撤销。',
    icon: 'mdi-delete-restore',
    tone: 'rose',
    job_id: 'linked_delete_queue',
    schedule_text: '每 1 分钟巡检',
    has_schedule: true,
    config_mode: 'custom',
    enabled: true,
    visible: true,
  },
  {
    id: 'subscribe_guard',
    origin: 'builtin',
    name: '追剧保护助手',
    meta: '全生命周期守护 · 替代 SubscribeAssistantEnhanced',
    description: '上映与停播自动停启、卡死真删与坏种防重下、完结前观察与加更复活，以及全自动洗版收口。',
    icon: 'mdi-shield-check-outline',
    tone: 'emerald',
    job_id: 'subscribe_guards',
    schedule_text: '每 30 分钟',
    has_schedule: true,
    config_mode: 'custom',
    enabled: true,
    visible: true,
  },
  {
    id: 'site_signin',
    origin: 'builtin',
    name: '站点自动签到',
    meta: '签到 + 模拟登录保号 · 对齐 AutoSignIn',
    description: '纯轻量 HTTP 多协议签到与模拟登录保号，支持站点分选、Cookie 失效精判、随机/Cron/时段调度、当日缓存与 14 天历史明细。',
    icon: 'mdi-calendar-check-outline',
    tone: 'sky',
    job_id: 'site_signin',
    schedule_text: '随机 / Cron',
    has_schedule: true,
    config_mode: 'custom',
    enabled: true,
    visible: true,
  },
  {
    id: 'remote_identifiers',
    origin: 'builtin',
    name: '远程识别词同步',
    meta: '分区覆盖 + WASM 热加载 · 对齐 RemoteIdentifiers',
    description: '支持 TXT、JSON 索引与 Etherpad 远端词表，按分隔线保留本地手写词并整段刷新远端词，同步后秒级热加载到 Rust WASM 识别核。',
    icon: 'mdi-cloud-sync-outline',
    tone: 'slate',
    job_id: 'remote_identifiers',
    schedule_text: '按 Cron 同步',
    has_schedule: true,
    config_mode: 'custom',
    enabled: true,
    visible: true,
  },
]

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

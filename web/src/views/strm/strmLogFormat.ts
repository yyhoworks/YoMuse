import type { StrmJobRecord, StrmLogEntry } from './strmTypes'

export function formatTime(ms: number): string {
  return ms ? new Date(ms).toLocaleTimeString('zh-CN', { hour12: false }) : '--:--:--'
}

export function formatDateTime(ms: number): string {
  if (!ms) return '-'
  return new Date(ms).toLocaleString('zh-CN', {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  })
}

export function formatDuration(job: StrmJobRecord): string {
  if (!job.started_at) return '-'
  const end = job.finished_at > 0 ? job.finished_at : Math.floor(Date.now() / 1000)
  const diff = Math.max(0, end - job.started_at)
  return diff < 60 ? `${diff}s` : `${Math.floor(diff / 60)}m ${diff % 60}s`
}

export function isIssueOutcome(outcome: string): boolean {
  return outcome === 'failed' || outcome === 'partial' || outcome === 'partial_failed'
}

export function outcomeMeta(outcome: string): { label: string; cls: string } {
  switch (outcome) {
    case 'created': return { label: '新增', cls: 'is-ok' }
    case 'updated': return { label: '更新', cls: 'is-primary' }
    case 'completed': return { label: '完成', cls: 'is-ok' }
    case 'redirected': return { label: '302 直连', cls: 'is-ok' }
    case 'proxied': return { label: '中转', cls: 'is-primary' }
    case 'metadata': return { label: '预检', cls: 'is-muted' }
    case 'skipped': return { label: '跳过', cls: 'is-muted' }
    case 'preview': return { label: '预览', cls: 'is-primary' }
    case 'deleted': return { label: '已删除', cls: 'is-warn' }
    case 'partial':
    case 'partial_failed': return { label: '部分失败', cls: 'is-warn' }
    case 'cancelled': return { label: '已取消', cls: 'is-muted' }
    case 'failed': return { label: '失败', cls: 'is-err' }
    case 'running': return { label: '运行中', cls: 'is-primary' }
    default: return { label: outcome || '-', cls: 'is-muted' }
  }
}

export function modeText(job: StrmJobRecord): string {
  if (job.dry_run) return '试运行'
  if (job.mode === 'full') return '全量'
  if (job.mode === 'incremental') return '增量'
  if (job.mode === 'dir') return '定向目录'
  return job.mode || '-'
}

export function levelTag(level: StrmLogEntry['level']): string {
  return level === 'success' ? 'OK' : level === 'warn' ? 'WARN' : level === 'error' ? 'ERR' : 'INFO'
}

export function isHexId(val?: string): boolean {
  return Boolean(val && /^[a-f0-9]{16,}$/i.test(val))
}

export function formatRuleTitle(ruleNameMap: Map<string, string>, ruleId?: string, explicitName?: string): string {
  if (explicitName) return explicitName
  if (ruleId && ruleNameMap.has(ruleId)) return ruleNameMap.get(ruleId)!
  if (isHexId(ruleId)) return '已归档规则'
  return ruleId || '未命名规则'
}

export function formatAccountTitle(accountNameMap: Map<string, string>, accountId?: string, explicitName?: string): string {
  if (explicitName) return explicitName
  if (accountId && accountNameMap.has(accountId)) return accountNameMap.get(accountId)!
  if (isHexId(accountId)) return '历史网盘'
  return accountId || '历史任务'
}

export function formatScanSummary(job: StrmJobRecord): string {
  if (job.scanned_dirs > 0) return `扫描 ${job.scanned_dirs} 目录 · ${job.scanned_files} 文件`
  if (job.scanned_files > 0) return `扫描 ${job.scanned_files} 个文件`
  return '扫描完成'
}

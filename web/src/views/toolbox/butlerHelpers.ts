import { DEFAULT_AUTO_CLEAN_POLICY, type AutoCleanPolicy, type HRRuleRow } from './toolboxTypes'

let ruleSeq = 0

export function makeRuleId(): string {
  ruleSeq += 1
  return `hr_rule_${ruleSeq}`
}

export function parseCsvTokens(raw: string | string[] | null | undefined): string[] {
  if (!raw) return []
  const list = Array.isArray(raw) ? raw : String(raw).split(/[,，\n\r]+/)
  const out: string[] = []
  const seen = new Set<string>()
  for (const item of list) {
    const token = String(item || '').trim()
    if (!token) continue
    const key = token.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    out.push(token)
  }
  return out
}

export function serializeCsvTokens(tokens: string[] | string | null | undefined): string {
  return parseCsvTokens(tokens).join(', ')
}

export interface ParsedHrRules {
  rows: HRRuleRow[]
  comments: string[]
  rawExtras: string[]
}

/**
 * Lossless parser from multi-line H&R text rules to structured editor rows.
 * Supported format: pattern | duration(72/72h/7d/90m) [| ratio [| or/and/time]]
 */
export function parseHrRulesText(rawText: string | null | undefined): ParsedHrRules {
  const rows: HRRuleRow[] = []
  const comments: string[] = []
  const rawExtras: string[] = []

  const lines = String(rawText || '').split(/\r?\n/)
  for (const rawLine of lines) {
    const line = rawLine.trim()
    if (!line) continue
    if (line.startsWith('#')) {
      comments.push(line)
      continue
    }
    const parts = line.split('|').map(p => p.trim())
    if (parts.length < 2 || parts.length > 4 || !parts[0]) {
      rawExtras.push(line)
      continue
    }
    const pattern = parts[0]
    const durMatch = /^(\d+(?:\.\d+)?)\s*(d|h|m)?$/i.exec(parts[1])
    if (!durMatch) {
      rawExtras.push(line)
      continue
    }
    const duration = Number(durMatch[1])
    const unit = (durMatch[2] || 'h').toLowerCase() as 'h' | 'd' | 'm'
    let ratio = 0
    if (parts.length >= 3) {
      if (parts[2] === '') {
        rawExtras.push(line)
        continue
      }
      const rVal = Number(parts[2])
      if (!Number.isFinite(rVal) || rVal < 0) {
        rawExtras.push(line)
        continue
      }
      ratio = rVal
    }
    let mode: 'time' | 'or' | 'and' = ratio > 0 ? 'or' : 'time'
    if (parts.length >= 4) {
      if (parts[3] === '') {
        rawExtras.push(line)
        continue
      }
      const mLow = parts[3].toLowerCase()
      if (mLow === 'or' || mLow === 'and' || mLow === 'time') {
        mode = mLow
      } else {
        rawExtras.push(line)
        continue
      }
    }
    rows.push({ _id: makeRuleId(), pattern, duration, unit, ratio, mode })
  }
  return { rows, comments, rawExtras }
}

/**
 * Lossless serializer from structured H&R rule rows back to canonical text rules.
 */
export function serializeHrRules(rows: HRRuleRow[], comments: string[] = [], rawExtras: string[] = []): string {
  const out: string[] = []
  for (const c of comments) {
    const t = String(c || '').trim()
    if (t) out.push(t)
  }
  for (const row of rows) {
    const pattern = String(row.pattern || '').trim()
    if (!pattern) continue
    const duration = Math.max(0, Number(row.duration) || 0)
    const unit: 'h' | 'd' | 'm' = row.unit === 'd' || row.unit === 'm' ? row.unit : 'h'
    const durText = unit === 'h' ? `${duration}` : `${duration}${unit}`
    const ratio = Math.max(0, Number(row.ratio) || 0)
    const mode: 'time' | 'or' | 'and' = row.mode === 'or' || row.mode === 'and' ? row.mode : 'time'
    if (ratio > 0) {
      out.push(`${pattern} | ${durText} | ${ratio} | ${mode}`)
    } else if (mode === 'time') {
      out.push(`${pattern} | ${durText}`)
    } else {
      out.push(`${pattern} | ${durText} | 0 | ${mode}`)
    }
  }
  for (const extra of rawExtras) {
    const t = String(extra || '').trim()
    if (t) out.push(t)
  }
  return out.join('\n')
}

export function normalizePolicyFromServer(raw?: Partial<AutoCleanPolicy> | null): AutoCleanPolicy {
  const src = raw ?? {}
  const hrTags = parseCsvTokens(
    Array.isArray(src.hr_tags) && src.hr_tags.length > 0
      ? src.hr_tags
      : src.hr_tag
        ? ['H&R', src.hr_tag]
        : DEFAULT_AUTO_CLEAN_POLICY.hr_tags,
  )
  return {
    ...DEFAULT_AUTO_CLEAN_POLICY,
    ...src,
    exclude_tags: Array.isArray(src.exclude_tags) ? parseCsvTokens(src.exclude_tags) : [...DEFAULT_AUTO_CLEAN_POLICY.exclude_tags],
    exclude_domains: Array.isArray(src.exclude_domains) ? parseCsvTokens(src.exclude_domains) : [],
    hr_tags: hrTags.length ? hrTags : ['H&R', 'HR'],
    hr_tag: (src.hr_tag && src.hr_tag.trim()) || hrTags[0] || 'H&R',
    hr_detail_verify_domains: Array.isArray(src.hr_detail_verify_domains)
      ? parseCsvTokens(src.hr_detail_verify_domains)
      : [],
    hr_mode: src.hr_mode === 'all' || (src.hr_mode as string) === 'and' ? 'all' : 'any',
    hr_unknown_site_policy: src.hr_unknown_site_policy === 'never_delete' ? 'never_delete' : 'default_rule',
    hr_enabled: src.hr_enabled ?? true,
    hr_auto_tag: src.hr_auto_tag ?? true,
    hr_buffer_hours: Number.isFinite(Number(src.hr_buffer_hours)) ? Math.max(0, Number(src.hr_buffer_hours)) : 6,
    base_tag: (src.base_tag && src.base_tag.trim()) || DEFAULT_AUTO_CLEAN_POLICY.base_tag,
    add_media_tag: src.add_media_tag ?? true,
    set_category: src.set_category ?? true,
  }
}

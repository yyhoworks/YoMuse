import { describe, expect, it } from 'vitest'
import {
  normalizePolicyFromServer,
  parseCsvTokens,
  parseHrRulesText,
  serializeCsvTokens,
  serializeHrRules,
} from '../butlerHelpers'

describe('butlerHelpers', () => {
  it('parses and deduplicates CSV tokens case-insensitively', () => {
    expect(parseCsvTokens('H&R, hr，KEEP\nh&r')).toEqual(['H&R', 'hr', 'KEEP'])
    expect(serializeCsvTokens(['keep', 'KEEP', '保种'])).toBe('keep, 保种')
  })

  it('performs lossless round-trip on structured H&R site rules preserving comments and raw extras', () => {
    const raw = [
      '# 站点 H&R 规则',
      'demo-a.example.test | 7d | 1.5 | or',
      'demo-b.example.test | 72 | 2 | and',
      'DemoPT-C | 48h',
      'legacy-raw-line=48',
    ].join('\n')

    const parsed = parseHrRulesText(raw)
    expect(parsed.comments).toEqual(['# 站点 H&R 规则'])
    expect(parsed.rawExtras).toEqual(['legacy-raw-line=48'])
    expect(parsed.rows).toHaveLength(3)
    expect(parsed.rows[0]).toMatchObject({ pattern: 'demo-a.example.test', duration: 7, unit: 'd', ratio: 1.5, mode: 'or' })
    expect(parsed.rows[1]).toMatchObject({ pattern: 'demo-b.example.test', duration: 72, unit: 'h', ratio: 2, mode: 'and' })
    expect(parsed.rows[2]).toMatchObject({ pattern: 'DemoPT-C', duration: 48, unit: 'h', ratio: 0, mode: 'time' })

    const serialized = serializeHrRules(parsed.rows, parsed.comments, parsed.rawExtras)
    expect(serialized).toBe(
      [
        '# 站点 H&R 规则',
        'demo-a.example.test | 7d | 1.5 | or',
        'demo-b.example.test | 72 | 2 | and',
        'DemoPT-C | 48',
        'legacy-raw-line=48',
      ].join('\n'),
    )
  })

  it('preserves backend-invalid empty ratio/mode columns verbatim in rawExtras (fail-closed parity)', () => {
    const raw = [
      'demo-a.example.test | 72 |',
      'demo-b.example.test | 72 | 2 |',
      'demo-c.example.test | 48 | 1.5 | or',
    ].join('\n')

    const parsed = parseHrRulesText(raw)
    expect(parsed.rows).toHaveLength(1)
    expect(parsed.rows[0].pattern).toBe('demo-c.example.test')
    expect(parsed.rawExtras).toEqual([
      'demo-a.example.test | 72 |',
      'demo-b.example.test | 72 | 2 |',
    ])

    const serialized = serializeHrRules(parsed.rows, parsed.comments, parsed.rawExtras)
    expect(serialized).toBe(
      [
        'demo-c.example.test | 48 | 1.5 | or',
        'demo-a.example.test | 72 |',
        'demo-b.example.test | 72 | 2 |',
      ].join('\n'),
    )
  })

  it('normalizes legacy ToolQBAutoClean server payloads with safe v1.4.3 defaults', () => {
    const pol = normalizePolicyFromServer({
      hr_tag: 'HR',
      hr_mode: 'all',
      default_hr_hours: 72,
    })
    expect(pol.hr_tags).toEqual(['H&R', 'HR'])
    expect(pol.hr_buffer_hours).toBe(6)
    expect(pol.hr_enabled).toBe(true)
    expect(pol.hr_mode).toBe('all')
    expect(pol.hr_unknown_site_policy).toBe('default_rule')
  })
})

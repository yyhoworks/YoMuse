import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cwd } from 'node:process'
import { describe, expect, it } from 'vitest'

describe('text-moviepilot theme color', () => {
  it('uses solid semantic primary token without decorative gradient text', () => {
    const commonStyles = readFileSync(resolve(cwd(), 'src/styles/common.scss'), 'utf8')
    const textMoviePilotRule = commonStyles.match(/\.text-moviepilot(?:,\s*\.text-yomuse)?\s*\{(?<rule>[\s\S]*?)\n\}/)?.groups?.rule

    expect(textMoviePilotRule).toBeDefined()
    expect(textMoviePilotRule).toContain('var(--ym-primary')
    expect(textMoviePilotRule).toContain('var(--v-theme-primary)')
    expect(textMoviePilotRule).not.toMatch(/background-clip:\s*text|linear-gradient|#818cf8|#c084fc/i)
  })
})

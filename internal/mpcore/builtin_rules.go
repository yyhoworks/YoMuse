package mpcore

import (
	"fmt"
	"strings"
	"unicode"
)

// BuiltinRuleSpecs returns a fresh copy of the full built-in filter rule specifications
// aligned 1:1 with MoviePilot v3 BUILTIN_RULE_SET (22 video/general rules + 13 audio rules
// for migration compatibility) plus legacy YoMuse aliases (2160P, DV, CHINESE, FULLSEASON).
func BuiltinRuleSpecs() map[string]RuleSpec {
	zero := 0.0
	specs := map[string]RuleSpec{
		// --- Video & General rules (aligned with MoviePilot v3 BUILTIN_RULE_SET) ---
		"BLU": {
			Includes: []string{
				`(?i)(\bBlu-?Ray\b.*\b(?:VC-?1|AVC|MPEG-?2)\b|\b(?:UHD|4K|2160p)\b(?:.*Blu-?Ray)?.*\b(?:HEVC|H\.?265)\b|\bBlu-?Ray\b.*\b(?:UHD|4K|2160p)\b.*\b(?:HEVC|H\.?265)\b|\b(?:COMPLETE|FULL)\b.*\b(?:(?:UHD|4K|2160p)\b.*)?Blu-?Ray\b|\b(BD25|BD50|BD66|BD100|BDMV|MiniBD)\b)`,
			},
			Excludes: []string{
				`(?i)(\b[XH]\.?264\b|\b[XH]\.?265\b|\bWEB-?DL\b|\bWEB-?RIP\b|\bHDTV(?:RIP)?\b|\bREMUX\b|\bBDRip\b|\bBRRip\b|\bHDRip\b|\bENCODE\b|\b(?<!WEB-|HDTV)RIP\b)`,
			},
		},
		"4K": {
			Includes: []string{`4k|2160p|x2160`},
		},
		"1080P": {
			Includes: []string{`1080[pi]|x1080`},
		},
		"720P": {
			Includes: []string{`720[pi]|x720`},
		},
		"CNSUB": {
			Includes: []string{
				`[中国國繁简](/|\s|\\|\|)?[繁简英粤]|[英简繁](/|\s|\\|\|)?[中繁简]|繁體|简体|[中国國][字配]|国语|國語|中文|中字|简日|繁日|简繁|繁体|([\s,.-\[])(chs|cht)(|[\s,.-\]])|(?<![a-z0-9])(?<!\d\s)(gb|big5)(?![a-z0-9])`,
			},
			TMDB: map[string]string{
				"original_language": "zh,cn",
			},
		},
		"GZ": {
			Includes:    []string{`官方`, `官种`, `官组`},
			MatchFields: []string{"labels"},
		},
		"SPECSUB": {
			Includes: []string{`特效`},
		},
		"BLURAY": {
			Includes: []string{`Blu-?Ray`},
		},
		"UHD": {
			Includes: []string{`UHD|UltraHD`},
		},
		"H265": {
			Includes: []string{`[Hx].?265|HEVC`},
		},
		"H264": {
			Includes: []string{`[Hx].?264|AVC`},
		},
		"DOLBY": {
			Includes: []string{`Dolby[\s.]+Vision|DOVI|[\s.]+DV[\s.]+|杜比视界`},
		},
		"ATMOS": {
			Includes: []string{`Dolby[\s.+]+Atmos|Atmos|杜比全景[声聲]`},
		},
		"HDR": {
			Includes: []string{`[\s.]+HDR[\s.]+|HDR10|HDR10\+|HDRVivid`},
		},
		"SDR": {
			Includes: []string{`[\s.]+SDR[\s.]+`},
		},
		"REMUX": {
			Includes: []string{`REMUX`},
		},
		"WEBDL": {
			Includes: []string{`WEB-?DL|WEB-?RIP`},
		},
		"FREE": {
			DownloadFactor: &zero,
		},
		"CNVOI": {
			Includes: []string{`[国國][语語]配音|[国國]配|[国國][语語]`},
			TMDB: map[string]string{
				"original_language": "zh",
			},
		},
		"HKVOI": {
			Includes: []string{`粤语配音|粤语`},
		},
		"60FPS": {
			Includes: []string{`60fps|60帧`},
		},
		"3D": {
			Includes: []string{`3D`},
		},

		// --- Audio built-in rules (retained for MP3 migration & rule-group compatibility) ---
		"HIRES": {
			Includes: []string{`(?i)\b(?:Hi[ ._-]?Res(?:olution)?|DSD(?:64|128|256|512)?)\b|高解析|(?:24|32)\s*(?:-?bit|位)`},
		},
		"LOSSLESS": {
			Includes: []string{`(?i)\b(?:Lossless|FLAC|ALAC|APE|WAV|WAVE|AIFF?|PCM|DSD|DSF|DFF)\b|无损`},
		},
		"FLAC": {
			Includes: []string{`(?i)(?<![A-Z0-9])FLAC(?![A-Z0-9])`},
		},
		"ALAC": {
			Includes: []string{`(?i)(?<![A-Z0-9])ALAC(?![A-Z0-9])`},
		},
		"APE": {
			Includes: []string{`(?i)(?<![A-Z0-9])APE(?![A-Z0-9])`},
		},
		"WAV": {
			Includes: []string{`(?i)(?<![A-Z0-9])WAV(?:E)?(?![A-Z0-9])`},
		},
		"DSD": {
			Includes: []string{`(?i)(?<![A-Z0-9])(?:DSD(?:64|128|256|512)?|DSF|DFF)(?![A-Z0-9])`},
		},
		"MP3": {
			Includes: []string{`(?i)(?<![A-Z0-9])MP3(?![A-Z0-9])`},
		},
		"AAC": {
			Includes: []string{`(?i)(?<![A-Z0-9])(?:AAC|M4A)(?![A-Z0-9])`},
		},
		"OPUS": {
			Includes: []string{`(?i)(?<![A-Z0-9])OPUS(?![A-Z0-9])`},
		},
		"BITRATE320": {
			Includes: []string{`(?i)(?<!\d)320\s*k(?:bps?|b(?:it)?/?s?)?(?![a-z])`},
		},
		"BITRATE256": {
			Includes: []string{`(?i)(?<!\d)256\s*k(?:bps?|b(?:it)?/?s?)?(?![a-z])`},
		},
		"BITRATE192": {
			Includes: []string{`(?i)(?<!\d)192\s*k(?:bps?|b(?:it)?/?s?)?(?![a-z])`},
		},
	}

	// Legacy YoMuse aliases preserved for backward compatibility with pre-v0.7.3 saved groups.
	// Retire once all persisted FilterRuleGroups migrate to canonical MP3 rule IDs (4K/DOLBY/CNSUB).
	specs["2160P"] = specs["4K"]
	specs["DV"] = specs["DOLBY"]
	specs["CHINESE"] = specs["CNSUB"]
	specs["FULLSEASON"] = RuleSpec{
		Includes: []string{`全集|Complete|S\d{2}(?:\s|$|\.)`},
		Excludes: []string{`S\d{2}E\d{2}\b`},
	}
	return specs
}

// LoadEffectiveRuleSpecs merges built-in rules with persisted FilterRules (legacy) and
// CustomFilterRules (custom rules override built-in rules on ID collision, matching MP3).
func LoadEffectiveRuleSpecs(rawCustom, rawLegacy string) map[string]RuleSpec {
	specs := BuiltinRuleSpecs()
	for _, raw := range []string{rawLegacy, rawCustom} {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		for k, v := range ParseCustomRuleSpecs(raw) {
			specs[k] = v
		}
	}
	return specs
}

func isFilterRuleDelimiter(r rune) bool {
	return unicode.IsSpace(r) || r == '>' || r == '&' || r == '|' || r == '!' || r == '(' || r == ')'
}

// ExtractRuleTokens extracts unique rule IDs from a priority/boolean rule expression
// in first-seen order (ignoring operators !, &, |, >, parentheses, and whitespace).
func ExtractRuleTokens(ruleString string) []string {
	if strings.TrimSpace(ruleString) == "" {
		return nil
	}
	seen := make(map[string]bool)
	out := make([]string, 0, 8)
	for _, tok := range strings.FieldsFunc(ruleString, isFilterRuleDelimiter) {
		if tok == "" || seen[tok] {
			continue
		}
		seen[tok] = true
		out = append(out, tok)
	}
	return out
}

// FindMissingRules returns unique rule IDs referenced in ruleStrings that do not exist in specs.
func FindMissingRules(ruleStrings []string, specs map[string]RuleSpec) []string {
	seen := make(map[string]bool)
	var missing []string
	for _, rs := range ruleStrings {
		for _, tok := range ExtractRuleTokens(rs) {
			if _, ok := specs[tok]; !ok && !seen[tok] {
				seen[tok] = true
				missing = append(missing, tok)
			}
		}
	}
	return missing
}

// ValidateRuleTokens checks that every rule token referenced in ruleStrings exists in specs.
// Returning an error prevents unknown rules from evaluating to false (which would make !UNKNOWN
// silently pass all torrents).
func ValidateRuleTokens(ruleStrings []string, specs map[string]RuleSpec) error {
	missing := FindMissingRules(ruleStrings, specs)
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("规则 %s 不存在", strings.Join(missing, "、"))
}

// HasInvalidRuleIDChars reports whether a custom rule ID contains whitespace or
// expression operators that would make it impossible to reference in rule expressions.
func HasInvalidRuleIDChars(id string) bool {
	if strings.TrimSpace(id) == "" {
		return true
	}
	for _, r := range id {
		if isFilterRuleDelimiter(r) {
			return true
		}
	}
	return false
}

// ValidateRuleExpression validates priority-level structure, boolean operator syntax
// (!, &, |, parentheses, no adjacent operands or dangling operators), and ensures
// every referenced rule token exists in specs. Empty expressions are allowed.
func ValidateRuleExpression(ruleString string, specs map[string]RuleSpec) error {
	trimmed := strings.TrimSpace(ruleString)
	if trimmed == "" {
		return nil
	}
	levels := strings.Split(trimmed, ">")
	for _, lvl := range levels {
		part := strings.TrimSpace(lvl)
		if part == "" {
			return fmt.Errorf("规则表达式包含空的优先级层级")
		}
		if err := validateBooleanTierSyntax(part); err != nil {
			return err
		}
	}
	return ValidateRuleTokens([]string{trimmed}, specs)
}

func validateBooleanTierSyntax(expr string) error {
	runes := []rune(expr)
	depth := 0
	expectOperand := true // true when expecting operand, '(', or unary '!'; false when expecting '&', '|', or ')'
	for i := 0; i < len(runes); {
		r := runes[i]
		if unicode.IsSpace(r) {
			i++
			continue
		}
		switch r {
		case '(':
			if !expectOperand {
				return fmt.Errorf("规则表达式语法错误：括号前缺少逻辑运算符")
			}
			depth++
			i++
		case ')':
			if expectOperand || depth == 0 {
				return fmt.Errorf("规则表达式语法错误：括号不匹配或为空")
			}
			depth--
			i++
		case '!':
			if !expectOperand {
				return fmt.Errorf("规则表达式语法错误：取反符号 ! 前缺少逻辑运算符")
			}
			i++
		case '&', '|':
			if expectOperand {
				return fmt.Errorf("规则表达式语法错误：存在连续或悬空的逻辑运算符 %c", r)
			}
			expectOperand = true
			i++
		default:
			if !expectOperand {
				return fmt.Errorf("规则表达式语法错误：相邻规则之间缺少逻辑运算符")
			}
			for i < len(runes) && !isFilterRuleDelimiter(runes[i]) {
				i++
			}
			expectOperand = false
		}
	}
	if depth != 0 {
		return fmt.Errorf("规则表达式语法错误：括号不匹配")
	}
	if expectOperand {
		return fmt.Errorf("规则表达式语法错误：末尾缺少规则操作数")
	}
	return nil
}

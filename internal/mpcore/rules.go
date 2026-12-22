package mpcore

import (
	"encoding/json"
	"strconv"
	"strings"
)

// CustomFilterRuleInput matches MoviePilot v3 / YoMuse CustomFilterRules JSON array items.
type CustomFilterRuleInput struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Include     string `json:"include,omitempty"`
	Exclude     string `json:"exclude,omitempty"`
	SizeRange   string `json:"size_range,omitempty"`
	Seeders     string `json:"seeders,omitempty"`
	PublishTime string `json:"publish_time,omitempty"`
}

// FilterRuleGroupInput matches MoviePilot v3 / YoMuse FilterRuleGroups JSON array items.
type FilterRuleGroupInput struct {
	Name       string `json:"name"`
	RuleString string `json:"rule_string"`
	MediaType  string `json:"media_type,omitempty"`
	Category   string `json:"category,omitempty"`
}

// ParseCustomRuleSpecs converts persisted CustomFilterRules JSON (either the standard MP3
// object array or a legacy map[string]RuleSpec) into WASM RuleSpecs keyed by rule ID.
func ParseCustomRuleSpecs(raw string) map[string]RuleSpec {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var list []CustomFilterRuleInput
	if json.Unmarshal([]byte(trimmed), &list) == nil {
		out := make(map[string]RuleSpec, len(list))
		for _, item := range list {
			id := strings.TrimSpace(item.ID)
			if id == "" {
				continue
			}
			spec := RuleSpec{
				Includes:    splitNonEmptyLines(item.Include),
				Excludes:    splitNonEmptyLines(item.Exclude),
				SizeRange:   strings.TrimSpace(item.SizeRange),
				PublishTime: strings.TrimSpace(item.PublishTime),
			}
			if n, ok := parseSeedersSpec(item.Seeders); ok {
				spec.Seeders = &n
			}
			out[id] = spec
		}
		return out
	}
	var legacy map[string]RuleSpec
	if json.Unmarshal([]byte(trimmed), &legacy) == nil && len(legacy) > 0 {
		return legacy
	}
	return nil
}

// ExpandFilterRuleGroups expands any token in rules that names a saved FilterRuleGroup
// into its configured rule_string so subscriptions referencing a group name evaluate properly.
func ExpandFilterRuleGroups(rules []string, rawGroups string) []string {
	if len(rules) == 0 || strings.TrimSpace(rawGroups) == "" {
		return rules
	}
	var groups []FilterRuleGroupInput
	if json.Unmarshal([]byte(strings.TrimSpace(rawGroups)), &groups) != nil || len(groups) == 0 {
		return rules
	}
	byName := make(map[string]string, len(groups))
	for _, g := range groups {
		name := strings.ToLower(strings.TrimSpace(g.Name))
		rs := strings.TrimSpace(g.RuleString)
		if name != "" && rs != "" {
			byName[name] = rs
		}
	}
	if len(byName) == 0 {
		return rules
	}
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		t := strings.TrimSpace(r)
		if t == "" {
			continue
		}
		if expanded, ok := byName[strings.ToLower(t)]; ok {
			out = append(out, expanded)
		} else {
			out = append(out, t)
		}
	}
	return out
}

func splitNonEmptyLines(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func parseSeedersSpec(raw string) (int64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	s = strings.TrimLeft(s, ">= ")
	if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil && n >= 0 {
		return n, true
	}
	return 0, false
}

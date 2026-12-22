package system

import (
	"fmt"
	"strings"
)

var validClassificationOperators = map[string]bool{
	"equals":        true,
	"not_equals":    true,
	"in":            true,
	"not_in":        true,
	"contains":      true,
	"starts_with":   true,
	"ends_with":     true,
	"gt":            true,
	"gte":           true,
	"lt":            true,
	"lte":           true,
	"between":       true,
	"contains_any":  true,
	"contains_all":  true,
	"contains_none": true,
	"is_true":       true,
	"is_false":      true,
	"exists":        true,
	"not_exists":    true,
	// Legacy aliases accepted cleanly
	"eq": true,
	"==": true,
	"ne": true,
	"!=": true,
}

func extractRuleTarget(rm map[string]any) (catID string, labels []string, pathPrefix []any) {
	if target, ok := rm["target"].(map[string]any); ok && target != nil {
		if cid, ok := target["category_id"].(string); ok {
			catID = strings.TrimSpace(cid)
		}
		if rawLabels, ok := target["labels"].([]any); ok {
			for _, item := range rawLabels {
				if s := strings.TrimSpace(fmt.Sprint(item)); s != "" && s != "<nil>" {
					labels = append(labels, s)
				}
			}
		} else if strLabels, ok := target["labels"].([]string); ok {
			for _, s := range strLabels {
				if t := strings.TrimSpace(s); t != "" {
					labels = append(labels, t)
				}
			}
		}
		return catID, labels, []any{"target", "category_id"}
	}
	if cid, ok := rm["category_id"].(string); ok {
		catID = strings.TrimSpace(cid)
	}
	return catID, labels, []any{"category_id"}
}

func extractRuleMediaTypes(rm map[string]any) []string {
	var out []string
	if mts, ok := rm["media_types"].([]any); ok {
		for _, item := range mts {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" && s != "<nil>" {
				out = append(out, s)
			}
		}
		return out
	}
	if mts, ok := rm["media_types"].([]string); ok {
		return mts
	}
	if mt, ok := rm["media_type"].(string); ok && strings.TrimSpace(mt) != "" {
		return []string{strings.TrimSpace(mt)}
	}
	return out
}

func extractRuleSources(rm map[string]any) []string {
	var out []string
	if srcs, ok := rm["sources"].([]any); ok {
		for _, item := range srcs {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" && s != "<nil>" {
				out = append(out, s)
			}
		}
	} else if srcs, ok := rm["sources"].([]string); ok {
		return srcs
	}
	return out
}

func validateConditionNode(node any, path []any, issues *[]map[string]any) {
	if node == nil {
		return
	}
	m, ok := node.(map[string]any)
	if !ok {
		*issues = append(*issues, map[string]any{
			"severity": "error",
			"code":     "invalid_condition_node",
			"message":  "条件节点必须是对象",
			"path":     path,
		})
		return
	}
	groupKeys := 0
	if _, ok := m["all"]; ok && m["all"] != nil {
		groupKeys++
	}
	if _, ok := m["any"]; ok && m["any"] != nil {
		groupKeys++
	}
	if _, ok := m["not"]; ok && m["not"] != nil {
		groupKeys++
	}
	if groupKeys > 1 {
		*issues = append(*issues, map[string]any{
			"severity": "error",
			"code":     "ambiguous_condition_group",
			"message":  "条件组只能声明 all、any、not 中的一种",
			"path":     path,
		})
		return
	}
	if all, ok := m["all"].([]any); ok {
		for i, sub := range all {
			validateConditionNode(sub, append(append([]any(nil), path...), "all", i), issues)
		}
		return
	}
	if anyList, ok := m["any"].([]any); ok {
		for i, sub := range anyList {
			validateConditionNode(sub, append(append([]any(nil), path...), "any", i), issues)
		}
		return
	}
	if notNode, ok := m["not"]; ok && notNode != nil {
		validateConditionNode(notNode, append(append([]any(nil), path...), "not"), issues)
		return
	}
	if opRaw, ok := m["operator"].(string); ok && strings.TrimSpace(opRaw) != "" {
		op := strings.ToLower(strings.TrimSpace(opRaw))
		if !validClassificationOperators[op] {
			*issues = append(*issues, map[string]any{
				"severity": "error",
				"code":     "unsupported_operator",
				"message":  "不支持的条件操作符: " + opRaw,
				"path":     append(append([]any(nil), path...), "operator"),
			})
		}
	}
}

func validatePolicyStruct(policy map[string]any) (bool, []map[string]any) {
	issues := []map[string]any{}
	if policy == nil {
		issues = append(issues, map[string]any{
			"severity": "error",
			"code":     "empty_policy",
			"message":  "分类策略不能为空",
			"path":     []any{"policy"},
		})
		return false, issues
	}
	catIDs := map[string]bool{}
	if rawCats, ok := policy["categories"].([]any); ok {
		if len(rawCats) > 64 {
			issues = append(issues, map[string]any{
				"severity": "error",
				"code":     "too_many_categories",
				"message":  "分类数量超出上限（64）",
				"path":     []any{"categories"},
			})
		}
		for i, c := range rawCats {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			id := strings.TrimSpace(fmt.Sprint(cm["id"]))
			name := strings.TrimSpace(fmt.Sprint(cm["name"]))
			if id == "" || id == "<nil>" {
				issues = append(issues, map[string]any{
					"severity": "error",
					"code":     "missing_category_id",
					"message":  "分类 ID 不能为空",
					"path":     []any{"categories", i, "id"},
				})
			} else if catIDs[id] {
				issues = append(issues, map[string]any{
					"severity": "error",
					"code":     "duplicate_category_id",
					"message":  "存在重复分类 ID: " + id,
					"path":     []any{"categories", i, "id"},
				})
			} else {
				catIDs[id] = true
			}
			if name == "" || name == "<nil>" {
				issues = append(issues, map[string]any{
					"severity": "error",
					"code":     "missing_category_name",
					"message":  "分类名称不能为空",
					"path":     []any{"categories", i, "name"},
				})
			}
		}
	}
	if rawFallbacks, ok := policy["fallbacks"].(map[string]any); ok {
		for mt, rawTarget := range rawFallbacks {
			targetID := strings.TrimSpace(fmt.Sprint(rawTarget))
			if targetID != "" && targetID != "<nil>" && !catIDs[targetID] {
				issues = append(issues, map[string]any{
					"severity": "error",
					"code":     "unknown_fallback_category",
					"message":  "默认回退引用了不存在的分类 ID: " + targetID,
					"path":     []any{"fallbacks", mt},
				})
			}
		}
	}
	ruleIDs := map[string]bool{}
	if rawRules, ok := policy["rules"].([]any); ok {
		if len(rawRules) > 128 {
			issues = append(issues, map[string]any{
				"severity": "error",
				"code":     "too_many_rules",
				"message":  "规则数量超出上限（128）",
				"path":     []any{"rules"},
			})
		}
		for i, rr := range rawRules {
			rm, ok := rr.(map[string]any)
			if !ok {
				continue
			}
			rid := strings.TrimSpace(fmt.Sprint(rm["id"]))
			if rid != "" && rid != "<nil>" {
				if ruleIDs[rid] {
					issues = append(issues, map[string]any{
						"severity": "error",
						"code":     "duplicate_rule_id",
						"message":  "存在重复规则 ID: " + rid,
						"path":     []any{"rules", i, "id"},
					})
				} else {
					ruleIDs[rid] = true
				}
			}
			kind, _ := rm["kind"].(string)
			targetCatID, _, targetPath := extractRuleTarget(rm)
			fullTargetPath := append([]any{"rules", i}, targetPath...)
			if targetCatID != "" && !catIDs[targetCatID] {
				issues = append(issues, map[string]any{
					"severity": "error",
					"code":     "unknown_category_ref",
					"message":  "规则引用了不存在的分类 ID: " + targetCatID,
					"path":     fullTargetPath,
				})
			} else if (kind == "" || kind == "category") && targetCatID == "" {
				issues = append(issues, map[string]any{
					"severity": "error",
					"code":     "missing_target_category",
					"message":  "主分类规则缺少目标分类 ID",
					"path":     fullTargetPath,
				})
			}
			validateConditionNode(rm["when"], []any{"rules", i, "when"}, &issues)
		}
	}
	hasErr := false
	for _, iss := range issues {
		if iss["severity"] == "error" {
			hasErr = true
			break
		}
	}
	return !hasErr, issues
}

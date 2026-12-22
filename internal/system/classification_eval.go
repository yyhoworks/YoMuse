package system

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func evaluateClassification(policy map[string]any, facts map[string]any, revision int) (result map[string]any, trace []map[string]any) {
	trace = []map[string]any{}
	catByID := map[string]map[string]any{}
	catByType := map[string]map[string]any{}
	if rawCats, ok := policy["categories"].([]any); ok {
		for _, c := range rawCats {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			if en, ok := cm["enabled"].(bool); ok && !en {
				continue
			}
			id, _ := cm["id"].(string)
			if id != "" {
				catByID[id] = cm
			}
			mt, _ := cm["media_type"].(string)
			if mt != "" {
				if _, exists := catByType[mt]; !exists {
					catByType[mt] = cm
				}
			}
		}
	}
	identFacts, _ := facts["identity"].(map[string]any)
	mediaFacts, _ := facts["media"].(map[string]any)
	mediaSource, _ := identFacts["media_source"].(string)
	mediaType, _ := mediaFacts["type"].(string)
	if mediaType == "" {
		mediaType, _ = mediaFacts["media_type"].(string)
	}

	var matchedCat map[string]any
	var matchedRuleID string
	labels := []string{}
	labelSeen := map[string]bool{}
	addLabels := func(items []string) {
		for _, item := range items {
			if t := strings.TrimSpace(item); t != "" && !labelSeen[t] {
				labelSeen[t] = true
				labels = append(labels, t)
			}
		}
	}

	if rawRules, ok := policy["rules"].([]any); ok {
		for idx, rr := range rawRules {
			rm, ok := rr.(map[string]any)
			if !ok {
				continue
			}
			if en, ok := rm["enabled"].(bool); ok && !en {
				continue
			}
			ruleID, _ := rm["id"].(string)
			if ruleID == "" {
				ruleID = fmt.Sprintf("rule-%d", idx+1)
			}
			ruleMTs := extractRuleMediaTypes(rm)
			if len(ruleMTs) > 0 && mediaType != "" && !containsStringExact(ruleMTs, mediaType) {
				trace = append(trace, map[string]any{"rule_id": ruleID, "matched": false, "conditions": []any{}})
				continue
			}
			ruleSources := extractRuleSources(rm)
			if len(ruleSources) > 0 && mediaSource != "" && !containsStringFold(ruleSources, mediaSource) {
				trace = append(trace, map[string]any{"rule_id": ruleID, "matched": false, "conditions": []any{}})
				continue
			}
			condTraces := []map[string]any{}
			condMatched := evalConditionNode(rm["when"], facts, []any{"rules", idx, "when"}, &condTraces)
			trace = append(trace, map[string]any{"rule_id": ruleID, "matched": condMatched, "conditions": condTraces})
			if !condMatched {
				continue
			}
			kind, _ := rm["kind"].(string)
			targetCatID, targetLabels, _ := extractRuleTarget(rm)
			if kind == "label" {
				addLabels(targetLabels)
				continue
			}
			if matchedCat == nil && targetCatID != "" {
				if cat, ok := catByID[targetCatID]; ok {
					matchedCat = cat
					matchedRuleID = ruleID
					addLabels(targetLabels)
				}
			}
		}
	}

	source := "rule"
	state := "complete"
	if matchedCat == nil {
		if rawFB, ok := policy["fallbacks"].(map[string]any); ok {
			if fbID, ok := rawFB[mediaType].(string); ok && fbID != "" {
				if cat, ok := catByID[fbID]; ok {
					matchedCat = cat
					source = "fallback"
				}
			}
		}
	}
	if matchedCat == nil {
		if fb, ok := catByType[mediaType]; ok {
			matchedCat = fb
			source = "fallback"
		} else {
			state = "not_evaluated"
		}
	}

	var sel map[string]any
	if matchedCat != nil {
		path := []string{}
		if rawPath, ok := matchedCat["path"].([]any); ok {
			for _, p := range rawPath {
				path = append(path, fmt.Sprint(p))
			}
		} else if strPath, ok := matchedCat["path"].([]string); ok {
			path = strPath
		} else if name, ok := matchedCat["name"].(string); ok && name != "" {
			path = []string{name}
		}
		if rawCatLabels, ok := matchedCat["labels"].([]any); ok {
			for _, l := range rawCatLabels {
				addLabels([]string{fmt.Sprint(l)})
			}
		}
		sel = map[string]any{
			"category_id":   matchedCat["id"],
			"category_path": path,
			"rule_id":       matchedRuleID,
			"source":        source,
		}
	}
	result = map[string]any{
		"recommended":     sel,
		"effective":       sel,
		"labels":          labels,
		"policy_revision": revision,
		"state":           state,
	}
	return result, trace
}

func resolveFactValue(facts map[string]any, field string) (any, bool) {
	parts := strings.Split(strings.TrimSpace(field), ".")
	if len(parts) == 0 || parts[0] == "" {
		return nil, false
	}
	lookup := func(section string, key string) (any, bool) {
		sec, ok := facts[section].(map[string]any)
		if !ok || sec == nil {
			return nil, false
		}
		v, exists := sec[key]
		return v, exists
	}
	if len(parts) == 1 {
		return lookup("media", parts[0])
	}
	if parts[0] == "extensions" && len(parts) >= 3 {
		ext, ok := facts["extensions"].(map[string]any)
		if !ok || ext == nil {
			return nil, false
		}
		ns, ok := ext[parts[1]].(map[string]any)
		if !ok || ns == nil {
			return nil, false
		}
		v, exists := ns[strings.Join(parts[2:], ".")]
		return v, exists
	}
	section, key := parts[0], parts[1]
	if v, ok := lookup(section, key); ok {
		return v, true
	}
	if section == "media" {
		aliases := map[string]string{
			"language":          "original_language",
			"original_language": "language",
			"countries":         "origin_country",
			"origin_country":    "countries",
			"type":              "media_type",
			"media_type":        "type",
			"genre_keys":        "genre_ids",
			"genre_ids":         "genre_keys",
		}
		if alt, ok := aliases[key]; ok {
			return lookup("media", alt)
		}
	}
	return nil, false
}

func evalConditionNode(node any, facts map[string]any, path []any, traces *[]map[string]any) bool {
	if node == nil {
		return true
	}
	m, ok := node.(map[string]any)
	if !ok {
		return true
	}
	if all, ok := m["all"].([]any); ok {
		for i, sub := range all {
			if !evalConditionNode(sub, facts, append(append([]any(nil), path...), "all", i), traces) {
				return false
			}
		}
		return true
	}
	if anyList, ok := m["any"].([]any); ok {
		if len(anyList) == 0 {
			return true
		}
		for i, sub := range anyList {
			if evalConditionNode(sub, facts, append(append([]any(nil), path...), "any", i), traces) {
				return true
			}
		}
		return false
	}
	if notNode, ok := m["not"]; ok && notNode != nil {
		return !evalConditionNode(notNode, facts, append(append([]any(nil), path...), "not"), traces)
	}
	field, _ := m["field"].(string)
	op, _ := m["operator"].(string)
	if field == "" {
		return true
	}
	actual, _ := resolveFactValue(facts, field)
	expected := m["value"]
	matched := evalLeafOperator(op, actual, expected)
	*traces = append(*traces, map[string]any{
		"field":    field,
		"operator": op,
		"expected": expected,
		"actual":   actual,
		"matched":  matched,
		"path":     path,
	})
	return matched
}

func evalLeafOperator(op string, actual, expected any) bool {
	switch strings.ToLower(strings.TrimSpace(op)) {
	case "exists":
		return valuePresent(actual)
	case "not_exists":
		return !valuePresent(actual)
	case "is_true":
		b, ok := toBool(actual)
		return ok && b
	case "is_false":
		b, ok := toBool(actual)
		return ok && !b
	case "equals", "eq", "==":
		if !valuePresent(actual) {
			return false
		}
		return strings.EqualFold(strings.TrimSpace(fmt.Sprint(actual)), strings.TrimSpace(fmt.Sprint(expected)))
	case "not_equals", "ne", "!=":
		if !valuePresent(actual) {
			return true
		}
		return !strings.EqualFold(strings.TrimSpace(fmt.Sprint(actual)), strings.TrimSpace(fmt.Sprint(expected)))
	case "in":
		if !valuePresent(actual) {
			return false
		}
		return containsStringFold(toStringSlice(expected), strings.TrimSpace(fmt.Sprint(actual)))
	case "not_in":
		if !valuePresent(actual) {
			return true
		}
		return !containsStringFold(toStringSlice(expected), strings.TrimSpace(fmt.Sprint(actual)))
	case "contains":
		if !valuePresent(actual) {
			return false
		}
		exp := strings.ToLower(strings.TrimSpace(fmt.Sprint(expected)))
		if vals := toStringSlice(actual); len(vals) > 1 {
			return containsStringFold(vals, exp)
		}
		return strings.Contains(strings.ToLower(fmt.Sprint(actual)), exp)
	case "starts_with":
		if !valuePresent(actual) {
			return false
		}
		return strings.HasPrefix(strings.ToLower(strings.TrimSpace(fmt.Sprint(actual))), strings.ToLower(strings.TrimSpace(fmt.Sprint(expected))))
	case "ends_with":
		if !valuePresent(actual) {
			return false
		}
		return strings.HasSuffix(strings.ToLower(strings.TrimSpace(fmt.Sprint(actual))), strings.ToLower(strings.TrimSpace(fmt.Sprint(expected))))
	case "gt", "gte", "lt", "lte":
		av, okA := toFloat64(actual)
		ev, okE := toFloat64(expected)
		if !okA || !okE {
			return false
		}
		switch strings.ToLower(op) {
		case "gt":
			return av > ev
		case "gte":
			return av >= ev
		case "lt":
			return av < ev
		default:
			return av <= ev
		}
	case "between":
		av, okA := toFloat64(actual)
		arr, okArr := expected.([]any)
		if !okA || !okArr || len(arr) < 2 {
			return false
		}
		lo, ok1 := toFloat64(arr[0])
		hi, ok2 := toFloat64(arr[1])
		return ok1 && ok2 && av >= lo && av <= hi
	case "contains_any":
		actVals := toStringSlice(actual)
		expVals := toStringSlice(expected)
		for _, e := range expVals {
			if containsStringFold(actVals, e) {
				return true
			}
		}
		return false
	case "contains_all":
		actVals := toStringSlice(actual)
		expVals := toStringSlice(expected)
		if len(expVals) == 0 {
			return true
		}
		for _, e := range expVals {
			if !containsStringFold(actVals, e) {
				return false
			}
		}
		return true
	case "contains_none":
		actVals := toStringSlice(actual)
		expVals := toStringSlice(expected)
		for _, e := range expVals {
			if containsStringFold(actVals, e) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func valuePresent(v any) bool {
	if v == nil {
		return false
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t) != ""
	case []any:
		return len(t) > 0
	case []string:
		return len(t) > 0
	default:
		return true
	}
}

func toBool(v any) (bool, bool) {
	switch t := v.(type) {
	case bool:
		return t, true
	case string:
		if strings.EqualFold(strings.TrimSpace(t), "true") {
			return true, true
		}
		if strings.EqualFold(strings.TrimSpace(t), "false") {
			return false, true
		}
	}
	return false, false
}

func toFloat64(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, !math.IsNaN(t)
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil
	}
	return 0, false
}

func toStringSlice(v any) []string {
	if v == nil {
		return nil
	}
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" && s != "<nil>" {
				out = append(out, s)
			}
		}
		return out
	case string:
		if strings.TrimSpace(t) == "" {
			return nil
		}
		return []string{strings.TrimSpace(t)}
	default:
		return []string{strings.TrimSpace(fmt.Sprint(v))}
	}
}

func containsStringExact(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func containsStringFold(list []string, target string) bool {
	for _, item := range list {
		if strings.EqualFold(strings.TrimSpace(item), strings.TrimSpace(target)) {
			return true
		}
	}
	return false
}

func normalizePreviewFacts(input map[string]any) map[string]any {
	kind, _ := input["kind"].(string)
	if kind == "facts" {
		if f, ok := input["facts"].(map[string]any); ok && f != nil {
			return f
		}
	}
	media, _ := input["media"].(map[string]any)
	if media == nil {
		media = map[string]any{}
	}
	mt, _ := media["type"].(string)
	if mt == "" {
		mt, _ = media["media_type"].(string)
	}
	lang := media["language"]
	if lang == nil {
		lang = media["original_language"]
	}
	countries := media["countries"]
	if countries == nil {
		countries = media["origin_country"]
	}
	genres := media["genre_keys"]
	if genres == nil {
		genres = media["genre_ids"]
	}
	var yearVal any = media["year"]
	if ys, ok := yearVal.(string); ok {
		if yn, err := strconv.Atoi(strings.TrimSpace(ys)); err == nil {
			yearVal = yn
		}
	}
	mediaID := fmt.Sprint(media["tmdb_id"])
	if mediaID == "<nil>" {
		mediaID = ""
	}
	return map[string]any{
		"identity": map[string]any{
			"media_source": media["source"],
			"media_id":     mediaID,
		},
		"media": map[string]any{
			"type":           mt,
			"title":          media["title"],
			"year":           yearVal,
			"language":       lang,
			"countries":      countries,
			"genre_keys":     genres,
			"genre_names":    media["genre_names"],
			"adult":          media["adult"],
			"runtime":        media["runtime"],
			"content_rating": media["content_rating"],
			"companies":      media["companies"],
			"networks":       media["networks"],
		},
		"extensions":    map[string]any{},
		"field_sources": map[string]any{},
	}
}

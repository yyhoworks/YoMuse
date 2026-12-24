package system

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
)

// FilterRuleGroup matches web/src/api/rule.ts FilterRuleGroup contract.
type FilterRuleGroup struct {
	Name         string   `json:"name"`
	RuleString   string   `json:"rule_string,omitempty"`
	MediaType    string   `json:"media_type,omitempty"`
	Category     string   `json:"category,omitempty"`
	InvalidRules []string `json:"invalid_rules,omitempty"`
}

func (s *Service) effectiveRuleSpecs(ctx context.Context) map[string]mpcore.RuleSpec {
	if s.store == nil {
		return mpcore.BuiltinRuleSpecs()
	}
	rawCustom, _, _ := s.store.GetSetting(ctx, "CustomFilterRules")
	rawLegacy, _, _ := s.store.GetSetting(ctx, "FilterRules")
	return mpcore.LoadEffectiveRuleSpecs(rawCustom, rawLegacy)
}

// AuditFilterRuleGroups inspects saved FilterRuleGroups at startup and emits WARN logs
// for any legacy rule groups referencing non-existent built-in or custom rule IDs.
func (s *Service) AuditFilterRuleGroups(ctx context.Context) map[string][]string {
	groups := s.loadFilterRuleGroups(ctx)
	if len(groups) == 0 {
		return nil
	}
	specs := s.effectiveRuleSpecs(ctx)
	issues := make(map[string][]string)
	for _, g := range groups {
		if missing := mpcore.FindMissingRules([]string{g.RuleString}, specs); len(missing) > 0 {
			issues[g.Name] = missing
			if s.logs != nil {
				s.logs.Add("WARN", "rules", fmt.Sprintf("过滤规则组「%s」引用了不存在的规则: %s（搜索与订阅将按 fail-closed 拦截，请到设定→规则中修复）", g.Name, strings.Join(missing, "、")))
			}
		}
	}
	return issues
}

func (s *Service) annotateRuleGroupIssues(ctx context.Context, groups []FilterRuleGroup) []FilterRuleGroup {
	if len(groups) == 0 {
		return groups
	}
	specs := s.effectiveRuleSpecs(ctx)
	out := make([]FilterRuleGroup, len(groups))
	for i, g := range groups {
		g.InvalidRules = mpcore.FindMissingRules([]string{g.RuleString}, specs)
		out[i] = g
	}
	return out
}

func (s *Service) loadFilterRuleGroups(ctx context.Context) []FilterRuleGroup {
	if s.store == nil {
		return []FilterRuleGroup{}
	}
	raw, ok, _ := s.store.GetSetting(ctx, "FilterRuleGroups")
	if !ok || strings.TrimSpace(raw) == "" {
		return []FilterRuleGroup{}
	}
	var list []FilterRuleGroup
	if json.Unmarshal([]byte(raw), &list) == nil && list != nil {
		return list
	}
	return []FilterRuleGroup{}
}

func (s *Service) saveFilterRuleGroups(ctx context.Context, groups []FilterRuleGroup) error {
	clean := make([]FilterRuleGroup, len(groups))
	for i, g := range groups {
		g.InvalidRules = nil
		clean[i] = g
	}
	b, err := json.Marshal(clean)
	if err != nil {
		return err
	}
	return s.store.SetSetting(ctx, "FilterRuleGroups", string(b))
}

func (s *Service) handleListFilterRuleGroups(w http.ResponseWriter, r *http.Request) {
	groups := s.annotateRuleGroupIssues(r.Context(), s.loadFilterRuleGroups(r.Context()))
	httpx.OK(w, map[string]any{
		"count":       len(groups),
		"rule_groups": groups,
	})
}

func (s *Service) handleCreateFilterRuleGroup(w http.ResponseWriter, r *http.Request) {
	var body FilterRuleGroup
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的规则组参数")
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	body.RuleString = strings.TrimSpace(body.RuleString)
	body.MediaType = strings.TrimSpace(body.MediaType)
	body.Category = strings.TrimSpace(body.Category)
	if body.Name == "" {
		httpx.Fail(w, http.StatusBadRequest, "规则组名称不能为空")
		return
	}

	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()

	if err := mpcore.ValidateRuleExpression(body.RuleString, s.effectiveRuleSpecs(r.Context())); err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}

	groups := s.loadFilterRuleGroups(r.Context())
	for _, existing := range groups {
		if existing.Name == body.Name {
			httpx.Fail(w, http.StatusConflict, "规则组名称已存在")
			return
		}
	}
	groups = append(groups, body)
	if err := s.saveFilterRuleGroups(r.Context(), groups); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{
		"rule_group":  body,
		"count":       len(groups),
		"rule_groups": groups,
	})
}

func (s *Service) handleUpdateFilterRuleGroup(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(decodePathParam(r, "name"))
	var body struct {
		NewName    *string `json:"new_name"`
		RuleString *string `json:"rule_string"`
		MediaType  *string `json:"media_type"`
		Category   *string `json:"category"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的规则组更新参数")
		return
	}

	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()

	groups := s.loadFilterRuleGroups(r.Context())
	idx := -1
	for i, g := range groups {
		if g.Name == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		httpx.Fail(w, http.StatusNotFound, "未找到该规则组")
		return
	}
	updated := groups[idx]
	renamedTo := ""
	if body.NewName != nil {
		nextName := strings.TrimSpace(*body.NewName)
		if nextName == "" {
			httpx.Fail(w, http.StatusBadRequest, "规则组新名称不能为空")
			return
		}
		if nextName != name {
			for i, existing := range groups {
				if i != idx && existing.Name == nextName {
					httpx.Fail(w, http.StatusConflict, "规则组新名称已存在")
					return
				}
			}
			updated.Name = nextName
			renamedTo = nextName
		}
	}
	if body.RuleString != nil {
		updated.RuleString = strings.TrimSpace(*body.RuleString)
	}
	if err := mpcore.ValidateRuleExpression(updated.RuleString, s.effectiveRuleSpecs(r.Context())); err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.MediaType != nil {
		updated.MediaType = strings.TrimSpace(*body.MediaType)
	}
	if body.Category != nil {
		updated.Category = strings.TrimSpace(*body.Category)
	}
	groups[idx] = updated
	if err := s.saveFilterRuleGroups(r.Context(), groups); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if renamedTo != "" {
		s.updateFilterRuleGroupReferences(r.Context(), name, renamedTo)
	}
	httpx.OK(w, map[string]any{
		"rule_group":  updated,
		"count":       len(groups),
		"rule_groups": groups,
	})
}

func (s *Service) handleDeleteFilterRuleGroup(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(decodePathParam(r, "name"))

	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()

	groups := s.loadFilterRuleGroups(r.Context())
	idx := -1
	for i, g := range groups {
		if g.Name == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		httpx.Fail(w, http.StatusNotFound, "未找到该规则组")
		return
	}
	groups = append(groups[:idx], groups[idx+1:]...)
	if err := s.saveFilterRuleGroups(r.Context(), groups); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.updateFilterRuleGroupReferences(r.Context(), name, "")
	httpx.OK(w, map[string]any{"deleted": true, "count": len(groups)})
}

func (s *Service) handleReorderFilterRuleGroups(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GroupNames         []string `json:"group_names"`
		ExpectedGroupNames []string `json:"expected_group_names"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的规则组排序参数")
		return
	}

	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()

	groups := s.loadFilterRuleGroups(r.Context())
	currentNames := make([]string, len(groups))
	byName := make(map[string]FilterRuleGroup, len(groups))
	for i, g := range groups {
		currentNames[i] = g.Name
		byName[g.Name] = g
	}
	if body.ExpectedGroupNames != nil && !stringSlicesEqual(currentNames, body.ExpectedGroupNames) {
		httpx.Fail(w, http.StatusConflict, "规则组列表已被修改，请刷新后重试")
		return
	}
	if len(body.GroupNames) != len(groups) {
		httpx.Fail(w, http.StatusBadRequest, "排序列表与当前规则组数量不一致")
		return
	}
	reordered := make([]FilterRuleGroup, 0, len(groups))
	seen := make(map[string]bool, len(groups))
	for _, n := range body.GroupNames {
		g, ok := byName[n]
		if !ok || seen[n] {
			httpx.Fail(w, http.StatusBadRequest, "排序列表包含无效或重复的规则组名称")
			return
		}
		seen[n] = true
		reordered = append(reordered, g)
	}
	if err := s.saveFilterRuleGroups(r.Context(), reordered); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"count": len(reordered), "rule_groups": reordered})
}

func (s *Service) updateFilterRuleGroupReferences(ctx context.Context, oldName, newName string) {
	if s.store == nil || oldName == "" {
		return
	}
	for _, key := range []string{
		"SubscribeFilterRuleGroups",
		"BestVersionFilterRuleGroups",
		"SearchFilterRuleGroups",
		"SubscribeFilterRules",
		"SearchFilterRules",
		"DefaultFilterRules",
		"BestVersionFilterRules",
	} {
		raw, ok, _ := s.store.GetSetting(ctx, key)
		if !ok || strings.TrimSpace(raw) == "" {
			continue
		}
		var list []string
		if json.Unmarshal([]byte(raw), &list) != nil {
			continue
		}
		changed := false
		next := make([]string, 0, len(list))
		for _, item := range list {
			if item == oldName {
				changed = true
				if newName != "" {
					next = append(next, newName)
				}
				continue
			}
			next = append(next, item)
		}
		if changed {
			if b, err := json.Marshal(next); err == nil {
				_ = s.store.SetSetting(ctx, key, string(b))
			}
		}
	}
}

func isRuleDelim(r rune) bool {
	return unicode.IsSpace(r) || r == '>' || r == '&' || r == '|' || r == '!' || r == '(' || r == ')'
}

func ruleStringContainsToken(ruleStr, token string) bool {
	if ruleStr == "" || token == "" {
		return false
	}
	for _, part := range strings.FieldsFunc(ruleStr, isRuleDelim) {
		if part == token {
			return true
		}
	}
	return false
}

func replaceRuleToken(ruleStr, oldToken, newToken string) string {
	if ruleStr == "" || oldToken == "" || oldToken == newToken {
		return ruleStr
	}
	var out strings.Builder
	runes := []rune(ruleStr)
	for i := 0; i < len(runes); {
		if isRuleDelim(runes[i]) {
			out.WriteRune(runes[i])
			i++
			continue
		}
		j := i
		for j < len(runes) && !isRuleDelim(runes[j]) {
			j++
		}
		tok := string(runes[i:j])
		if tok == oldToken {
			out.WriteString(newToken)
		} else {
			out.WriteString(tok)
		}
		i = j
	}
	return out.String()
}

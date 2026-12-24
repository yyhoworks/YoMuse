package system

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
)

// CustomFilterRule matches web/src/api/rule.ts CustomRule contract.
type CustomFilterRule struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Include     string `json:"include,omitempty"`
	Exclude     string `json:"exclude,omitempty"`
	SizeRange   string `json:"size_range,omitempty"`
	Seeders     string `json:"seeders,omitempty"`
	PublishTime string `json:"publish_time,omitempty"`
}

func (s *Service) registerRuleRoutes(mux *http.ServeMux) {
	// Custom filter rules
	mux.HandleFunc("GET /api/v1/rule/custom", s.handleListCustomRules)
	mux.HandleFunc("POST /api/v1/rule/custom", s.handleCreateCustomRule)
	mux.HandleFunc("PUT /api/v1/rule/custom/reorder", s.handleReorderCustomRules)
	mux.HandleFunc("PUT /api/v1/rule/custom/{id}", s.handleUpdateCustomRule)
	mux.HandleFunc("DELETE /api/v1/rule/custom/{id}", s.handleDeleteCustomRule)

	// Filter rule groups
	mux.HandleFunc("GET /api/v1/rule/groups", s.handleListFilterRuleGroups)
	mux.HandleFunc("POST /api/v1/rule/groups", s.handleCreateFilterRuleGroup)
	mux.HandleFunc("PUT /api/v1/rule/groups/reorder", s.handleReorderFilterRuleGroups)
	mux.HandleFunc("PUT /api/v1/rule/groups/{name}", s.handleUpdateFilterRuleGroup)
	mux.HandleFunc("DELETE /api/v1/rule/groups/{name}", s.handleDeleteFilterRuleGroup)

	// Custom identifiers
	mux.HandleFunc("GET /api/v1/system/identifiers", s.handleListIdentifiers)
	mux.HandleFunc("POST /api/v1/system/identifiers", s.handleReplaceIdentifiers)
}

func decodePathParam(r *http.Request, key string) string {
	val := r.PathValue(key)
	if unesc, err := url.PathUnescape(val); err == nil {
		return unesc
	}
	return val
}

func (s *Service) loadCustomRules(ctx context.Context) []CustomFilterRule {
	if s.store == nil {
		return []CustomFilterRule{}
	}
	raw, ok, _ := s.store.GetSetting(ctx, "CustomFilterRules")
	if !ok || strings.TrimSpace(raw) == "" {
		return []CustomFilterRule{}
	}
	var list []CustomFilterRule
	if json.Unmarshal([]byte(raw), &list) == nil {
		if list == nil {
			return []CustomFilterRule{}
		}
		return list
	}
	// Legacy fallback: convert map[string]mpcore.RuleSpec into ordered slice.
	var legacy map[string]mpcore.RuleSpec
	if json.Unmarshal([]byte(raw), &legacy) == nil && len(legacy) > 0 {
		out := make([]CustomFilterRule, 0, len(legacy))
		for id, spec := range legacy {
			out = append(out, CustomFilterRule{
				ID:          id,
				Name:        id,
				Include:     strings.Join(spec.Includes, "\n"),
				Exclude:     strings.Join(spec.Excludes, "\n"),
				SizeRange:   spec.SizeRange,
				PublishTime: spec.PublishTime,
			})
		}
		return out
	}
	return []CustomFilterRule{}
}

func (s *Service) saveCustomRules(ctx context.Context, rules []CustomFilterRule) error {
	if rules == nil {
		rules = []CustomFilterRule{}
	}
	b, err := json.Marshal(rules)
	if err != nil {
		return err
	}
	return s.store.SetSetting(ctx, "CustomFilterRules", string(b))
}

func (s *Service) handleListCustomRules(w http.ResponseWriter, r *http.Request) {
	rules := s.loadCustomRules(r.Context())
	httpx.OK(w, map[string]any{
		"count": len(rules),
		"rules": rules,
	})
}

func (s *Service) handleCreateCustomRule(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RuleID      string `json:"rule_id"`
		ID          string `json:"id"`
		Name        string `json:"name"`
		Include     string `json:"include"`
		Exclude     string `json:"exclude"`
		SizeRange   string `json:"size_range"`
		Seeders     string `json:"seeders"`
		PublishTime string `json:"publish_time"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的过滤规则参数")
		return
	}
	ruleID := strings.TrimSpace(body.RuleID)
	if ruleID == "" {
		ruleID = strings.TrimSpace(body.ID)
	}
	name := strings.TrimSpace(body.Name)
	if ruleID == "" || name == "" {
		httpx.Fail(w, http.StatusBadRequest, "规则 ID 与名称不能为空")
		return
	}
	if mpcore.HasInvalidRuleIDChars(ruleID) {
		httpx.Fail(w, http.StatusBadRequest, "规则 ID 不能包含空格或表达式运算符（> & | ! ( )）")
		return
	}

	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()

	rules := s.loadCustomRules(r.Context())
	for _, existing := range rules {
		if existing.ID == ruleID {
			httpx.Fail(w, http.StatusConflict, "规则 ID 已存在")
			return
		}
	}
	created := CustomFilterRule{
		ID:          ruleID,
		Name:        name,
		Include:     strings.TrimSpace(body.Include),
		Exclude:     strings.TrimSpace(body.Exclude),
		SizeRange:   strings.TrimSpace(body.SizeRange),
		Seeders:     strings.TrimSpace(body.Seeders),
		PublishTime: strings.TrimSpace(body.PublishTime),
	}
	rules = append(rules, created)
	if err := s.saveCustomRules(r.Context(), rules); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{
		"rule":  created,
		"count": len(rules),
		"rules": rules,
	})
}

func (s *Service) handleUpdateCustomRule(w http.ResponseWriter, r *http.Request) {
	ruleID := strings.TrimSpace(decodePathParam(r, "id"))
	var body struct {
		NewRuleID   *string `json:"new_rule_id"`
		Name        *string `json:"name"`
		Include     *string `json:"include"`
		Exclude     *string `json:"exclude"`
		SizeRange   *string `json:"size_range"`
		Seeders     *string `json:"seeders"`
		PublishTime *string `json:"publish_time"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的规则更新参数")
		return
	}

	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()

	rules := s.loadCustomRules(r.Context())
	idx := -1
	for i, rule := range rules {
		if rule.ID == ruleID {
			idx = i
			break
		}
	}
	if idx < 0 {
		httpx.Fail(w, http.StatusNotFound, "未找到该自定义规则")
		return
	}
	updated := rules[idx]
	renamedTo := ""
	if body.NewRuleID != nil {
		nextID := strings.TrimSpace(*body.NewRuleID)
		if nextID == "" {
			httpx.Fail(w, http.StatusBadRequest, "新规则 ID 不能为空")
			return
		}
		if mpcore.HasInvalidRuleIDChars(nextID) {
			httpx.Fail(w, http.StatusBadRequest, "新规则 ID 不能包含空格或表达式运算符（> & | ! ( )）")
			return
		}
		if nextID != ruleID {
			for i, existing := range rules {
				if i != idx && existing.ID == nextID {
					httpx.Fail(w, http.StatusConflict, "新规则 ID 已被其他规则占用")
					return
				}
			}
			updated.ID = nextID
			renamedTo = nextID
		}
	}
	if body.Name != nil {
		nextName := strings.TrimSpace(*body.Name)
		if nextName == "" {
			httpx.Fail(w, http.StatusBadRequest, "规则名称不能为空")
			return
		}
		updated.Name = nextName
	}
	if body.Include != nil {
		updated.Include = strings.TrimSpace(*body.Include)
	}
	if body.Exclude != nil {
		updated.Exclude = strings.TrimSpace(*body.Exclude)
	}
	if body.SizeRange != nil {
		updated.SizeRange = strings.TrimSpace(*body.SizeRange)
	}
	if body.Seeders != nil {
		updated.Seeders = strings.TrimSpace(*body.Seeders)
	}
	if body.PublishTime != nil {
		updated.PublishTime = strings.TrimSpace(*body.PublishTime)
	}
	rules[idx] = updated
	if err := s.saveCustomRules(r.Context(), rules); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if renamedTo != "" {
		groups := s.loadFilterRuleGroups(r.Context())
		changed := false
		for i := range groups {
			nextRS := replaceRuleToken(groups[i].RuleString, ruleID, renamedTo)
			if nextRS != groups[i].RuleString {
				groups[i].RuleString = nextRS
				changed = true
			}
		}
		if changed {
			_ = s.saveFilterRuleGroups(r.Context(), groups)
		}
	}
	httpx.OK(w, map[string]any{
		"rule":  updated,
		"count": len(rules),
		"rules": rules,
	})
}

func (s *Service) handleDeleteCustomRule(w http.ResponseWriter, r *http.Request) {
	ruleID := strings.TrimSpace(decodePathParam(r, "id"))

	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()

	rules := s.loadCustomRules(r.Context())
	idx := -1
	for i, rule := range rules {
		if rule.ID == ruleID {
			idx = i
			break
		}
	}
	if idx < 0 {
		httpx.Fail(w, http.StatusNotFound, "未找到该自定义规则")
		return
	}
	groups := s.loadFilterRuleGroups(r.Context())
	var refGroups []string
	for _, g := range groups {
		if ruleStringContainsToken(g.RuleString, ruleID) {
			refGroups = append(refGroups, g.Name)
		}
	}
	if len(refGroups) > 0 {
		httpx.Fail(w, http.StatusConflict, "规则仍被规则组引用："+strings.Join(refGroups, "、"))
		return
	}
	rules = append(rules[:idx], rules[idx+1:]...)
	if err := s.saveCustomRules(r.Context(), rules); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"deleted": true, "count": len(rules)})
}

func (s *Service) handleReorderCustomRules(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RuleIDs         []string `json:"rule_ids"`
		ExpectedRuleIDs []string `json:"expected_rule_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的排序参数")
		return
	}

	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()

	rules := s.loadCustomRules(r.Context())
	currentIDs := make([]string, len(rules))
	byID := make(map[string]CustomFilterRule, len(rules))
	for i, rule := range rules {
		currentIDs[i] = rule.ID
		byID[rule.ID] = rule
	}
	if body.ExpectedRuleIDs != nil && !stringSlicesEqual(currentIDs, body.ExpectedRuleIDs) {
		httpx.Fail(w, http.StatusConflict, "规则列表已被修改，请刷新后重试")
		return
	}
	if len(body.RuleIDs) != len(rules) {
		httpx.Fail(w, http.StatusBadRequest, "排序列表与当前规则数量不一致")
		return
	}
	reordered := make([]CustomFilterRule, 0, len(rules))
	seen := make(map[string]bool, len(rules))
	for _, id := range body.RuleIDs {
		rule, ok := byID[id]
		if !ok || seen[id] {
			httpx.Fail(w, http.StatusBadRequest, "排序列表包含无效或重复的规则 ID")
			return
		}
		seen[id] = true
		reordered = append(reordered, rule)
	}
	if err := s.saveCustomRules(r.Context(), reordered); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"count": len(reordered), "rules": reordered})
}

func (s *Service) handleListIdentifiers(w http.ResponseWriter, r *http.Request) {
	raw, _, _ := s.store.GetSetting(r.Context(), "CustomIdentifiers")
	list := parseStringList(raw)
	if list == nil {
		list = []string{}
	}
	httpx.OK(w, map[string]any{
		"count":       len(list),
		"identifiers": list,
	})
}

func (s *Service) handleReplaceIdentifiers(w http.ResponseWriter, r *http.Request) {
	var rawBody json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&rawBody); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的自定义识别词请求")
		return
	}
	var identifiers []string
	var expected []string
	var hasExpected bool

	var obj struct {
		Identifiers         []string `json:"identifiers"`
		ExpectedIdentifiers []string `json:"expected_identifiers"`
	}
	if json.Unmarshal(rawBody, &obj) == nil && (obj.Identifiers != nil || obj.ExpectedIdentifiers != nil) {
		identifiers = obj.Identifiers
		if obj.ExpectedIdentifiers != nil {
			expected = obj.ExpectedIdentifiers
			hasExpected = true
		}
	} else {
		var arr []string
		if err := json.Unmarshal(rawBody, &arr); err != nil {
			httpx.Fail(w, http.StatusBadRequest, "自定义识别词格式必须为字符串列表")
			return
		}
		identifiers = arr
	}
	clean := make([]string, 0, len(identifiers))
	for _, line := range identifiers {
		if t := strings.TrimSpace(line); t != "" {
			clean = append(clean, t)
		}
	}

	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()

	curRaw, _, _ := s.store.GetSetting(r.Context(), "CustomIdentifiers")
	current := parseStringList(curRaw)
	if hasExpected && !stringSlicesEqual(current, expected) {
		httpx.Fail(w, http.StatusConflict, "自定义识别词已被其他操作更新，请刷新后重试")
		return
	}
	b, err := json.Marshal(clean)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.SetSetting(r.Context(), "CustomIdentifiers", string(b)); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ReloadIdentifiers(r.Context())
	httpx.OK(w, map[string]any{
		"count":       len(clean),
		"identifiers": clean,
	})
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

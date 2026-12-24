package system

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
)

func (s *Service) handleNameTest(w http.ResponseWriter, r *http.Request) {
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	subtitle := strings.TrimSpace(r.URL.Query().Get("subtitle"))
	if title == "" {
		httpx.Fail(w, http.StatusBadRequest, "请输入测试标题")
		return
	}
	if s.pool == nil {
		httpx.Fail(w, http.StatusServiceUnavailable, "WASM 识别引擎未加载")
		return
	}
	batch, err := s.pool.ParseMetaBatch(r.Context(), []mpcore.MetaItem{{
		Title:    title,
		Subtitle: subtitle,
	}})
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	var res any
	if len(batch) > 0 {
		res = batch[0]
	}
	httpx.OK(w, map[string]any{"meta_info": res})
}

func (s *Service) handleRuleTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title         string   `json:"title"`
		Subtitle      string   `json:"subtitle"`
		Labels        []string `json:"labels"`
		Rules         []string `json:"rules"`
		RuleGroupName string   `json:"rulegroup_name"`
	}
	if r.Method == http.MethodGet {
		body.Title = strings.TrimSpace(r.URL.Query().Get("title"))
		body.Subtitle = strings.TrimSpace(r.URL.Query().Get("subtitle"))
		body.RuleGroupName = strings.TrimSpace(r.URL.Query().Get("rulegroup_name"))
	} else if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "请输入标题与过滤规则")
		return
	}
	if body.Title == "" {
		httpx.Fail(w, http.StatusBadRequest, "请输入标题与过滤规则")
		return
	}
	if s.pool == nil {
		httpx.Fail(w, http.StatusServiceUnavailable, "WASM 过滤引擎未加载")
		return
	}
	ruleStr := strings.Join(body.Rules, " > ")
	groupName := "test"
	var matchedGroup *FilterRuleGroup
	if ruleStr == "" && body.RuleGroupName != "" {
		groupName = body.RuleGroupName
		for _, g := range s.loadFilterRuleGroups(r.Context()) {
			if strings.EqualFold(strings.TrimSpace(g.Name), body.RuleGroupName) {
				cp := g
				matchedGroup = &cp
				ruleStr = strings.TrimSpace(g.RuleString)
				break
			}
		}
		if matchedGroup == nil {
			httpx.Fail(w, http.StatusNotFound, "未找到过滤规则组: "+body.RuleGroupName)
			return
		}
	}
	ruleSpecs := s.effectiveRuleSpecs(r.Context())
	if strings.TrimSpace(ruleStr) != "" {
		if err := mpcore.ValidateRuleExpression(ruleStr, ruleSpecs); err != nil {
			httpx.Fail(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	res, err := s.pool.FilterTorrents(
		r.Context(),
		[]mpcore.FilterGroup{{Name: groupName, RuleString: ruleStr}},
		ruleSpecs,
		[]mpcore.TorrentInput{{Title: body.Title, Description: body.Subtitle, Labels: body.Labels}},
		nil,
		true,
	)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	var metaInfo any
	if metas, merr := s.pool.ParseMetaBatch(r.Context(), []mpcore.MetaItem{{Title: body.Title, Subtitle: body.Subtitle}}); merr == nil && len(metas) > 0 {
		m := metas[0]
		metaInfo = map[string]any{
			"name":           firstNonEmptySystem(m.CNName, m.ENName),
			"cn_name":        m.CNName,
			"en_name":        m.ENName,
			"year":           m.Year,
			"type":           m.MediaType,
			"season_episode": formatMetaSeasonEp(m),
			"resource_pix":   m.ResourcePix,
			"edition":        m.ResourceType,
			"resource_team":  m.ResourceTeam,
		}
	}
	matched := len(res.Matches) > 0
	var priority any
	if matched {
		priority = res.Matches[0].Priority
	}
	httpx.OK(w, map[string]any{
		"title":          body.Title,
		"subtitle":       body.Subtitle,
		"rulegroup_name": groupName,
		"rulegroup":      matchedGroup,
		"matched":        matched,
		"priority":       priority,
		"meta_info":      metaInfo,
		"torrent_info": map[string]any{
			"title":       body.Title,
			"description": body.Subtitle,
		},
		"matches": res.Matches,
		"traces":  res.Traces,
	})
}

func firstNonEmptySystem(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func formatMetaSeasonEp(m mpcore.MetaResult) string {
	if m.BeginSeason != nil && m.BeginEpisode != nil {
		return fmt.Sprintf("S%02dE%02d", *m.BeginSeason, *m.BeginEpisode)
	}
	if m.BeginSeason != nil {
		return fmt.Sprintf("S%02d", *m.BeginSeason)
	}
	return ""
}
